// Profiles a tab: a session rule adds the X-Nebula-Profile header to the requests the tab sends to its site, and
// the X-Nebula-Request header of the answers gives the id of each profile the probe made.
//
// The state of a tab lives in storage.session under `tab:<id>`, because the background script is unloaded
// between events: { host, mode: 'on' | 'once' | null, profiles: [{ id, method, url, at }], missed: url | null }.
// The header goes to the tab's host only, so that the trigger key never reaches another site.

import { loadSettings, profileLink, triggerValue } from './settings.js';

const PROFILE_HEADER = 'X-Nebula-Profile';
const REQUEST_HEADER = 'x-nebula-request';
const KEPT_PROFILES = 20;
const PROFILED_TYPES = ['main_frame', 'sub_frame', 'xmlhttprequest'];

const stateKey = (tabId) => `tab:${tabId}`;

async function tabState(tabId) {
  const key = stateKey(tabId);
  const stored = await chrome.storage.session.get(key);
  return stored[key] ?? null;
}

function saveTabState(tabId, state) {
  return chrome.storage.session.set({ [stateKey(tabId)]: state });
}

function showBadge(tabId, mode) {
  const text = mode === 'on' ? 'ON' : mode === 'once' ? '1' : '';
  return Promise.all([
    chrome.action.setBadgeText({ tabId, text }),
    chrome.action.setBadgeBackgroundColor({ tabId, color: '#f59e0b' }),
  ]);
}

// The session rule's id is the tab's id: one rule per profiled tab, found again without bookkeeping.
async function startProfiling(tabId, host, mode) {
  const settings = await loadSettings();
  await chrome.declarativeNetRequest.updateSessionRules({
    removeRuleIds: [tabId],
    addRules: [{
      id: tabId,
      priority: 1,
      action: {
        type: 'modifyHeaders',
        requestHeaders: [{ header: PROFILE_HEADER, operation: 'set', value: triggerValue(settings) }],
      },
      condition: { tabIds: [tabId], requestDomains: [host], resourceTypes: [...PROFILED_TYPES, 'other'] },
    }],
  });
  const previous = await tabState(tabId);
  const profiles = previous?.host === host ? previous.profiles : [];
  await saveTabState(tabId, { host, mode, profiles, missed: null });
  await showBadge(tabId, mode);
}

async function stopProfiling(tabId) {
  await chrome.declarativeNetRequest.updateSessionRules({ removeRuleIds: [tabId] });
  const state = await tabState(tabId);
  if (state) await saveTabState(tabId, { ...state, mode: null });
  await showBadge(tabId, null);
}

async function recordResponse(details) {
  const state = await tabState(details.tabId);
  if (!state?.mode || new URL(details.url).hostname !== state.host) return;
  const header = details.responseHeaders?.find((h) => h.name.toLowerCase() === REQUEST_HEADER);
  const page = details.type === 'main_frame';
  if (!header) {
    // A page answered without a profile: no probe on that server, or a trigger key it refuses.
    if (page) await saveTabState(details.tabId, { ...state, missed: details.url });
    if (page && state.mode === 'once') await stopProfiling(details.tabId);
    return;
  }
  const profile = { id: header.value, method: details.method, url: details.url, at: Date.now() };
  const profiles = [profile, ...state.profiles.filter((p) => p.id !== profile.id)].slice(0, KEPT_PROFILES);
  await saveTabState(details.tabId, { ...state, profiles, missed: page ? null : state.missed });
  if (page && state.mode === 'once') {
    await stopProfiling(details.tabId);
    const settings = await loadSettings();
    if (settings.openAfterOnce) {
      const tab = await chrome.tabs.get(details.tabId);
      await chrome.tabs.create({ url: profileLink(settings, profile.id), index: tab.index + 1, openerTabId: tab.id });
    }
  }
}

// The answers of a page arrive together: one at a time, or they would overwrite each other's state.
let pending = Promise.resolve();
function serialized(task) {
  pending = pending.then(task).catch((error) => console.error('nebula:', error));
  return pending;
}

chrome.webRequest.onHeadersReceived.addListener(
  (details) => { if (details.tabId >= 0) serialized(() => recordResponse(details)); },
  { urls: ['<all_urls>'], types: PROFILED_TYPES },
  ['responseHeaders'],
);

// Tab badges are cleared when the tab loads another page.
chrome.tabs.onUpdated.addListener((tabId, change) => {
  if (change.status !== 'loading') return;
  serialized(async () => {
    const state = await tabState(tabId);
    if (state?.mode) await showBadge(tabId, state.mode);
  });
});

chrome.tabs.onRemoved.addListener((tabId) => {
  serialized(async () => {
    await chrome.declarativeNetRequest.updateSessionRules({ removeRuleIds: [tabId] });
    await chrome.storage.session.remove(stateKey(tabId));
  });
});

// Requests from the popup: { kind: 'on' | 'once' | 'off', tabId, host }.
chrome.runtime.onMessage.addListener((message, sender, sendResponse) => {
  serialized(async () => {
    if (message.kind === 'off') {
      await stopProfiling(message.tabId);
    } else {
      await startProfiling(message.tabId, message.host, message.kind);
      if (message.kind === 'once') await chrome.tabs.reload(message.tabId, { bypassCache: true });
    }
  }).then(() => sendResponse({ ok: true }));
  return true;
});

// A new trigger key applies to the tabs already profiled.
chrome.storage.onChanged.addListener((changes, area) => {
  if (area !== 'local' || !changes.triggerKey) return;
  serialized(async () => {
    const settings = await loadSettings();
    const rules = await chrome.declarativeNetRequest.getSessionRules();
    for (const rule of rules) rule.action.requestHeaders[0].value = triggerValue(settings);
    await chrome.declarativeNetRequest.updateSessionRules({ removeRuleIds: rules.map((r) => r.id), addRules: rules });
  });
});
