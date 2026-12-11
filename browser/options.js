// The settings page. Everything stays in the browser's local storage, the password and the key included.

import { loadSettings } from './settings.js';

const FIELDS = ['agentUrl', 'triggerKey', 'password'];
const $ = (id) => document.getElementById(id);

async function main() {
  const settings = await loadSettings();
  for (const field of FIELDS) $(field).value = settings[field];
  $('openAfterOnce').checked = settings.openAfterOnce;

  $('form').addEventListener('submit', async (event) => {
    event.preventDefault();
    const values = Object.fromEntries(FIELDS.map((field) => [field, $(field).value.trim()]));
    await chrome.storage.local.set({ ...values, openAfterOnce: $('openAfterOnce').checked });
    $('saved').hidden = false;
    setTimeout(() => { $('saved').hidden = true; }, 1500);
  });
}

main();
