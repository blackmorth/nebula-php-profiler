// The flame graph, its legend and the tooltip of a frame.

import { $, el, fmtBytes, fmtNs, fmtPct, showError, state } from './core.js';
import { frameColor, isAppLibrary, libraryColor, libraryOf, shortName, TEMPLATES } from './names.js';
import { loadView } from './navigation.js';

export const ROW = 18;

let flameBoxes = [];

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

export function drawFlame() {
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

export function legendItem(swatch, label) {
  return el('span', { class: 'legend-item' }, typeof swatch === 'string' ? el('i', { style: `background:${swatch}` }) : swatch, label);
}

export function renderLegend(libraries, target = '#flame-legend', before = [], after = []) {
  const rank = (l) => (isAppLibrary(l) ? 2 : l === TEMPLATES ? 1 : 0);
  const libs = [...libraries].filter((l) => l !== '').sort((a, b) => rank(b) - rank(a) || a.localeCompare(b));
  $(target).replaceChildren(
    ...before,
    ...libs.map((l) => legendItem(libraryColor(l, l), isAppLibrary(l) ? `${l} (your code)` : l === TEMPLATES ? 'Twig templates' : l)),
    legendItem(libraryColor('', 'x'), 'PHP functions'),
    ...after,
  );
}

export function setGroup(on) {
  state.group = on;
  localStorage.setItem('nebula.group', on ? '1' : '0');
  for (const box of document.querySelectorAll('.group-libraries')) box.checked = on;
  state.zoom = null;
  state.expanded.clear();
  loadView().catch(showError);
}

export function flameHit(ev) {
  const rect = $('#flame').getBoundingClientRect();
  const x = ev.clientX - rect.left;
  const y = ev.clientY - rect.top;
  for (let i = flameBoxes.length - 1; i >= 0; i--) {
    const b = flameBoxes[i];
    if (x >= b.x && x <= b.x + b.w && y >= b.y && y < b.y + ROW) return b.node;
  }
  return null;
}

export function showTooltip(ev, node) {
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
