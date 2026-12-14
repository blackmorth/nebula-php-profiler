// The views and the link to what is on screen (the URL hash).

import { api, scopeQuery, showError, state } from './core.js';
import { loadAdvice } from './advice.js';
import { loadTimeline } from './timeline.js';
import { drawFlame } from './flame.js';
import { expandHotPath, renderTree } from './tree.js';
import { renderEndpoints, renderFunctions } from './tables.js';
import { renderCompare } from './compare.js';
import { drawGraph } from './graph.js';
import { renderIO } from './io.js';
import { renderErrors } from './errors.js';
import { loadTrends } from './trends.js';

export async function loadView() {
  const q = scopeQuery();
  const suffix = q ? '?' + q : '';
  loadAdvice(suffix).catch(showError);
  if (state.view === 'flame' || state.view === 'tree' || state.view === 'graph') {
    state.profile = await api('api/profile?' + [q, state.group ? 'group=1' : ''].filter(Boolean).join('&'));
    if (state.view === 'flame') drawFlame();
    else if (state.view === 'graph') drawGraph();
    else if (state.unfoldHotPath) { state.unfoldHotPath = false; expandHotPath(); }
    else renderTree();
  } else if (state.view === 'io') {
    renderIO(await api('api/io' + suffix));
  } else if (state.view === 'errors') {
    renderErrors(await api('api/errors' + suffix));
  } else if (state.view === 'functions') {
    renderFunctions(await api('api/functions' + suffix));
  } else if (state.view === 'endpoints') {
    renderEndpoints((await api('api/endpoints')).filter((e) => !state.site || e.site === state.site));
  } else if (state.view === 'trends') {
    await loadTrends();
  } else if (state.view === 'compare') {
    await renderCompare();
  } else if (state.view === 'timeline') {
    await loadTimeline();
  }
}

const VIEWS = ['flame', 'graph', 'tree', 'io', 'errors', 'timeline', 'functions', 'endpoints', 'trends', 'compare'];

// The hash is a link to what is on screen: #view, then &request=ID when one request is selected,
// and &hot on an opened link to unfold the call tree along its most expensive path.
export function writeHash() {
  let hash = '#' + state.view;
  if (state.scope.kind === 'request') hash += '&request=' + encodeURIComponent(state.scope.id);
  if (location.hash !== hash) history.replaceState(null, '', hash);
}

export function applyHash() {
  const [view, ...rest] = location.hash.slice(1).split('&');
  const params = new URLSearchParams(rest.join('&'));
  if (params.has('request')) {
    state.scope = { kind: 'request', id: params.get('request') };
    state.signature = '';
  }
  state.unfoldHotPath = params.has('hot');
  showView(view);
}

export function showView(view) {
  if (!VIEWS.includes(view)) view = 'flame';
  state.view = view;
  writeHash();
  for (const tab of document.querySelectorAll('nav button')) tab.setAttribute('aria-selected', String(tab.dataset.view === view));
  for (const v of document.querySelectorAll('.view')) v.hidden = v.id !== 'view-' + view;
  loadView().catch(showError);
}
