// The status line, the request list and the scope: one request or all matching ones.

import { $, api, el, fmtBytes, fmtNs, matchesFilters, scopeQuery, scopeRequestCount, showError, siteTag, state } from './core.js';
import { loadView, writeHash } from './navigation.js';
import { graph } from './graph.js';

export async function refreshList() {
  const [status, requests] = await Promise.all([api('api/status'), api('api/requests?limit=500')]);
  state.appNamespaces = status.app_namespaces;
  state.requests = requests;
  state.sites = status.sites;
  // Polled every 2 s: the list (500 rows, and the endpoint menu, open or not) is rebuilt only when it changed.
  const listSignature = JSON.stringify([{ ...status, uptime_seconds: 0 }, requests, state.scope, state.endpoint, state.site]);
  if (listSignature !== state.listSignature) {
    state.listSignature = listSignature;
    const s = $('#status');
    s.replaceChildren(
      `${status.requests} request${status.requests === 1 ? '' : 's'} · ${status.samples} samples`,
      status.dropped ? el('span', { class: 'warn' }, ` · ${status.dropped} lost`) : '',
      status.malformed ? el('span', { class: 'warn' }, ` · ${status.malformed} malformed`) : '',
      ` · agent ${status.version}`,
    );
    renderSiteFilter();
    renderEndpointFilter();
    renderRequests();
    renderScope();
    const query = scopeQuery() ? '?' + scopeQuery() : '';
    for (const format of ['speedscope', 'pprof', 'collapsed']) $('#export-' + format).href = 'api/' + format + query;
  }

  const visible = requests.filter((r) => state.scope.kind === 'request' ? r.id === state.scope.id : matchesFilters(r));
  const signature = state.scope.kind + state.scope.id + state.endpoint + state.site + visible.map((r) => r.id + ':' + r.samples + ':' + r.state).join(',');
  if (signature !== state.signature) {
    state.signature = signature;
    await loadView();
  }
}

function renderSiteFilter() {
  const select = $('#site-filter');
  // A single site needs no menu; one whose requests are gone stays listed while it is chosen.
  const sites = state.site && !state.sites.includes(state.site) ? [...state.sites, state.site] : state.sites;
  select.hidden = sites.length < 2;
  select.replaceChildren(el('option', { value: '' }, 'All sites'), ...sites.map((s) => el('option', { value: s }, s)));
  select.value = state.site;
}

function renderEndpointFilter() {
  const select = $('#endpoint-filter');
  const endpoints = [...new Set(state.requests.filter((r) => !state.site || r.site === state.site).map((r) => r.endpoint))].sort();
  const current = select.value;
  select.replaceChildren(el('option', { value: '' }, 'All endpoints'), ...endpoints.map((e) => el('option', { value: e }, e)));
  select.value = endpoints.includes(current) ? current : '';
}

function renderRequests() {
  const list = $('#requests');
  const rows = state.requests.filter(matchesFilters);
  $('#no-requests').hidden = state.requests.length > 0;
  $('#scope-all').classList.toggle('selected', state.scope.kind === 'all');
  list.replaceChildren(...rows.map((r) => {
    const time = new Date(r.start).toLocaleTimeString();
    const err = r.status >= 500 ? el('span', { class: 'badge err' }, r.status) : null;
    const sub = r.parent ? el('span', { class: 'badge sub', title: 'Called by another profiled request' }, 'sub-request') : null;
    const errors = r.fatal ? el('span', { class: 'badge err', title: 'A fatal error stopped it' }, 'fatal')
      : r.errors ? el('span', { class: 'badge warn', title: 'PHP warnings, notices and deprecations: see Errors' }, `${r.errors} error${r.errors > 1 ? 's' : ''}`) : null;
    const li = el('li', { title: r.uri, onclick: () => selectScope({ kind: 'request', id: r.id }) },
      el('span', { class: 'uri' }, r.method ? el('span', { class: 'method' }, r.method) : null, r.uri || '(no uri)'),
      el('span', { class: 'wall' }, r.done ? fmtNs(r.wall_ns) : el('span', { class: r.state }, `${r.state} ${fmtNs(r.elapsed_ns)}`)),
      el('span', { class: 'meta' },
        r.done
          ? `${time} · ${r.status || r.sapi} · CPU ${fmtNs(r.cpu_ns)} · ${fmtBytes(r.peak_memory)} · ${r.samples} samples`
          : `${time} · ${r.sapi} · thread ${r.pid} · ${r.samples} samples`,
        r.dropped ? ` · ${r.dropped} lost` : '', ' ', siteTag(r.site), ' ', err, ' ', errors, ' ', sub),
    );
    if (state.scope.kind === 'request' && state.scope.id === r.id) li.classList.add('selected');
    return li;
  }));
}

function renderScope() {
  const scope = $('#scope');
  const links = state.scope.kind === 'request' ? family(state.requests.find((x) => x.id === state.scope.id)) : [];
  $('#scope-family').hidden = links.length === 0;
  $('#scope-family').replaceChildren(...links);
  if (state.scope.kind === 'request') {
    const r = state.requests.find((x) => x.id === state.scope.id);
    scope.replaceChildren('Request ', el('strong', {}, r ? `${r.method} ${r.uri}` : state.scope.id),
      !r ? '' : r.done ? ` · ${fmtNs(r.wall_ns)} wall · ${fmtNs(r.cpu_ns)} CPU` : ` · ${r.state} after ${fmtNs(r.elapsed_ns)}`,
      ...counters(r ? [r] : [], ''));
  } else {
    const n = scopeRequestCount();
    const selected = state.requests.filter(matchesFilters);
    scope.replaceChildren(el('strong', {}, state.endpoint || 'All endpoints'), state.site ? ` of ${state.site}` : '', ` · ${n} request${n === 1 ? '' : 's'} merged`,
      ...counters(selected, n > 1 ? ' per request' : ''));
  }
}

// The requests a request called with nebula_propagation_headers(), oldest first.
export function subRequests(id) {
  return state.requests.filter((r) => r.parent === id).sort((a, b) => a.start.localeCompare(b.start));
}

function requestLink(r, text) {
  return el('a', { class: 'request-link', title: `${r.method} ${r.uri}`, onclick: () => selectScope({ kind: 'request', id: r.id }) }, text);
}

// family links a request to the one that called it and to the ones it called.
function family(r) {
  if (!r) return [];
  const out = [];
  if (r.parent) {
    const parent = state.requests.find((x) => x.id === r.parent);
    out.push('Called by ', parent ? requestLink(parent, `${parent.method} ${parent.uri}`) : `request ${r.parent} (not kept here)`);
  }
  const children = subRequests(r.id);
  if (children.length) {
    out.push(r.parent ? ' · ' : '', `Calls ${children.length} profiled service request${children.length > 1 ? 's' : ''}: `);
    children.forEach((c, i) => out.push(i ? ', ' : '', requestLink(c, `${c.method} ${c.uri} ${fmtNs(c.wall_ns)}`)));
  }
  return out;
}

// counters shows the application's own counters, nebula_count(), averaged over the requests.
function counters(requests, suffix) {
  const sums = new Map();
  for (const r of requests) {
    for (const [name, value] of Object.entries(r.metrics || {})) sums.set(name, (sums.get(name) || 0) + value);
  }
  return [...sums].sort(([a], [b]) => a.localeCompare(b)).map(([name, sum]) =>
    el('span', { class: 'counter', title: 'nebula_count()' + suffix }, ` · ${name} ${+(sum / requests.length).toFixed(2)}${suffix}`));
}

export function selectScope(scope) {
  state.scope = scope;
  state.zoom = null;
  state.expanded.clear();
  state.signature = '';
  graph.placed = false;
  graph.selected = null;
  writeHash();
  refreshList().catch(showError);
}
