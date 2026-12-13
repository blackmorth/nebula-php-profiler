// The popup: what the current tab is doing, the buttons that change it, and the profiles it brought back.

import { AgentError, agentGet, loadSettings, profileLink } from './settings.js';

const $ = (id) => document.getElementById(id);
const ALL_SITES = { origins: ['<all_urls>'] };

let settings;
let tab;
let host = null;

function duration(ns) {
  if (ns >= 1e9) return `${(ns / 1e9).toFixed(2)} s`;
  if (ns >= 1e6) return `${Math.round(ns / 1e6)} ms`;
  return `${Math.round(ns / 1e3)} µs`;
}

// What went wrong with the agent, in short and with what to do. The address is named: the default one may well
// belong to another local server.
function agentProblem(error) {
  const address = settings.agentUrl;
  if (error instanceof AgentError && error.status === 401) {
    return ['agent: wrong password', `${address} asks for the interface password: give it in the settings.`];
  }
  if (error instanceof AgentError && error.status === 421) {
    return ['agent refuses this address', `Start the agent with -allowed-host to use it as ${address}.`];
  }
  if (error instanceof AgentError || error instanceof SyntaxError) { // an error, or a page instead of JSON
    return ['not an agent', `${address} answers, but it is not nebula-agent: check the agent address in the settings.`];
  }
  return ['agent not reachable', `Nothing answers at ${address}: is nebula-agent running, and is this its address? See the settings.`];
}

async function showAgent() {
  const label = $('agent');
  try {
    const status = await agentGet(settings, '/api/status');
    label.textContent = `agent ${status.version}`;
    label.className = 'good';
    return true;
  } catch (error) {
    const [problem, help] = agentProblem(error);
    label.textContent = problem;
    label.className = 'bad';
    $('agent-help').textContent = help;
    $('agent-help').hidden = false;
    return false;
  }
}

// The agent's list gives each profile its duration; ids it no longer keeps are shown without one.
async function durations(agentUp) {
  if (!agentUp) return new Map();
  try {
    const requests = await agentGet(settings, '/api/requests?limit=500');
    return new Map(requests.map((r) => [r.id, r.elapsed_ns]));
  } catch {
    return new Map();
  }
}

function profileItem(profile, elapsed) {
  const url = new URL(profile.url);
  const link = document.createElement('a');
  link.href = profileLink(settings, profile.id);
  link.target = '_blank';
  link.title = `${profile.method} ${profile.url}`;
  const path = document.createElement('span');
  path.className = 'path';
  path.textContent = `${profile.method} ${url.pathname}${url.search}`;
  const time = document.createElement('span');
  time.className = 'time';
  time.textContent = elapsed === undefined ? '' : duration(elapsed);
  link.append(path, time);
  const item = document.createElement('li');
  item.append(link);
  return item;
}

async function render(agentUp) {
  const key = `tab:${tab.id}`;
  const state = (await chrome.storage.session.get(key))[key];
  const current = state?.host === host ? state : null;

  const toggle = $('toggle');
  toggle.classList.toggle('active', current?.mode === 'on');
  toggle.textContent = current?.mode === 'on' ? 'Profiling this tab: stop' : 'Profile this tab';
  $('once').disabled = current?.mode === 'on';

  const missed = $('missed');
  missed.hidden = !current?.missed;
  if (current?.missed) {
    missed.textContent = 'The last page came back without a profile: is the probe loaded on this server, '
      + 'and is the trigger key in the settings its nebula.trigger_key?';
  }

  const profiles = current?.profiles ?? [];
  $('list').hidden = profiles.length === 0;
  const elapsed = await durations(agentUp);
  $('profiles').replaceChildren(...profiles.map((p) => profileItem(p, elapsed.get(p.id))));
}

function send(kind) {
  return chrome.runtime.sendMessage({ kind, tabId: tab.id, host });
}

async function main() {
  settings = await loadSettings();
  [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
  $('open-agent').addEventListener('click', () => chrome.tabs.create({ url: settings.agentUrl + '/' }));
  $('open-settings').addEventListener('click', () => chrome.runtime.openOptionsPage());

  if (!(await chrome.permissions.contains(ALL_SITES))) {
    $('permission').hidden = false;
    // permissions.request needs the click itself: no await before it.
    $('grant').addEventListener('click', () => chrome.permissions.request(ALL_SITES).then(() => location.reload()));
    showAgent();
    return;
  }

  const url = tab?.url ? new URL(tab.url) : null;
  if (!url || !['http:', 'https:'].includes(url.protocol)) {
    $('unsupported').hidden = false;
    showAgent();
    return;
  }
  host = url.hostname;
  $('host').textContent = url.host;
  $('controls').hidden = false;

  $('toggle').addEventListener('click', async () => {
    const key = `tab:${tab.id}`;
    const state = (await chrome.storage.session.get(key))[key];
    await send(state?.host === host && state.mode === 'on' ? 'off' : 'on');
  });
  $('once').addEventListener('click', () => send('once'));

  const agentUp = await showAgent();
  chrome.storage.onChanged.addListener((changes, area) => { if (area === 'session') render(agentUp); });
  await render(agentUp);
}

main();
