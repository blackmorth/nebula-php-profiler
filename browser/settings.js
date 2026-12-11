// The extension's settings and its calls to the agent, shared by the background script, the popup and the
// options page.

export const DEFAULT_SETTINGS = {
  agentUrl: 'http://127.0.0.1:8082',
  triggerKey: '',
  password: '',
  openAfterOnce: true,
};

export async function loadSettings() {
  const stored = await chrome.storage.local.get(DEFAULT_SETTINGS);
  return { ...stored, agentUrl: stored.agentUrl.trim().replace(/\/+$/, '') };
}

// The probe takes any value but "0" when nebula.trigger_key is empty, and only the key otherwise (probe/trigger.h).
export function triggerValue(settings) {
  return settings.triggerKey || '1';
}

export function profileLink(settings, requestId) {
  return `${settings.agentUrl}/#flame&request=${encodeURIComponent(requestId)}&hot`;
}

export class AgentError extends Error {
  constructor(status) {
    super(`the agent answered ${status}`);
    this.status = status;
  }
}

// GET on the agent's API, with its -ui-password when one is set (basic authentication, user "nebula").
export async function agentGet(settings, path) {
  const headers = {};
  if (settings.password) {
    const bytes = new TextEncoder().encode(`nebula:${settings.password}`);
    headers.Authorization = 'Basic ' + btoa(String.fromCharCode(...bytes));
  }
  const response = await fetch(settings.agentUrl + path, { headers, credentials: 'omit', cache: 'no-store' });
  if (!response.ok) throw new AgentError(response.status);
  return response.json();
}
