// Nebula PHP Profiler — web interface. No dependency; data is always inserted as text, never as HTML,
// since function names and URIs come from the profiled application.
'use strict';

const $ = (sel) => document.querySelector(sel);

const state = {
  requests: [],
  endpoint: '',            // filter of the request list
  scope: { kind: 'all' },  // or { kind: 'request', id }
  unfoldHotPath: false,    // set by a link ending in &hot
  view: 'flame',
  signature: '',           // changes when new data arrived for the scope
  profile: null,
  zoom: null,              // flame graph node zoomed in
  expanded: new Set(),     // call tree paths
  sorts: {},
  // Fold the frames a library chains internally (call tree and flame graph); kept across visits.
  group: localStorage.getItem('nebula.group') !== '0',
};

// ── formatting ──────────────────────────────────────────────────────────

function fmtNs(ns) {
  if (!ns) return '0';
  if (ns < 1e6) return (ns / 1e3).toFixed(0) + ' µs';
  if (ns < 1e9) return (ns / 1e6).toFixed(ns < 1e7 ? 2 : 1) + ' ms';
  return (ns / 1e9).toFixed(2) + ' s';
}

function fmtBytes(b) {
  const sign = b < 0 ? '-' : '';
  b = Math.abs(b);
  if (b < 1024) return sign + b + ' B';
  if (b < 1048576) return sign + (b / 1024).toFixed(1) + ' KB';
  return sign + (b / 1048576).toFixed(1) + ' MB';
}

function fmtPct(part, total) {
  return total > 0 ? (100 * part / total).toFixed(1) + '%' : '';
}

function el(tag, attrs = {}, ...children) {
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

// ── API ─────────────────────────────────────────────────────────────────

async function api(path) {
  const res = await fetch(path, { cache: 'no-store' });
  if (!res.ok) throw new Error(path + ': ' + res.status);
  return res.json();
}

function scopeQuery() {
  if (state.scope.kind === 'request') return 'requests=' + encodeURIComponent(state.scope.id);
  return state.endpoint ? 'endpoint=' + encodeURIComponent(state.endpoint) : '';
}

function scopeRequestCount() {
  if (state.scope.kind === 'request') return 1;
  return state.requests.filter((r) => !state.endpoint || r.endpoint === state.endpoint).length;
}

// ── status and request list ─────────────────────────────────────────────

async function refreshList() {
  const [status, requests] = await Promise.all([api('api/status'), api('api/requests?limit=500')]);
  state.appNamespaces = status.app_namespaces;
  const s = $('#status');
  s.replaceChildren(
    `${status.requests} request${status.requests === 1 ? '' : 's'} · ${status.samples} samples`,
    status.dropped ? el('span', { class: 'warn' }, ` · ${status.dropped} lost`) : '',
    status.malformed ? el('span', { class: 'warn' }, ` · ${status.malformed} malformed`) : '',
    ` · agent ${status.version}`,
  );
  state.requests = requests;
  renderEndpointFilter();
  renderRequests();
  renderScope();
  $('#export').href = 'api/collapsed' + (scopeQuery() ? '?' + scopeQuery() : '');

  const visible = requests.filter((r) => state.scope.kind === 'request' ? r.id === state.scope.id : (!state.endpoint || r.endpoint === state.endpoint));
  const signature = state.scope.kind + state.scope.id + state.endpoint + visible.map((r) => r.id + ':' + r.samples + ':' + r.state).join(',');
  if (signature !== state.signature) {
    state.signature = signature;
    await loadView();
  }
}

function renderEndpointFilter() {
  const select = $('#endpoint-filter');
  const endpoints = [...new Set(state.requests.map((r) => r.endpoint))].sort();
  const current = select.value;
  select.replaceChildren(el('option', { value: '' }, 'All endpoints'), ...endpoints.map((e) => el('option', { value: e }, e)));
  select.value = endpoints.includes(current) ? current : '';
}

function renderRequests() {
  const list = $('#requests');
  const rows = state.requests.filter((r) => !state.endpoint || r.endpoint === state.endpoint);
  $('#no-requests').hidden = state.requests.length > 0;
  $('#scope-all').classList.toggle('selected', state.scope.kind === 'all');
  list.replaceChildren(...rows.map((r) => {
    const time = new Date(r.start).toLocaleTimeString();
    const err = r.status >= 500 ? el('span', { class: 'badge err' }, r.status) : null;
    const li = el('li', { title: r.uri, onclick: () => selectScope({ kind: 'request', id: r.id }) },
      el('span', { class: 'uri' }, r.method ? el('span', { class: 'method' }, r.method) : null, r.uri || '(no uri)'),
      el('span', { class: 'wall' }, r.done ? fmtNs(r.wall_ns) : el('span', { class: r.state }, `${r.state} ${fmtNs(r.elapsed_ns)}`)),
      el('span', { class: 'meta' },
        r.done
          ? `${time} · ${r.status || r.sapi} · CPU ${fmtNs(r.cpu_ns)} · ${fmtBytes(r.peak_memory)} · ${r.samples} samples`
          : `${time} · ${r.sapi} · thread ${r.pid} · ${r.samples} samples`,
        r.dropped ? ` · ${r.dropped} lost` : '', ' ', err),
    );
    if (state.scope.kind === 'request' && state.scope.id === r.id) li.classList.add('selected');
    return li;
  }));
}

function renderScope() {
  const scope = $('#scope');
  if (state.scope.kind === 'request') {
    const r = state.requests.find((x) => x.id === state.scope.id);
    scope.replaceChildren('Request ', el('strong', {}, r ? `${r.method} ${r.uri}` : state.scope.id),
      !r ? '' : r.done ? ` · ${fmtNs(r.wall_ns)} wall · ${fmtNs(r.cpu_ns)} CPU` : ` · ${r.state} after ${fmtNs(r.elapsed_ns)}`);
  } else {
    const n = scopeRequestCount();
    scope.replaceChildren(el('strong', {}, state.endpoint || 'All endpoints'), ` · ${n} request${n === 1 ? '' : 's'} merged`);
  }
}

function selectScope(scope) {
  state.scope = scope;
  state.zoom = null;
  state.expanded.clear();
  state.signature = '';
  writeHash();
  refreshList().catch(showError);
}

// ── views ───────────────────────────────────────────────────────────────

async function loadView() {
  const q = scopeQuery();
  const suffix = q ? '?' + q : '';
  if (state.view === 'flame' || state.view === 'tree') {
    state.profile = await api('api/profile?' + [q, state.group ? 'group=1' : ''].filter(Boolean).join('&'));
    if (state.view === 'flame') drawFlame();
    else if (state.unfoldHotPath) { state.unfoldHotPath = false; expandHotPath(); }
    else renderTree();
  } else if (state.view === 'functions') {
    renderFunctions(await api('api/functions' + suffix));
  } else if (state.view === 'endpoints') {
    renderEndpoints(await api('api/endpoints'));
  } else if (state.view === 'compare') {
    await renderCompare();
  }
}

const VIEWS = ['flame', 'tree', 'functions', 'endpoints', 'compare'];

// The hash is a link to what is on screen: #view, then &request=ID when one request is selected,
// and &hot on an opened link to unfold the call tree along its most expensive path.
function writeHash() {
  let hash = '#' + state.view;
  if (state.scope.kind === 'request') hash += '&request=' + encodeURIComponent(state.scope.id);
  if (location.hash !== hash) history.replaceState(null, '', hash);
}

function applyHash() {
  const [view, ...rest] = location.hash.slice(1).split('&');
  const params = new URLSearchParams(rest.join('&'));
  if (params.has('request')) {
    state.scope = { kind: 'request', id: params.get('request') };
    state.signature = '';
  }
  state.unfoldHotPath = params.has('hot');
  showView(view);
}

function showView(view) {
  if (!VIEWS.includes(view)) view = 'flame';
  state.view = view;
  writeHash();
  for (const tab of document.querySelectorAll('nav button')) tab.setAttribute('aria-selected', String(tab.dataset.view === view));
  for (const v of document.querySelectorAll('.view')) v.hidden = v.id !== 'view-' + view;
  loadView().catch(showError);
}

// ── flame graph ─────────────────────────────────────────────────────────

const ROW = 18;
let flameBoxes = [];

function hue(name) {
  let h = 0;
  for (let i = 0; i < name.length; i++) h = (h * 31 + name.charCodeAt(i)) >>> 0;
  return h;
}

// The first namespace segment, as the agent's libraryOf: "" for global functions, PHP's classes, {main}…
// Twig templates, named by the probe after their file: the application's own code, or a bundle's (@EasyAdmin/…).
const TEMPLATES = 'Templates';

function libraryOf(name) {
  if (name.startsWith('{') || name.startsWith('include ')) return '';
  const cls = name.split('::')[0];
  if (cls.endsWith('.twig')) return cls.startsWith('@') ? cls.slice(1).split('/')[0] : TEMPLATES;
  if (name.endsWith(' …')) return name.split(' ')[0]; // "Symfony › Twig …", folded by the agent
  const i = name.indexOf('\\');
  const j = name.indexOf('::');
  return i > 0 && (j < 0 || i < j) ? name.slice(0, i) : '';
}

// The name without its namespace: "Connection::executeQuery" for "Doctrine\\DBAL\\Connection::executeQuery".
function shortName(name) {
  if (name.startsWith('{') || name.startsWith('include ')) return name;
  const j = name.indexOf('::');
  const cls = j < 0 ? name : name.slice(0, j);
  const k = cls.lastIndexOf('\\');
  return k < 0 ? name : name.slice(k + 1);
}

function isAppLibrary(lib) {
  return (state.appNamespaces || ['App']).includes(lib);
}

// Colours say whose code it is: the application in green, each library in a hue of its own, PHP itself grey.
const LIBRARY_HUES = [210, 265, 28, 330, 190, 48, 290, 0];
function libraryColor(lib, name) {
  if (lib === '') {
    if (name === 'all' || name.startsWith('{') || name.startsWith('include ')) return 'hsl(220, 12%, 62%)';
    return 'hsl(220, 8%, 48%)';
  }
  if (isAppLibrary(lib)) return 'hsl(145, 55%, 46%)';
  if (lib === TEMPLATES) return 'hsl(168, 48%, 58%)';
  return `hsl(${LIBRARY_HUES[hue(lib) % LIBRARY_HUES.length]}, 58%, 60%)`;
}

function frameColor(name, match) {
  if (match === false) return '#2a2f38';
  if (match === true) return '#f59e0b';
  return libraryColor(libraryOf(name), name);
}

function pathTo(node, target, path = []) {
  path.push(node);
  if (node === target) return path;
  for (const c of node.children || []) {
    if (pathTo(c, target, path)) return path;
  }
  path.pop();
  return null;
}

function maxDepth(node) {
  let d = 0;
  for (const c of node.children || []) d = Math.max(d, maxDepth(c));
  return d + 1;
}

function drawFlame() {
  const canvas = $('#flame');
  const root = state.profile && state.profile.tree;
  const wrap = canvas.parentElement;
  const width = wrap.clientWidth - 32;
  const ctx = canvas.getContext('2d');
  const dpr = window.devicePixelRatio || 1;
  flameBoxes = [];
  if (!root || !root.wall_ns) {
    canvas.width = width * dpr; canvas.height = 40 * dpr;
    canvas.style.height = '40px';
    ctx.scale(dpr, dpr);
    ctx.fillStyle = '#8b95a5';
    ctx.font = '13px system-ui';
    ctx.fillText('No samples for this selection yet.', 4, 24);
    return;
  }
  const zoom = state.zoom && pathTo(root, state.zoom) ? state.zoom : root;
  const ancestors = pathTo(root, zoom).slice(0, -1);
  const rows = ancestors.length + maxDepth(zoom);
  const height = rows * ROW + 4;
  canvas.width = width * dpr;
  canvas.height = height * dpr;
  canvas.style.height = height + 'px';
  ctx.scale(dpr, dpr);
  ctx.font = '12px ' + getComputedStyle(document.body).getPropertyValue('--mono');
  ctx.textBaseline = 'middle';

  const term = $('#flame-search').value.trim().toLowerCase();
  const matchOf = (name) => (term ? name.toLowerCase().includes(term) : undefined);

  const box = (node, x, w, depth, dim) => {
    const y = depth * ROW;
    const m = matchOf(node.name);
    ctx.fillStyle = dim ? '#3a3f48' : frameColor(node.name, m);
    ctx.fillRect(x, y, Math.max(w - 1, 0.5), ROW - 1);
    if (w > 40) {
      ctx.save();
      ctx.beginPath();
      ctx.rect(x, y, w - 4, ROW);
      ctx.clip();
      ctx.fillStyle = m === false || dim ? '#8b95a5' : '#111';
      ctx.fillText(node.name.endsWith(' …') ? node.name : shortName(node.name), x + 4, y + ROW / 2);
      ctx.restore();
    }
    flameBoxes.push({ x, y, w, node });
    libraries.add(libraryOf(node.name));
  };
  const libraries = new Set();

  ancestors.forEach((node, depth) => box(node, 0, width, depth, true));
  const scale = width / zoom.wall_ns;
  const walk = (node, x, depth) => {
    const w = node.wall_ns * scale;
    if (w < 0.3) return;
    box(node, x, w, depth, false);
    let cx = x;
    for (const c of node.children || []) {
      walk(c, cx, depth + 1);
      cx += c.wall_ns * scale;
    }
  };
  walk(zoom, 0, ancestors.length);
  renderLegend(libraries);
}

function renderLegend(libraries) {
  const rank = (l) => (isAppLibrary(l) ? 2 : l === TEMPLATES ? 1 : 0);
  const libs = [...libraries].filter((l) => l !== '').sort((a, b) => rank(b) - rank(a) || a.localeCompare(b));
  const item = (color, label) => el('span', { class: 'legend-item' }, el('i', { style: `background:${color}` }), label);
  $('#flame-legend').replaceChildren(
    ...libs.map((l) => item(libraryColor(l, l), isAppLibrary(l) ? `${l} (your code)` : l === TEMPLATES ? 'Twig templates' : l)),
    item(libraryColor('', 'x'), 'PHP functions'),
  );
}

function setGroup(on) {
  state.group = on;
  localStorage.setItem('nebula.group', on ? '1' : '0');
  for (const box of document.querySelectorAll('.group-libraries')) box.checked = on;
  state.zoom = null;
  state.expanded.clear();
  loadView().catch(showError);
}

function flameHit(ev) {
  const rect = $('#flame').getBoundingClientRect();
  const x = ev.clientX - rect.left;
  const y = ev.clientY - rect.top;
  for (let i = flameBoxes.length - 1; i >= 0; i--) {
    const b = flameBoxes[i];
    if (x >= b.x && x <= b.x + b.w && y >= b.y && y < b.y + ROW) return b.node;
  }
  return null;
}

function showTooltip(ev, node) {
  const tt = $('#tooltip');
  if (!node) { tt.hidden = true; return; }
  const total = state.profile.tree.wall_ns;
  const dl = el('dl', {},
    el('dt', {}, 'Inclusive'), el('dd', {}, `${fmtNs(node.wall_ns)} (${fmtPct(node.wall_ns, total)})`),
    el('dt', {}, 'Self'), el('dd', {}, fmtNs(node.self_ns)),
    el('dt', {}, 'CPU'), el('dd', {}, fmtNs(node.cpu_ns)),
    el('dt', {}, 'Samples'), el('dd', {}, node.samples),
  );
  tt.replaceChildren(el('div', { class: 'fn' }, node.name), dl);
  tt.hidden = false;
  const x = Math.min(ev.clientX + 14, window.innerWidth - tt.offsetWidth - 8);
  const y = Math.min(ev.clientY + 14, window.innerHeight - tt.offsetHeight - 8);
  tt.style.left = x + 'px';
  tt.style.top = y + 'px';
}

// ── call tree ───────────────────────────────────────────────────────────

function expandHotPath() {
  const root = state.profile && state.profile.tree;
  if (!root) return;
  state.expanded.clear();
  let node = root;
  let path = '';
  while (node) {
    path += '/' + node.name;
    state.expanded.add(path);
    const next = (node.children || [])[0];
    if (!next || next.wall_ns < root.wall_ns * 0.05) break;
    node = next;
  }
  renderTree();
}

function subtreeMatches(node, term, memo) {
  if (memo.has(node)) return memo.get(node);
  let m = node.name.toLowerCase().includes(term);
  for (const c of node.children || []) if (subtreeMatches(c, term, memo)) m = true;
  memo.set(node, m);
  return m;
}

function renderTree() {
  const body = $('#tree-body');
  const root = state.profile && state.profile.tree;
  if (!root || !root.wall_ns) {
    body.replaceChildren(el('tr', {}, el('td', { colspan: 6, class: 'empty' }, 'No samples for this selection yet.')));
    return;
  }
  if (state.expanded.size === 0) { expandHotPath(); return; }
  const term = $('#tree-search').value.trim().toLowerCase();
  const memo = new Map();
  const total = root.wall_ns;
  const rows = [];
  const walk = (node, depth, path) => {
    if (rows.length > 3000) return;
    if (term && !subtreeMatches(node, term, memo)) return;
    const p = path + '/' + node.name;
    const open = term ? true : state.expanded.has(p);
    const hasKids = (node.children || []).length > 0;
    const width = Math.max(1, Math.round(60 * node.wall_ns / total));
    rows.push(el('tr', {},
      el('td', { class: 'name', style: `--depth:${depth}`, title: node.name, onclick: () => {
        if (state.expanded.has(p)) state.expanded.delete(p); else state.expanded.add(p);
        renderTree();
      } }, el('span', { class: 'twisty' }, hasKids ? (open ? '▾' : '▸') : ''),
        el('i', { class: 'lib', style: `background:${libraryColor(libraryOf(node.name), node.name)}` }),
        node.name.endsWith(' …') ? node.name : shortName(node.name)),
      el('td', { class: 'num' }, el('span', { class: 'bar', style: `width:${width}px` }), fmtNs(node.wall_ns)),
      el('td', { class: 'num' }, fmtPct(node.wall_ns, total)),
      el('td', { class: 'num' }, fmtNs(node.self_ns)),
      el('td', { class: 'num' }, fmtNs(node.cpu_ns)),
      el('td', { class: 'num' }, node.samples),
    ));
    if (open) for (const c of node.children || []) walk(c, depth + 1, p);
  };
  walk(root, 0, '');
  body.replaceChildren(...rows);
}

// ── sortable tables ─────────────────────────────────────────────────────

function sortRows(tableId, rows, defaultKey) {
  const sort = state.sorts[tableId] || { key: defaultKey, asc: false };
  state.sorts[tableId] = sort;
  for (const th of document.querySelectorAll(`#${tableId} th`)) {
    th.classList.toggle('sorted', th.dataset.key === sort.key);
    th.classList.toggle('asc', th.dataset.key === sort.key && sort.asc);
  }
  return rows.sort((a, b) => {
    const x = a[sort.key], y = b[sort.key];
    const c = typeof x === 'string' ? x.localeCompare(y) : (x - y);
    return sort.asc ? c : -c;
  });
}

function bindSort(tableId, rerender) {
  for (const th of document.querySelectorAll(`#${tableId} th`)) {
    th.addEventListener('click', () => {
      const s = state.sorts[tableId];
      state.sorts[tableId] = { key: th.dataset.key, asc: s && s.key === th.dataset.key ? !s.asc : th.dataset.key === 'name' || th.dataset.key === 'endpoint' };
      rerender();
    });
  }
}

let lastFunctions = [];
function renderFunctions(rows) {
  lastFunctions = rows;
  const term = $('#fn-search').value.trim().toLowerCase();
  const data = rows
    .filter((f) => !term || f.name.toLowerCase().includes(term))
    .map((f) => ({ ...f, avg_ns: f.calls ? f.counted_wall_ns / f.calls : 0 }));
  const sorted = sortRows('fn-table', data, 'self_ns').slice(0, 1000);
  $('#fn-table tbody').replaceChildren(...sorted.map((f) => el('tr', {},
    el('td', { class: 'name', title: f.name }, f.name),
    el('td', { class: 'num' }, fmtNs(f.self_ns)),
    el('td', { class: 'num' }, fmtNs(f.inclusive_ns)),
    el('td', { class: 'num' }, fmtNs(f.self_cpu_ns)),
    el('td', { class: 'num' }, f.calls ? f.calls.toLocaleString() : ''),
    el('td', { class: 'num' }, f.calls ? fmtNs(f.counted_wall_ns) : ''),
    el('td', { class: 'num' }, f.calls ? fmtNs(f.avg_ns) : ''),
    el('td', { class: 'num' }, f.calls ? fmtNs(f.max_call_ns) : ''),
    el('td', { class: 'num' }, f.calls ? fmtBytes(f.memory) : ''),
  )));
}

let lastEndpoints = [];
function renderEndpoints(rows) {
  lastEndpoints = rows;
  const data = rows.map((e) => ({ ...e, total_ns: e.avg_wall_ns * e.requests }));
  $('#ep-table tbody').replaceChildren(...sortRows('ep-table', data, 'total_ns').map((e) => el('tr', {
    class: 'clickable', title: 'Show the requests of this endpoint',
    onclick: () => { state.endpoint = e.endpoint; $('#endpoint-filter').value = e.endpoint; selectScope({ kind: 'all' }); showView('flame'); },
  },
    el('td', { class: 'name' }, e.endpoint),
    el('td', { class: 'num' }, e.requests),
    el('td', { class: 'num' }, fmtNs(e.total_ns)),
    el('td', { class: 'num' }, fmtNs(e.avg_wall_ns)),
    el('td', { class: 'num' }, fmtNs(e.p95_wall_ns)),
    el('td', { class: 'num' }, fmtNs(e.max_wall_ns)),
    el('td', { class: 'num' }, fmtNs(e.avg_cpu_ns)),
    el('td', { class: 'num' }, fmtBytes(e.peak_memory)),
  )));
}

// ── compare ─────────────────────────────────────────────────────────────

let lastCompare = [];
async function renderCompare() {
  const select = $('#baseline');
  const current = select.value;
  const done = state.requests.filter((r) => r.done);
  select.replaceChildren(...done.map((r) => el('option', { value: r.id }, `${new Date(r.start).toLocaleTimeString()} ${r.method} ${r.uri} (${fmtNs(r.wall_ns)})`)));
  if (done.some((r) => r.id === current)) select.value = current;
  else if (done.length > 1) select.value = done[done.length - 1].id;
  if (!select.value) {
    $('#cmp-table tbody').replaceChildren(el('tr', {}, el('td', { colspan: 7, class: 'empty' }, 'Profile at least two requests to compare them.')));
    return;
  }
  const q = scopeQuery();
  const [base, cur] = await Promise.all([
    api('api/functions?requests=' + encodeURIComponent(select.value)),
    api('api/functions' + (q ? '?' + q : '')),
  ]);
  const n = Math.max(scopeRequestCount(), 1);
  const rows = new Map();
  const row = (name) => rows.get(name) || rows.set(name, { name, base_self: 0, cur_self: 0, base_incl: 0, cur_incl: 0 }).get(name);
  for (const f of base) { const r = row(f.name); r.base_self = f.self_ns; r.base_incl = f.inclusive_ns; }
  for (const f of cur) { const r = row(f.name); r.cur_self = f.self_ns / n; r.cur_incl = f.inclusive_ns / n; }
  lastCompare = [...rows.values()].map((r) => ({ ...r, delta_self: r.cur_self - r.base_self, delta_incl: r.cur_incl - r.base_incl }));
  drawCompare();
}

function drawCompare() {
  const delta = (d) => el('td', { class: 'num ' + (d > 0 ? 'delta-up' : d < 0 ? 'delta-down' : '') }, (d > 0 ? '+' : d < 0 ? '−' : '') + fmtNs(Math.abs(d)));
  const sorted = sortRows('cmp-table', lastCompare.filter((r) => r.delta_self || r.delta_incl), 'delta_incl').slice(0, 1000);
  $('#cmp-table tbody').replaceChildren(...sorted.map((r) => el('tr', {},
    el('td', { class: 'name', title: r.name }, r.name),
    el('td', { class: 'num' }, fmtNs(r.base_self)),
    el('td', { class: 'num' }, fmtNs(r.cur_self)),
    delta(r.delta_self),
    el('td', { class: 'num' }, fmtNs(r.base_incl)),
    el('td', { class: 'num' }, fmtNs(r.cur_incl)),
    delta(r.delta_incl),
  )));
}

// ── wiring ──────────────────────────────────────────────────────────────

function showError(err) {
  $('#status').replaceChildren(el('span', { class: 'warn' }, 'agent unreachable: ' + err.message));
}

function init() {
  for (const tab of document.querySelectorAll('nav button')) tab.addEventListener('click', () => showView(tab.dataset.view));
  $('#refresh').addEventListener('click', () => { state.signature = ''; refreshList().catch(showError); });
  $('#reset').addEventListener('click', async () => {
    if (!confirm('Forget every profiled request kept by the agent?')) return;
    await fetch('api/reset', { method: 'POST' });
    selectScope({ kind: 'all' });
  });
  $('#scope-all').addEventListener('click', () => selectScope({ kind: 'all' }));
  $('#endpoint-filter').addEventListener('change', (e) => { state.endpoint = e.target.value; selectScope({ kind: 'all' }); });

  const canvas = $('#flame');
  canvas.addEventListener('mousemove', (e) => showTooltip(e, flameHit(e)));
  canvas.addEventListener('mouseleave', () => { $('#tooltip').hidden = true; });
  canvas.addEventListener('click', (e) => { const n = flameHit(e); if (n) { state.zoom = n; drawFlame(); } });
  $('#flame-unzoom').addEventListener('click', () => { state.zoom = null; drawFlame(); });
  $('#flame-search').addEventListener('input', drawFlame);
  for (const box of document.querySelectorAll('.group-libraries')) {
    box.checked = state.group;
    box.addEventListener('change', () => setGroup(box.checked));
  }
  window.addEventListener('resize', () => { if (state.view === 'flame') drawFlame(); });

  $('#tree-search').addEventListener('input', renderTree);
  $('#tree-expand').addEventListener('click', expandHotPath);
  $('#fn-search').addEventListener('input', () => renderFunctions(lastFunctions));
  bindSort('fn-table', () => renderFunctions(lastFunctions));
  bindSort('ep-table', () => renderEndpoints(lastEndpoints));
  bindSort('cmp-table', drawCompare);
  $('#baseline').addEventListener('change', () => renderCompare().catch(showError));

  window.addEventListener('hashchange', applyHash);
  if (location.hash) applyHash();
  refreshList().catch(showError);
  setInterval(() => { if ($('#auto').checked && !document.hidden) refreshList().catch(showError); }, 2000);
}

init();
