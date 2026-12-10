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
  metric: 'wall',          // flame graph and call graph width: wall or memory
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
  state.requests = requests;
  // Polled every 2 s: the list (500 rows, and the endpoint menu, open or not) is rebuilt only when it changed.
  const listSignature = JSON.stringify([{ ...status, uptime_seconds: 0 }, requests, state.scope, state.endpoint]);
  if (listSignature !== state.listSignature) {
    state.listSignature = listSignature;
    const s = $('#status');
    s.replaceChildren(
      `${status.requests} request${status.requests === 1 ? '' : 's'} · ${status.samples} samples`,
      status.dropped ? el('span', { class: 'warn' }, ` · ${status.dropped} lost`) : '',
      status.malformed ? el('span', { class: 'warn' }, ` · ${status.malformed} malformed`) : '',
      ` · agent ${status.version}`,
    );
    renderEndpointFilter();
    renderRequests();
    renderScope();
    $('#export').href = 'api/collapsed' + (scopeQuery() ? '?' + scopeQuery() : '');
  }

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
  graph.placed = false;
  graph.selected = null;
  writeHash();
  refreshList().catch(showError);
}

// ── views ───────────────────────────────────────────────────────────────

async function loadView() {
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
  } else if (state.view === 'functions') {
    renderFunctions(await api('api/functions' + suffix));
  } else if (state.view === 'endpoints') {
    renderEndpoints(await api('api/endpoints'));
  } else if (state.view === 'compare') {
    await renderCompare();
  } else if (state.view === 'timeline') {
    await loadTimeline();
  }
}

const VIEWS = ['flame', 'graph', 'tree', 'io', 'timeline', 'functions', 'endpoints', 'compare'];

// ── recommendations ─────────────────────────────────────────────────────

let adviceKey = '';
// Open until the user folds it; kept across visits.
let adviceOpen = localStorage.getItem('nebula.advice') !== '0';
async function loadAdvice(suffix) {
  const box = $('#advice');
  if (state.view === 'endpoints' || state.view === 'compare') { box.hidden = true; return; }
  const key = suffix + '|' + state.signature;
  if (key === adviceKey) { box.hidden = !box.childElementCount; return; }
  adviceKey = key;
  const list = await api('api/recommendations' + suffix);
  if (!list.length) { box.hidden = true; box.replaceChildren(); return; }
  const high = list.filter((r) => r.severity === 'high').length;
  const details = el('details', {},
    el('summary', {}, `${list.length} problem${list.length > 1 ? 's' : ''} found`, high ? ` · ${high} serious` : '',
      ' — ', list[0].title),
    el('ol', {}, ...list.map((r) => el('li', {},
      el('span', { class: 'sev ' + r.severity }, r.severity),
      el('span', { class: 'title' }, r.title, r.impact_ns ? ` (≈ ${fmtNs(r.impact_ns)} per request)` : ''),
      el('span', { class: 'detail' + (r.id.startsWith('loop') || r.id === 'slow-query' ? ' code' : '') }, r.detail),
      el('span', { class: 'fix' }, r.fix)))));
  details.open = adviceOpen;
  details.addEventListener('toggle', () => { adviceOpen = details.open; localStorage.setItem('nebula.advice', adviceOpen ? '1' : '0'); });
  box.replaceChildren(details);
  box.hidden = false;
}

// ── timeline ────────────────────────────────────────────────────────────

const timeline = { data: null, id: null, start: 0, end: 1, boxes: [], drag: null };
const TL_ROW = 16;
const LANE = 14;
const KIND_COLORS = { sql: '#93b4ff', http: '#c4a5ff', file: '#e5d27a', cache: '#6ee7c8', queue: '#fdba74', exec: '#fda4af', sleep: '#a8b3c2' };

async function loadTimeline() {
  const hint = $('#timeline-hint');
  if (state.scope.kind !== 'request') {
    hint.hidden = false; timeline.data = null; drawTimeline(); return;
  }
  hint.hidden = true;
  const id = state.scope.id;
  const data = await api(`api/timeline/${encodeURIComponent(id)}` + (state.group ? '?group=1' : ''));
  if (timeline.id !== id) { timeline.start = 0; timeline.end = Math.max(data.wall_ns, 1); }
  timeline.id = id;
  timeline.data = data;
  drawTimeline();
}

// Consecutive samples with the same frame at the same depth become one box, as in a flame chart.
function timelineSpans(data) {
  const spans = [];
  const open = [];
  // Ticks drift: a sample may start a little after the previous one ended and still continue the same frames.
  const gap = Math.max(data.interval_ns, 1) * 1.5;
  for (const s of data.samples) {
    const frames = data.stacks[s.stack];
    // A sample is taken at the end of the time it stands for.
    const end = s.offset_ns;
    const start = Math.max(s.offset_ns - s.duration_ns, 0);
    let d = 0;
    while (d < frames.length && d < open.length && open[d].name === frames[d] && start - open[d].end <= gap) {
      open[d].end = end; d++;
    }
    for (let k = d; k < open.length; k++) spans.push(open[k]);
    open.length = d;
    for (let k = d; k < frames.length; k++) open.push({ name: frames[k], depth: k, start, end });
  }
  spans.push(...open);
  return spans;
}

function drawTimeline() {
  const canvas = $('#timeline');
  const ctx = canvas.getContext('2d');
  const dpr = window.devicePixelRatio || 1;
  const width = canvas.parentElement.clientWidth;
  const data = timeline.data;
  timeline.boxes = [];
  if (!data || !data.samples.length) {
    canvas.width = width * dpr; canvas.height = 30 * dpr; canvas.style.height = '30px';
    ctx.scale(dpr, dpr);
    if (data) { ctx.fillStyle = '#8b95a5'; ctx.font = '13px system-ui'; ctx.fillText('No samples in this request.', 4, 20); }
    return;
  }
  if (!data.spans) data.spans = timelineSpans(data);
  const depth = Math.max(...data.spans.map((sp) => sp.depth)) + 1;
  const kinds = [...new Set(data.events.map((e) => e.kind))];
  const AXIS = 20;
  const flameTop = AXIS;
  const lanesTop = flameTop + depth * TL_ROW + 10;
  const height = lanesTop + kinds.length * (LANE + 4) + 6;
  canvas.width = width * dpr; canvas.height = height * dpr; canvas.style.height = height + 'px';
  ctx.scale(dpr, dpr);
  ctx.font = '11px ' + getComputedStyle(document.body).getPropertyValue('--mono');
  ctx.textBaseline = 'middle';
  const { start, end } = timeline;
  const scale = width / (end - start);
  const x = (ns) => (ns - start) * scale;

  // Axis: about 8 ticks on round values.
  const step = niceStep((end - start) / 8);
  ctx.fillStyle = '#8b95a5';
  ctx.strokeStyle = '#2c323c';
  for (let t = Math.ceil(start / step) * step; t <= end; t += step) {
    const px = Math.round(x(t)) + 0.5;
    ctx.beginPath(); ctx.moveTo(px, AXIS - 4); ctx.lineTo(px, height); ctx.stroke();
    ctx.fillText(fmtNs(t), px + 3, 8);
  }
  const libraries = new Set();
  for (const sp of data.spans) {
    if (sp.end < start || sp.start > end) continue;
    const x0 = Math.max(x(sp.start), 0);
    const w = Math.min(x(sp.end), width) - x0;
    if (w < 0.4) continue;
    const y = flameTop + sp.depth * TL_ROW;
    ctx.fillStyle = frameColor(sp.name);
    ctx.fillRect(x0, y, Math.max(w - 0.5, 0.5), TL_ROW - 1);
    libraries.add(libraryOf(sp.name));
    if (w > 36) {
      ctx.save(); ctx.beginPath(); ctx.rect(x0, y, w - 3, TL_ROW); ctx.clip();
      ctx.fillStyle = '#111';
      ctx.fillText(shortName(sp.name), x0 + 3, y + TL_ROW / 2);
      ctx.restore();
    }
    timeline.boxes.push({ x: x0, y, w, h: TL_ROW, span: sp });
  }
  kinds.forEach((k, i) => {
    const y = lanesTop + i * (LANE + 4);
    ctx.fillStyle = '#1b2028';
    ctx.fillRect(0, y, width, LANE);
    for (const e of data.events) {
      if (e.kind !== k) continue;
      const e0 = e.offset_ns, e1 = e.offset_ns + e.duration_ns;
      if (e1 < start || e0 > end) continue;
      const x0 = Math.max(x(e0), 0);
      const w = Math.max(Math.min(x(e1), width) - x0, 1.5);
      ctx.fillStyle = e.status === 1 || (e.status >= 400) ? '#f87171' : KIND_COLORS[k] || '#ccc';
      ctx.fillRect(x0, y + 1, w, LANE - 2);
      timeline.boxes.push({ x: x0, y, w, h: LANE, event: e });
    }
    ctx.fillStyle = '#e6e9ef';
    ctx.fillText(KIND_LABELS[k] || k, 3, y + LANE / 2);
  });
}

function niceStep(raw) {
  const p = Math.pow(10, Math.floor(Math.log10(Math.max(raw, 1))));
  for (const m of [1, 2, 5, 10]) if (m * p >= raw) return m * p;
  return 10 * p;
}

function timelineHit(ev) {
  const rect = $('#timeline').getBoundingClientRect();
  const px = ev.clientX - rect.left, py = ev.clientY - rect.top;
  for (let i = timeline.boxes.length - 1; i >= 0; i--) {
    const b = timeline.boxes[i];
    if (px >= b.x && px <= b.x + b.w && py >= b.y && py < b.y + b.h) return b;
  }
  return null;
}

function showTimelineTooltip(ev) {
  const tt = $('#tooltip');
  const b = timeline.drag ? null : timelineHit(ev);
  if (!b) { tt.hidden = true; return; }
  if (b.span) {
    tt.replaceChildren(el('div', { class: 'fn' }, b.span.name), el('dl', {},
      el('dt', {}, 'From'), el('dd', {}, fmtNs(b.span.start)),
      el('dt', {}, 'Duration'), el('dd', {}, fmtNs(b.span.end - b.span.start))));
  } else {
    const e = b.event;
    tt.replaceChildren(el('div', { class: 'fn' }, e.label || e.fingerprint), el('dl', {},
      el('dt', {}, 'Kind'), el('dd', {}, KIND_LABELS[e.kind] || e.kind),
      el('dt', {}, 'From'), el('dd', {}, fmtNs(e.offset_ns)),
      el('dt', {}, 'Duration'), el('dd', {}, fmtNs(e.duration_ns)),
      ...(e.status ? [el('dt', {}, 'Status'), el('dd', {}, e.status === 1 ? 'failed' : String(e.status))] : []),
      ...(e.origin ? [el('dt', {}, 'From code'), el('dd', {}, e.origin)] : [])));
  }
  tt.hidden = false;
  tt.style.left = Math.min(ev.clientX + 14, window.innerWidth - tt.offsetWidth - 8) + 'px';
  tt.style.top = Math.min(ev.clientY + 14, window.innerHeight - tt.offsetHeight - 8) + 'px';
}

function bindTimeline() {
  const canvas = $('#timeline');
  const total = () => (timeline.data ? Math.max(timeline.data.wall_ns, 1) : 1);
  const clamp = () => {
    const span = Math.min(Math.max(timeline.end - timeline.start, 10_000), total());
    timeline.start = Math.min(Math.max(timeline.start, 0), total() - span);
    timeline.end = timeline.start + span;
  };
  canvas.addEventListener('wheel', (ev) => {
    if (!timeline.data) return;
    ev.preventDefault();
    const rect = canvas.getBoundingClientRect();
    const at = timeline.start + (ev.clientX - rect.left) / rect.width * (timeline.end - timeline.start);
    const factor = ev.deltaY < 0 ? 0.8 : 1.25;
    timeline.start = at - (at - timeline.start) * factor;
    timeline.end = at + (timeline.end - at) * factor;
    clamp(); drawTimeline();
  }, { passive: false });
  canvas.addEventListener('mousedown', (ev) => {
    timeline.drag = { x: ev.clientX, start: timeline.start, end: timeline.end };
    canvas.classList.add('dragging');
  });
  window.addEventListener('mouseup', () => { timeline.drag = null; canvas.classList.remove('dragging'); });
  window.addEventListener('mousemove', (ev) => {
    if (!timeline.drag) return;
    const d = timeline.drag;
    const shift = (d.x - ev.clientX) / canvas.getBoundingClientRect().width * (d.end - d.start);
    timeline.start = d.start + shift; timeline.end = d.end + shift;
    clamp(); drawTimeline();
  });
  canvas.addEventListener('mousemove', showTimelineTooltip);
  canvas.addEventListener('mouseleave', () => { $('#tooltip').hidden = true; });
  canvas.addEventListener('dblclick', (ev) => {
    const b = timelineHit(ev);
    if (b && b.span) { timeline.start = b.span.start; timeline.end = b.span.end; clamp(); drawTimeline(); }
  });
  $('#timeline-reset').addEventListener('click', () => { timeline.start = 0; timeline.end = total(); drawTimeline(); });
  window.addEventListener('resize', () => { if (state.view === 'timeline') drawTimeline(); });
}

// ── bookmarklet ─────────────────────────────────────────────────────────

// Toggles the nebula_profile cookie on the current site, then reloads: the extension profiles every request that
// carries the cookie (nebula.trigger_key, when set, must be its value).
function bookmarkletCode(key) {
  const value = JSON.stringify(key || '1');
  return 'javascript:(()=>{const v=' + value + ',on=document.cookie.split("; ").some(c=>c.startsWith("nebula_profile="));' +
    'document.cookie="nebula_profile="+(on?";max-age=0":encodeURIComponent(v)+";max-age=86400")+";path=/;SameSite=Lax";' +
    'alert("Nebula profiling "+(on?"off":"on")+" for "+location.host);location.reload()})()';
}

function bindBookmarklet() {
  const link = $('#bookmarklet');
  const input = $('#bookmarklet-key');
  input.value = localStorage.getItem('nebula.trigger_key') || '';
  const update = () => { link.href = bookmarkletCode(input.value.trim()); localStorage.setItem('nebula.trigger_key', input.value.trim()); };
  input.addEventListener('input', update);
  link.addEventListener('click', (ev) => { ev.preventDefault(); alert('Drag this button to your bookmarks bar, then click it on a page of your site.'); });
  update();
}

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
  const size = state.metric === 'memory' ? (n) => n.mem_bytes || 0 : (n) => n.wall_ns;
  if (!root || !size(root)) {
    canvas.width = width * dpr; canvas.height = 40 * dpr;
    canvas.style.height = '40px';
    ctx.scale(dpr, dpr);
    ctx.fillStyle = '#8b95a5';
    ctx.font = '13px system-ui';
    ctx.fillText(root && state.metric === 'memory' ? 'No memory allocated in the samples of this selection.' : 'No samples for this selection yet.', 4, 24);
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
  const scale = width / Math.max(size(zoom), 1);
  const walk = (node, x, depth) => {
    const w = size(node) * scale;
    if (w < 0.3) return;
    box(node, x, w, depth, false);
    let cx = x;
    for (const c of node.children || []) {
      walk(c, cx, depth + 1);
      cx += size(c) * scale;
    }
  };
  walk(zoom, 0, ancestors.length);
  renderLegend(libraries);
}

function legendItem(swatch, label) {
  return el('span', { class: 'legend-item' }, typeof swatch === 'string' ? el('i', { style: `background:${swatch}` }) : swatch, label);
}

function renderLegend(libraries, target = '#flame-legend', before = [], after = []) {
  const rank = (l) => (isAppLibrary(l) ? 2 : l === TEMPLATES ? 1 : 0);
  const libs = [...libraries].filter((l) => l !== '').sort((a, b) => rank(b) - rank(a) || a.localeCompare(b));
  $(target).replaceChildren(
    ...before,
    ...libs.map((l) => legendItem(libraryColor(l, l), isAppLibrary(l) ? `${l} (your code)` : l === TEMPLATES ? 'Twig templates' : l)),
    legendItem(libraryColor('', 'x'), 'PHP functions'),
    ...after,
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
    el('dt', {}, 'Allocated'), el('dd', {}, `${fmtBytes(node.mem_bytes || 0)} (self ${fmtBytes(node.self_mem_bytes || 0)})`),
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
      el('td', { class: 'num' }, node.mem_bytes ? fmtBytes(node.mem_bytes) : ''),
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
    el('td', { class: 'num' }, f.inclusive_mem_bytes ? fmtBytes(f.inclusive_mem_bytes) : ''),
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

// ── call graph ──────────────────────────────────────────────────────────
// One box per function, whatever the paths that reach it, and one arrow per caller → callee: where the call
// tree repeats a function under every caller, the graph shows how the time converges on it.

const graph = { x: 0, y: 0, k: 1, nodes: [], selected: null, width: 0, height: 0 };

// Functions and calls of the profile, merged by name. Inclusive time counts a function once per stack even
// when it recurses.
function buildGraph(root) {
  const nodes = new Map();
  const edges = new Map();
  const node = (name) => {
    let n = nodes.get(name);
    if (!n) { n = { name, wall_ns: 0, self_ns: 0, cpu_ns: 0, samples: 0, out: [], in: [] }; nodes.set(name, n); }
    return n;
  };
  const onPath = new Map();
  const walk = (t, parent) => {
    const n = node(t.name);
    if (!onPath.get(t.name)) { n.wall_ns += t.wall_ns; n.cpu_ns += t.cpu_ns; n.samples += t.samples; }
    n.self_ns += t.self_ns;
    if (parent && parent !== t.name) {
      const key = parent + '\u0000' + t.name;
      const e = edges.get(key) || { from: parent, to: t.name, wall_ns: 0 };
      e.wall_ns += t.wall_ns;
      edges.set(key, e);
    }
    onPath.set(t.name, (onPath.get(t.name) || 0) + 1);
    for (const c of t.children || []) walk(c, t.name);
    onPath.set(t.name, onPath.get(t.name) - 1);
  };
  for (const c of root.children || []) walk(c, null);
  return { nodes, edges: [...edges.values()] };
}

// The most expensive way down, as the call tree's "Expand hot path".
function hotPath(root) {
  const names = [];
  let t = (root.children || [])[0];
  while (t && t.wall_ns >= root.wall_ns * 0.05) {
    names.push(t.name);
    t = (t.children || [])[0];
  }
  return names;
}

const NODE_H = 38;
const LAYER_GAP = 34;
const NODE_GAP = 18;

function layoutGraph(nodes, edges) {
  // Layers by longest path from the roots, after dropping the arrows that close a cycle.
  const byName = new Map(nodes.map((n) => [n.name, n]));
  const forward = edges.filter((e) => byName.has(e.from) && byName.has(e.to));
  const state_ = new Map();
  const back = new Set();
  const visit = (n) => {
    state_.set(n.name, 1);
    for (const e of forward.filter((x) => x.from === n.name)) {
      const s = state_.get(e.to);
      if (s === 1) back.add(e);
      else if (!s) visit(byName.get(e.to));
    }
    state_.set(n.name, 2);
  };
  const roots = nodes.filter((n) => !forward.some((e) => e.to === n.name));
  for (const r of roots.length ? roots : nodes.slice(0, 1)) if (!state_.get(r.name)) visit(r);
  for (const n of nodes) if (!state_.get(n.name)) visit(n);
  const dag = forward.filter((e) => !back.has(e));

  for (const n of nodes) n.layer = 0;
  for (let changed = true, guard = 0; changed && guard < nodes.length + 1; guard++) {
    changed = false;
    for (const e of dag) {
      const a = byName.get(e.from), b = byName.get(e.to);
      if (b.layer < a.layer + 1) { b.layer = a.layer + 1; changed = true; }
    }
  }
  const layers = [];
  for (const n of nodes) (layers[n.layer] ||= []).push(n);

  // Order within a layer by the position of the callers, heaviest first at the start.
  for (const n of nodes) {
    n.w = Math.min(260, Math.max(120, 7.2 * Math.max(shortName(n.name).length, 16) + 20));
  }
  let pos = new Map();
  layers.forEach((layer, i) => {
    if (i === 0) layer.sort((a, b) => b.wall_ns - a.wall_ns);
    else {
      const bary = (n) => {
        let sum = 0, weight = 0;
        for (const e of dag) if (e.to === n.name && pos.has(e.from)) { sum += pos.get(e.from) * e.wall_ns; weight += e.wall_ns; }
        return weight ? sum / weight : Infinity;
      };
      layer.forEach((n) => { n.bary = bary(n); });
      layer.sort((a, b) => a.bary - b.bary || b.wall_ns - a.wall_ns);
    }
    // Each box wants to sit under its callers; boxes then push each other apart.
    let x = 0;
    for (const n of layer) {
      const want = Number.isFinite(n.bary) && i > 0 ? n.bary - n.w / 2 : x;
      n.x = Math.max(x, want);
      x = n.x + n.w + NODE_GAP;
      n.y = i * (NODE_H + LAYER_GAP);
    }
    for (const n of layer) pos.set(n.name, n.x + n.w / 2);
  });
  return { layers, back };
}

// The call tree with memory allocated in place of time, for the call graph in memory mode.
function memoryTree(node) {
  return { ...node, wall_ns: node.mem_bytes || 0, self_ns: node.self_mem_bytes || 0, children: (node.children || []).map(memoryTree) };
}

function drawGraph() {
  const svg = $('#graph');
  const tree = state.profile && state.profile.tree;
  const root = tree && state.metric === 'memory' ? memoryTree(tree) : tree;
  const fmtSize = state.metric === 'memory' ? fmtBytes : fmtNs;
  if (!root || !root.wall_ns) { svg.replaceChildren(); return; }
  const total = root.wall_ns;
  const threshold = Number($('#graph-threshold').value) * total;
  const { nodes: all, edges: allEdges } = buildGraph(root);
  const nodes = [...all.values()].filter((n) => n.wall_ns >= threshold);
  const kept = new Set(nodes.map((n) => n.name));
  const edges = allEdges.filter((e) => kept.has(e.from) && kept.has(e.to) && e.wall_ns >= threshold);
  const hot = hotPath(root);
  const hotNodes = new Set(hot);
  const hotEdges = new Set(hot.slice(1).map((name, i) => hot[i] + '\u0000' + name));
  const { back } = layoutGraph(nodes, edges);
  for (const n of nodes) n.hot = hotNodes.has(n.name);
  graph.nodes = nodes;

  const NS = 'http://www.w3.org/2000/svg';
  const svgEl = (tag, attrs = {}, ...children) => {
    const n = document.createElementNS(NS, tag);
    for (const [k, v] of Object.entries(attrs)) n.setAttribute(k, v);
    for (const c of children) n.append(c instanceof Node ? c : document.createTextNode(String(c)));
    return n;
  };
  const byName = new Map(nodes.map((n) => [n.name, n]));
  const view = svgEl('g', { id: 'graph-view' });
  const defs = svgEl('defs', {},
    svgEl('marker', { id: 'arrow', viewBox: '0 0 10 10', refX: 9, refY: 5, markerWidth: 8, markerHeight: 8, markerUnits: 'userSpaceOnUse', orient: 'auto-start-reverse' },
      svgEl('path', { d: 'M0,0 L10,5 L0,10 z', fill: '#5b6576' })),
    svgEl('marker', { id: 'arrow-hot', viewBox: '0 0 10 10', refX: 9, refY: 5, markerWidth: 11, markerHeight: 11, markerUnits: 'userSpaceOnUse', orient: 'auto-start-reverse' },
      svgEl('path', { d: 'M0,0 L10,5 L0,10 z', fill: 'var(--accent)' })));

  const edgeLayer = svgEl('g', { class: 'edges' });
  for (const e of edges) {
    const a = byName.get(e.from), b = byName.get(e.to);
    const isHot = hotEdges.has(e.from + '\u0000' + e.to);
    const width = Math.max(1, Math.min(6, 6 * e.wall_ns / total));
    let d;
    const x1 = a.x + a.w / 2, y1 = a.y + NODE_H, x2 = b.x + b.w / 2, y2 = b.y;
    if (back.has(e) || y2 <= y1) {
      // A recursive call back up the graph goes round the side.
      const side = Math.max(a.x + a.w, b.x + b.w) + 40;
      d = `M${a.x + a.w},${a.y + NODE_H / 2} C${side},${a.y + NODE_H / 2} ${side},${b.y + NODE_H / 2} ${b.x + b.w},${b.y + NODE_H / 2}`;
    } else {
      const my = (y1 + y2) / 2;
      d = `M${x1},${y1} C${x1},${my} ${x2},${my} ${x2},${y2 - 2}`;
    }
    const path = svgEl('path', {
      d, class: 'edge' + (isHot ? ' hot' : ''), 'stroke-width': isHot ? Math.max(width, 2.5) : width,
      'marker-end': isHot ? 'url(#arrow-hot)' : 'url(#arrow)', 'data-from': e.from, 'data-to': e.to,
    }, svgEl('title', {}, `${e.from} → ${e.to}\n${fmtSize(e.wall_ns)} (${fmtPct(e.wall_ns, total)})`));
    edgeLayer.append(path);
  }

  const nodeLayer = svgEl('g', { class: 'nodes' });
  const libraries = new Set();
  for (const n of nodes) {
    const lib = libraryOf(n.name);
    libraries.add(lib);
    const color = libraryColor(lib, n.name);
    const label = shortName(n.name);
    const maxChars = Math.floor((n.w - 18) / 7.2);
    const g = svgEl('g', { class: 'node' + (hotNodes.has(n.name) ? ' hot' : ''), transform: `translate(${n.x},${n.y})`, 'data-name': n.name },
      svgEl('rect', { width: n.w, height: NODE_H, rx: 5, class: 'box' }),
      svgEl('rect', { width: 5, height: NODE_H, rx: 2, fill: color }),
      svgEl('rect', { x: 5, y: NODE_H - 3, width: Math.max(1, (n.w - 5) * n.self_ns / Math.max(n.wall_ns, 1)), height: 3, class: 'self' }),
      svgEl('text', { x: 12, y: 15, class: 'label' }, label.length > maxChars ? label.slice(0, maxChars - 1) + '…' : label),
      svgEl('text', { x: 12, y: 30, class: 'figures' }, `${fmtPct(n.wall_ns, total)} · ${fmtSize(n.wall_ns)}` + (n.self_ns >= total * 0.01 ? ` · self ${fmtPct(n.self_ns, total)}` : '')));
    g.addEventListener('mousemove', (ev) => showTooltip(ev, n));
    g.addEventListener('mouseleave', () => { $('#tooltip').hidden = true; });
    g.addEventListener('click', (ev) => { ev.stopPropagation(); selectGraphNode(graph.selected === n.name ? null : n.name); });
    nodeLayer.append(g);
  }
  view.append(edgeLayer, nodeLayer);
  svg.replaceChildren(defs, view);
  renderLegend(libraries, '#graph-legend', [legendItem(el('i', { class: 'hot-swatch' }), 'Hot path')],
    [legendItem(el('i', { class: 'self-swatch' }), 'Self time: the bar under a box')]);

  graph.width = Math.max(...nodes.map((n) => n.x + n.w), 0) + 60;
  graph.height = Math.max(...nodes.map((n) => n.y + NODE_H), 0);
  if (!graph.placed) fitGraph();
  else applyGraphTransform();
  if (graph.selected && !byName.has(graph.selected)) graph.selected = null;
  selectGraphNode(graph.selected);
}

// Following one function: its callers and callees stay lit, the rest fades.
function selectGraphNode(name) {
  graph.selected = name;
  const svg = $('#graph');
  const near = new Set(name ? [name] : []);
  for (const p of svg.querySelectorAll('.edge')) {
    const on = !name || p.dataset.from === name || p.dataset.to === name;
    if (on && name) { near.add(p.dataset.from); near.add(p.dataset.to); }
    p.classList.toggle('dim', !on);
  }
  for (const g of svg.querySelectorAll('.node')) {
    g.classList.toggle('dim', !!name && !near.has(g.dataset.name));
    g.classList.toggle('selected', g.dataset.name === name);
  }
}

function applyGraphTransform() {
  const view = $('#graph-view');
  if (view) view.setAttribute('transform', `translate(${graph.x},${graph.y}) scale(${graph.k})`);
}

// Readable first: a graph too wide for the window keeps a legible size and opens on the start of the hot path;
// the Fit button then shows it whole.
function fitGraph(whole = false) {
  const box = $('#graph').getBoundingClientRect();
  if (!box.width || !graph.width) return;
  const fit = Math.min((box.width - 20) / graph.width, (box.height - 20) / graph.height);
  graph.k = whole ? Math.min(1, fit) : Math.min(1, Math.max(0.8, fit));
  graph.y = 10;
  if (graph.width * graph.k <= box.width) graph.x = (box.width - graph.width * graph.k) / 2;
  else {
    const start = graph.nodes.find((n) => n.hot) || graph.nodes[0];
    graph.x = whole ? 10 : Math.min(10, box.width * 0.3 - (start.x + start.w / 2) * graph.k);
  }
  graph.placed = true;
  applyGraphTransform();
}

function bindGraph() {
  const svg = $('#graph');
  let drag = null;
  svg.addEventListener('mousedown', (ev) => { drag = { x: ev.clientX - graph.x, y: ev.clientY - graph.y, moved: false }; });
  window.addEventListener('mousemove', (ev) => {
    if (!drag) return;
    graph.x = ev.clientX - drag.x;
    graph.y = ev.clientY - drag.y;
    drag.moved = true;
    applyGraphTransform();
  });
  window.addEventListener('mouseup', () => { drag = null; });
  svg.addEventListener('click', () => selectGraphNode(null));
  svg.addEventListener('wheel', (ev) => {
    ev.preventDefault();
    const box = svg.getBoundingClientRect();
    const px = ev.clientX - box.left, py = ev.clientY - box.top;
    const k = Math.min(3, Math.max(0.1, graph.k * (ev.deltaY < 0 ? 1.15 : 1 / 1.15)));
    graph.x = px - (px - graph.x) * k / graph.k;
    graph.y = py - (py - graph.y) * k / graph.k;
    graph.k = k;
    applyGraphTransform();
  }, { passive: false });
  $('#graph-fit').addEventListener('click', () => fitGraph(true));
  $('#graph-threshold').addEventListener('change', () => { graph.placed = false; drawGraph(); });
}

// ── I/O: queries, HTTP calls, files ─────────────────────────────────────

const KIND_LABELS = { sql: 'SQL', http: 'HTTP', file: 'File', cache: 'Cache', queue: 'Queue', exec: 'Command', sleep: 'Sleep' };
const KIND_UNITS = { sql: 'queries', http: 'calls', file: 'accesses', cache: 'calls', queue: 'messages', exec: 'commands', sleep: 'sleeps' };
let lastIO = null;
let ioFocus = '';  // fingerprint whose runs the timeline highlights

function renderIO(report) {
  lastIO = report;
  const term = $('#io-search').value.trim().toLowerCase();
  const kind = $('#io-kind').value;
  const keep = (e) => (!kind || e.kind === kind) &&
    (!term || e.fingerprint.toLowerCase().includes(term) || (e.label || e.example || '').toLowerCase().includes(term));

  $('#io-totals').replaceChildren(
    ...['sql', 'http', 'file', 'cache', 'queue', 'exec', 'sleep']
      .filter((k) => ['sql', 'http', 'file'].includes(k) || report.totals.some((x) => x.kind === k)).map((k) => {
      const t = report.totals.find((x) => x.kind === k) || { count: 0, total_ns: 0 };
      const loops = report.groups.filter((g) => g.kind === k && g.repeated).length;
      return el('div', { class: 'io-total' + (t.count ? '' : ' none') },
        el('span', { class: 'io-kind ' + k }, KIND_LABELS[k]),
        el('strong', {}, t.count.toLocaleString()), ` ${KIND_UNITS[k]} · ${fmtNs(t.total_ns)}`,
        loops ? el('span', { class: 'loop' }, `${loops} loop${loops > 1 ? 's' : ''}`) : null);
    }),
    ...(report.dropped ? [el('div', { class: 'io-total warn' }, `${report.dropped.toLocaleString()} more not recorded (limit per request)`)] : []),
  );

  const groups = sortRows('io-table', report.groups.filter(keep), 'total_ns');
  $('#io-table tbody').replaceChildren(...groups.map((g) => el('tr', {
    class: (g.fingerprint === ioFocus ? 'focused' : ''),
    onclick: () => { ioFocus = ioFocus === g.fingerprint ? '' : g.fingerprint; renderIO(lastIO); },
  },
    el('td', {}, el('span', { class: 'io-kind ' + g.kind }, KIND_LABELS[g.kind])),
    el('td', { class: 'statement', title: g.example },
      g.repeated ? el('span', { class: 'loop', title: `Run up to ${g.max_per_request} times in one request from the same place` }, 'loop') : null,
      g.failed ? el('span', { class: 'badge err' }, `${g.failed} failed`) : null, ' ', g.fingerprint),
    el('td', { class: 'num' }, g.count.toLocaleString()),
    el('td', { class: 'num' + (g.repeated ? ' hot' : '') }, g.max_per_request.toLocaleString()),
    el('td', { class: 'num' }, fmtNs(g.total_ns)),
    el('td', { class: 'num' }, fmtNs(g.max_ns)),
    el('td', { class: 'name', title: g.origin }, shortName(g.origin)),
  )));

  const single = state.scope.kind === 'request';
  $('#io-timeline-hint').hidden = single;
  $('#io-events').hidden = !single;
  if (!single) return;
  const r = state.requests.find((x) => x.id === state.scope.id);
  const events = report.events.filter(keep);
  const span = Math.max(r && r.wall_ns ? r.wall_ns : 0, ...report.events.map((e) => e.offset_ns + e.duration_ns), 1);
  $('#io-timeline-title').textContent = `Timeline · ${events.length.toLocaleString()} of ${report.events.length.toLocaleString()}`;
  const rows = [];
  for (const e of events.slice(0, 3000)) {
    const bar = el('div', { class: 'bar ' + e.kind, style: `left:${(100 * e.offset_ns / span).toFixed(2)}%;width:max(2px, ${(100 * e.duration_ns / span).toFixed(2)}%)` });
    const stack = el('tr', { class: 'stack', hidden: '' }, el('td', {}), el('td', { colspan: 5 },
      el('ol', {}, ...e.stack.map((f) => el('li', { style: `border-left-color:${libraryColor(libraryOf(f), f)}` }, f)))));
    const failed = e.status === 1 || e.status >= 400;
    rows.push(el('tr', {
      class: 'event' + (ioFocus && e.fingerprint === ioFocus ? ' focused' : '') + (ioFocus && e.fingerprint !== ioFocus ? ' dim' : ''),
      onclick: () => { stack.hidden = !stack.hidden; },
      title: 'Click for the call stack',
    },
      el('td', { class: 'num' }, fmtNs(e.offset_ns)),
      el('td', { class: 'waterfall' }, el('div', { class: 'track' }, bar), el('span', {}, fmtNs(e.duration_ns))),
      el('td', {}, el('span', { class: 'io-kind ' + e.kind }, KIND_LABELS[e.kind])),
      el('td', { class: 'statement', title: e.label }, e.label || '(no text)'),
      el('td', { class: 'num' }, failed ? el('span', { class: 'badge err' }, e.status === 1 ? 'failed' : e.status) : (e.status || '')),
      el('td', { class: 'name', title: e.origin }, shortName(e.origin)),
    ), stack);
  }
  $('#io-events tbody').replaceChildren(...rows);
}

function showError(err) {
  $('#status').replaceChildren(el('span', { class: 'warn' }, 'agent unreachable: ' + err.message));
}

function init() {
  for (const tab of document.querySelectorAll('nav button')) tab.addEventListener('click', () => showView(tab.dataset.view));
  $('#refresh').addEventListener('click', () => { state.signature = ''; state.listSignature = ''; refreshList().catch(showError); });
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

  $('#share').addEventListener('click', async () => {
    writeHash();
    const button = $('#share');
    try {
      await navigator.clipboard.writeText(location.href);
      button.textContent = 'Copied';
    } catch {
      prompt('Link to this view:', location.href);
    }
    setTimeout(() => { button.textContent = 'Copy link'; }, 1500);
  });
  $('#tree-search').addEventListener('input', renderTree);
  $('#tree-expand').addEventListener('click', expandHotPath);
  $('#fn-search').addEventListener('input', () => renderFunctions(lastFunctions));
  bindGraph();
  bindTimeline();
  bindBookmarklet();
  for (const select of document.querySelectorAll('select.metric')) {
    select.addEventListener('change', () => {
      state.metric = select.value;
      for (const other of document.querySelectorAll('select.metric')) other.value = state.metric;
      state.zoom = null;
      graph.placed = false;
      if (state.view === 'graph') drawGraph(); else drawFlame();
    });
  }
  $('#io-search').addEventListener('input', () => lastIO && renderIO(lastIO));
  $('#io-kind').addEventListener('change', () => lastIO && renderIO(lastIO));
  bindSort('io-table', () => lastIO && renderIO(lastIO));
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
