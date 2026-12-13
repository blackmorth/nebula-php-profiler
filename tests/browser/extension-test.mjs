// Drives the browser extension in Chromium against the site and agent that run.sh starts.
import { readFileSync } from 'node:fs';
import { createRequire } from 'node:module';
const require = createRequire(import.meta.url);
const { chromium } = require(process.env.PLAYWRIGHT || 'playwright');

const EXT = new URL('../../browser', import.meta.url).pathname;
const SITE = 'http://127.0.0.1:8095/';
const AGENT = 'http://127.0.0.1:8094';
const KEY = process.env.KEY || '';
let failures = 0;
const check = (name, ok, detail = '') => { if (!ok) failures++; console.log(`${ok ? 'ok  ' : 'FAIL'} ${name} ${ok ? '' : detail}`); };
const PW = process.env.PW || '';
const AUTH = PW ? { Authorization: 'Basic ' + Buffer.from('nebula:' + PW).toString('base64') } : {};
const agentRequests = async () => (await fetch(`${AGENT}/api/requests?limit=500`, { headers: AUTH })).json();
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

// Firefox's default policy for Manifest V3 turns the http:// calls to the agent into https://; the manifest must
// give its own. Chromium has no such default: driving the extension there cannot show it.
const policy = JSON.parse(readFileSync(new URL('../../browser/manifest.json', import.meta.url))).content_security_policy?.extension_pages;
check('the manifest keeps Firefox from upgrading calls to https', !!policy && !policy.includes('upgrade-insecure-requests'), policy);

const context = await chromium.launchPersistentContext('', {
  headless: true,
  channel: 'chromium',
  httpCredentials: PW ? { username: 'nebula', password: PW } : undefined,
  args: [`--disable-extensions-except=${EXT}`, `--load-extension=${EXT}`],
});
const errors = [];
let [worker] = context.serviceWorkers();
worker ??= await context.waitForEvent('serviceworker');
const extId = new URL(worker.url()).host;

await worker.evaluate((s) => chrome.storage.local.set(s), { agentUrl: AGENT + '/', triggerKey: KEY ? 'wrong-key' : '', password: process.env.PW || '' });

const site = await context.newPage();
await site.goto(SITE);
await sleep(300);
check('without the extension switched on, nothing is profiled', (await agentRequests()).length === 0);
const tabId = await worker.evaluate(async (url) => (await chrome.tabs.query({ url: url + '*' }))[0].id, SITE);

const popup = await context.newPage({ deviceScaleFactor: 2 });
popup.on('console', (m) => { if (m.type() === 'error') errors.push(m.text()); });
popup.on('pageerror', (e) => errors.push(String(e)));
// Opened in a tab, the popup would see itself as the active tab: point it at the site's tab.
await popup.addInitScript((id) => {
  const query = chrome.tabs.query.bind(chrome.tabs);
  chrome.tabs.query = async () => (await query({})).filter((t) => t.id === id);
}, tabId);
await popup.setViewportSize({ width: 364, height: 420 });
await popup.goto(`chrome-extension://${extId}/popup.html`);
await popup.waitForSelector('#agent.good, #agent.bad');
check('the popup finds the agent', (await popup.textContent('#agent')).startsWith('agent '), await popup.textContent('#agent'));
check('the popup shows the site', (await popup.textContent('#host')) === '127.0.0.1:8095');

for (const [what, address, expected] of [
  ['another server', SITE, 'not an agent'],
  ['a closed port', 'http://127.0.0.1:9', 'agent not reachable'],
]) {
  await worker.evaluate((agentUrl) => chrome.storage.local.set({ agentUrl }), address);
  await popup.reload();
  await popup.waitForSelector('#agent.bad');
  const help = await popup.textContent('#agent-help');
  check(`${what} at the agent's address is told, with the address`,
    (await popup.textContent('#agent')) === expected && help.includes(address.replace(/\/$/, '')), help);
}
await worker.evaluate((agentUrl) => chrome.storage.local.set({ agentUrl }), AGENT + '/');
await popup.reload();
await popup.waitForSelector('#agent.good');
errors.length = 0; // the failed calls above are logged by the browser
if (KEY) {
  await popup.click('#toggle');
  await site.reload();
  await popup.waitForSelector('#missed:not([hidden])', { timeout: 5000 }).catch(() => {});
  check('a wrong trigger key is reported', await popup.isVisible('#missed'));
  check('a wrong trigger key profiles nothing', (await agentRequests()).length === 0);
  await popup.click('#toggle');
  await worker.evaluate((k) => chrome.storage.local.set({ triggerKey: k }), KEY);
}

await popup.click('#toggle');
await popup.waitForSelector('#toggle.active');
await site.reload();
await site.waitForFunction(() => document.body.dataset.api === 'api');
await popup.waitForFunction(() => document.querySelectorAll('#profiles li').length >= 2, null, { timeout: 5000 }).catch(() => {});
const listed = await popup.$$eval('#profiles .path', (els) => els.map((e) => e.textContent));
check('the page and its fetch are profiled and listed', listed.includes('GET /') && listed.includes('GET /api.php'), JSON.stringify(listed));
const ids = (await agentRequests()).map((r) => r.id);
const links = await popup.$$eval('#profiles a', (els) => els.map((e) => e.href));
check('each listed profile links to the agent', links.length >= 2 && links.every((l) => ids.some((id) => l === `${AGENT}/#flame&request=${id}&hot`)), JSON.stringify(links));
check('the badge says ON', await worker.evaluate((id) => chrome.action.getBadgeText({ tabId: id }), tabId) === 'ON');
await popup.waitForFunction(() => [...document.querySelectorAll('#profiles .time')].every((t) => /\d (s|ms|µs)$/.test(t.textContent)));

await popup.click('#toggle');
await popup.waitForSelector('#toggle:not(.active)');
const before = (await agentRequests()).length;
await site.reload();
await sleep(500);
check('switched off, nothing more is profiled', (await agentRequests()).length === before);
check('switched off, the badge is cleared', await worker.evaluate((id) => chrome.action.getBadgeText({ tabId: id }), tabId) === '');

const opened = context.waitForEvent('page');
await popup.click('#once');
const profileTab = await opened;
await profileTab.waitForLoadState();
const newest = (await agentRequests()).map((r) => r.id);
// Playwright does not log in the tabs an extension opens: behind a password, the tab opening is all that is checked.
if (!PW) check('profile once opens the page profile in the agent', newest.some((id) => profileTab.url().startsWith(`${AGENT}/#flame&request=${id}`)), profileTab.url());
await sleep(300);
const afterOnce = (await agentRequests()).length;
await site.reload();
await sleep(500);
check('after profile once, the tab is no longer profiled', (await agentRequests()).length === afterOnce);

const otherSite = await context.newPage();
await otherSite.goto(`${AGENT}/`);
check('the agent interface itself loads', (await otherSite.title()).length > 0);

const options = await context.newPage();
await options.goto(`chrome-extension://${extId}/options.html`);
check('the settings page shows the saved address', (await options.inputValue("#agentUrl")) === AGENT);
check('no errors in the popup', errors.length === 0, errors.join(' | '));

await context.close();
console.log(failures ? `${failures} failure(s)` : 'all ok');
process.exit(failures ? 1 : 0);
