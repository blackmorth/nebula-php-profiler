// Comparing a request with a baseline: a differential flame graph, then the table per function.

import { $, api, el, fmtNs, scopeQuery, state } from './core.js';
import { ROW } from './flame.js';
import { shortName } from './names.js';
import { sortRows } from './tables.js';

let lastCompare = [];
// The differential flame graph: the current tree per request, and the baseline's time per path.
let diff = null;
let diffBoxes = [];

// The baseline the user picked; until then, one chosen for the selection, which follows it.
let pickedBaseline = '';

export function pickBaseline(id) { pickedBaseline = id; }

// defaultBaseline: the oldest other request of the endpoint looked at, so that like is compared with like; another
// endpoint's only when it has no other request.
function defaultBaseline(done) {
  const selected = state.scope.kind === 'request' ? done.find((r) => r.id === state.scope.id) : null;
  const endpoint = selected ? selected.endpoint : state.endpoint;
  const others = done.filter((r) => r !== selected);
  const site = selected ? selected.site : state.site;
  const same = endpoint ? others.filter((r) => r.endpoint === endpoint && (!site || r.site === site)) : [];
  const pool = same.length ? same : others;
  return pool.length ? pool[pool.length - 1].id : '';
}

export async function renderCompare() {
  const select = $('#baseline');
  const done = state.requests.filter((r) => r.done);
  select.replaceChildren(...done.map((r) => el('option', { value: r.id }, `${new Date(r.start).toLocaleTimeString()} ${r.method} ${r.uri} (${fmtNs(r.wall_ns)})`)));
  select.value = done.some((r) => r.id === pickedBaseline) ? pickedBaseline : defaultBaseline(done);
  if (!select.value) {
    $('#cmp-table tbody').replaceChildren(el('tr', {}, el('td', { colspan: 7, class: 'empty' }, 'Profile at least two requests to compare them.')));
    diff = null;
    drawDiffFlame();
    return;
  }
  const q = scopeQuery();
  const group = state.group ? 'group=1' : '';
  const [base, cur, baseProfile, curProfile] = await Promise.all([
    api('api/functions?requests=' + encodeURIComponent(select.value)),
    api('api/functions' + (q ? '?' + q : '')),
    api('api/profile?' + ['requests=' + encodeURIComponent(select.value), group].filter(Boolean).join('&')),
    api('api/profile?' + [q, group].filter(Boolean).join('&')),
  ]);
  // The requests the agent merged: the list in the sidebar holds at most the latest 500 of them.
  const n = Math.max(curProfile.requests, 1);
  diff = { tree: curProfile.tree, perRequest: n, baseline: pathTimes(baseProfile.tree) };
  drawDiffFlame();
  const rows = new Map();
  const row = (name) => rows.get(name) || rows.set(name, { name, base_self: 0, cur_self: 0, base_incl: 0, cur_incl: 0 }).get(name);
  for (const f of base) { const r = row(f.name); r.base_self = f.self_ns; r.base_incl = f.inclusive_ns; }
  for (const f of cur) { const r = row(f.name); r.cur_self = f.self_ns / n; r.cur_incl = f.inclusive_ns / n; }
  lastCompare = [...rows.values()].map((r) => ({ ...r, delta_self: r.cur_self - r.base_self, delta_incl: r.cur_incl - r.base_incl }));
  drawCompare();
}

export function drawCompare() {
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

// pathTimes maps each call path of a tree (its names from the root) to its inclusive time: the same function
// called from two places is two paths, compared separately.
function pathTimes(root) {
  const times = new Map();
  const walk = (node, path) => {
    times.set(path, (times.get(path) || 0) + node.wall_ns);
    for (const c of node.children || []) walk(c, path + '\n' + c.name);
  };
  if (root) walk(root, '');
  return times;
}

// diffColor: red when the path got slower than in the baseline, blue when faster, grey when unchanged; the
// stronger, the larger the change relative to the path's time. A path the baseline did not have is full red.
function diffColor(base, cur) {
  const change = (cur - base) / Math.max(base, cur, 1);
  const strength = Math.min(Math.abs(change), 1);
  if (strength < 0.05) return '#5b6270';
  const light = Math.round(72 - strength * 30);
  return change > 0 ? `hsl(4 75% ${light}%)` : `hsl(212 70% ${light}%)`;
}

export function drawDiffFlame() {
  const canvas = $('#diff-flame');
  const ctx = canvas.getContext('2d');
  const dpr = window.devicePixelRatio || 1;
  const width = canvas.parentElement.clientWidth - 32;
  diffBoxes = [];
  const root = diff && diff.tree;
  if (!root || !root.wall_ns) {
    canvas.width = width * dpr; canvas.height = 0;
    canvas.style.height = '0px';
    return;
  }
  let depth = 0;
  const measure = (node, d) => { depth = Math.max(depth, d); for (const c of node.children || []) measure(c, d + 1); };
  measure(root, 1);
  const height = depth * ROW + 4;
  canvas.width = width * dpr;
  canvas.height = height * dpr;
  canvas.style.height = height + 'px';
  ctx.scale(dpr, dpr);
  ctx.font = '12px ' + getComputedStyle(document.body).getPropertyValue('--mono');
  ctx.textBaseline = 'middle';
  const scale = width / root.wall_ns;
  const walk = (node, path, x, d) => {
    const w = node.wall_ns * scale;
    if (w < 0.3) return;
    const cur = node.wall_ns / diff.perRequest;
    const base = diff.baseline.get(path) || 0;
    const y = d * ROW;
    ctx.fillStyle = diffColor(base, cur);
    ctx.fillRect(x, y, Math.max(w - 1, 0.5), ROW - 1);
    if (w > 40) {
      ctx.save();
      ctx.beginPath();
      ctx.rect(x, y, w - 4, ROW);
      ctx.clip();
      ctx.fillStyle = '#111';
      ctx.fillText(node.name.endsWith(' …') ? node.name : shortName(node.name), x + 4, y + ROW / 2);
      ctx.restore();
    }
    diffBoxes.push({ x, y, w, name: node.name, base, cur });
    let cx = x;
    for (const c of node.children || []) {
      walk(c, path + '\n' + c.name, cx, d + 1);
      cx += c.wall_ns * scale;
    }
  };
  walk(root, '', 0, 0);
}

export function showDiffTooltip(ev) {
  const tt = $('#tooltip');
  const rect = $('#diff-flame').getBoundingClientRect();
  const x = ev.clientX - rect.left;
  const y = ev.clientY - rect.top;
  const b = diffBoxes.findLast((b) => x >= b.x && x <= b.x + b.w && y >= b.y && y < b.y + ROW);
  if (!b) { tt.hidden = true; return; }
  const change = b.cur - b.base;
  tt.replaceChildren(el('div', { class: 'fn' }, b.name), el('dl', {},
    el('dt', {}, 'Baseline'), el('dd', {}, fmtNs(b.base)),
    el('dt', {}, 'Current'), el('dd', {}, fmtNs(b.cur)),
    el('dt', {}, 'Change'), el('dd', { class: change > 0 ? 'delta-up' : change < 0 ? 'delta-down' : '' },
      (change > 0 ? '+' : change < 0 ? '−' : '') + fmtNs(Math.abs(change)) + (b.base ? '' : ' (new)')),
  ));
  tt.hidden = false;
  tt.style.left = Math.min(ev.clientX + 14, window.innerWidth - tt.offsetWidth - 8) + 'px';
  tt.style.top = Math.min(ev.clientY + 14, window.innerHeight - tt.offsetHeight - 8) + 'px';
}
