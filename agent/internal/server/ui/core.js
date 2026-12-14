// The state of the interface, formatting, the API and building elements.

export const $ = (sel) => document.querySelector(sel);

export const state = {
  requests: [],
  endpoint: '',            // filter of the request list
  site: '',                // filter by site, when the agent serves several
  sites: [],
  scope: { kind: 'all' },  // or { kind: 'request', id }
  unfoldHotPath: false,    // set by a link ending in &hot
  view: 'flame',
  signature: '',           // changes when new data arrived for the scope
  profile: null,
  zoom: null,              // flame graph node zoomed in
  expanded: new Set(),     // call tree paths
  sorts: {},
  trendEndpoint: null,    // { endpoint, site } whose course the Trends view shows
  metric: 'wall',          // flame graph and call graph width: wall or memory
  // Fold the frames a library chains internally (call tree and flame graph); kept across visits.
  group: localStorage.getItem('nebula.group') !== '0',
};

export function fmtNs(ns) {
  if (!ns) return '0';
  if (ns < 1e6) return (ns / 1e3).toFixed(0) + ' µs';
  if (ns < 1e9) return (ns / 1e6).toFixed(ns < 1e7 ? 2 : 1) + ' ms';
  return (ns / 1e9).toFixed(2) + ' s';
}

export function fmtBytes(b) {
  const sign = b < 0 ? '-' : '';
  b = Math.abs(b);
  if (b < 1024) return sign + b + ' B';
  if (b < 1048576) return sign + (b / 1024).toFixed(1) + ' KB';
  return sign + (b / 1048576).toFixed(1) + ' MB';
}

export function fmtPct(part, total) {
  return total > 0 ? (100 * part / total).toFixed(1) + '%' : '';
}

export function el(tag, attrs = {}, ...children) {
  const node = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (k === 'class') node.className = v;
    else if (k === 'style') node.style.cssText = v;
    else if (k.startsWith('on')) node.addEventListener(k.slice(2), v);
    else node.setAttribute(k, v);
  }
  for (const c of children) {
    if (c !== null && c !== undefined) node.append(c instanceof Node ? c : String(c));
  }
  return node;
}

// svgEl is el for SVG elements, which need their namespace.
export function svgEl(tag, attrs = {}, ...children) {
  const node = document.createElementNS('http://www.w3.org/2000/svg', tag);
  for (const [k, v] of Object.entries(attrs)) node.setAttribute(k, v);
  for (const c of children) node.append(c instanceof Node ? c : document.createTextNode(String(c)));
  return node;
}

export async function api(path) {
  const res = await fetch(path, { cache: 'no-store' });
  if (!res.ok) throw new Error(path + ': ' + res.status);
  return res.json();
}

export function scopeQuery() {
  if (state.scope.kind === 'request') return 'requests=' + encodeURIComponent(state.scope.id);
  return new URLSearchParams(Object.entries({ endpoint: state.endpoint, site: state.site }).filter(([, v]) => v)).toString();
}

// matchesFilters tells whether a request is of the endpoint and site chosen in the menus.
export function matchesFilters(r) {
  return (!state.endpoint || r.endpoint === state.endpoint) && (!state.site || r.site === state.site);
}

// siteTag names the site of a row, when the agent serves several and none is chosen.
export function siteTag(site) {
  return site && !state.site && state.sites.length > 1 ? el('span', { class: 'site' }, site) : null;
}

export function scopeRequestCount() {
  if (state.scope.kind === 'request') return 1;
  return state.requests.filter(matchesFilters).length;
}

export function showError(err) {
  $('#status').replaceChildren(el('span', { class: 'warn' }, 'agent unreachable: ' + err.message));
}
