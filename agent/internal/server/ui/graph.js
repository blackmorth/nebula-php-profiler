// The call graph. One box per function, whatever the paths that reach it, and one arrow per caller → callee:
// where the call tree repeats a function under every caller, the graph shows how the time converges on it.

import { $, el, fmtBytes, fmtNs, fmtPct, state, svgEl } from './core.js';
import { libraryColor, libraryOf, shortName } from './names.js';
import { legendItem, renderLegend, showTooltip } from './flame.js';

export const graph = { x: 0, y: 0, k: 1, nodes: [], selected: null, width: 0, height: 0 };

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

// elidedEdges links each shown function that no shown edge reaches to its nearest shown callers, through the
// calls under the threshold: a function called from many small places is above the threshold while each of its
// edges is under it, and would float unconnected at the top.
function elidedEdges(root, kept, edges) {
  const reached = new Set(edges.map((e) => e.to));
  const orphans = new Set([...kept].filter((name) => !reached.has(name)));
  for (const c of root.children || []) orphans.delete(c.name); // the roots of the stacks
  const elided = new Map();
  if (orphans.size === 0) return [];
  const onPath = new Map();
  const walk = (t, ancestor) => {
    if (orphans.has(t.name) && ancestor && ancestor !== t.name && !onPath.get(t.name)) {
      const key = ancestor + '\u0000' + t.name;
      const e = elided.get(key) || { from: ancestor, to: t.name, wall_ns: 0, elided: true };
      e.wall_ns += t.wall_ns;
      elided.set(key, e);
    }
    const below = kept.has(t.name) ? t.name : ancestor;
    onPath.set(t.name, (onPath.get(t.name) || 0) + 1);
    for (const c of t.children || []) walk(c, below);
    onPath.set(t.name, onPath.get(t.name) - 1);
  };
  for (const c of root.children || []) walk(c, null);
  return [...elided.values()];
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

export function drawGraph() {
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
  const shown = allEdges.filter((e) => kept.has(e.from) && kept.has(e.to) && e.wall_ns >= threshold);
  const edges = shown.concat(elidedEdges(root, kept, shown));
  const hot = hotPath(root);
  const hotNodes = new Set(hot);
  const hotEdges = new Set(hot.slice(1).map((name, i) => hot[i] + '\u0000' + name));
  const { back } = layoutGraph(nodes, edges);
  for (const n of nodes) n.hot = hotNodes.has(n.name);
  graph.nodes = nodes;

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
      d, class: 'edge' + (isHot ? ' hot' : '') + (e.elided ? ' elided' : ''), 'stroke-width': isHot ? Math.max(width, 2.5) : width,
      'marker-end': isHot ? 'url(#arrow-hot)' : 'url(#arrow)', 'data-from': e.from, 'data-to': e.to,
    }, svgEl('title', {}, `${e.from} → ${e.elided ? '… → ' : ''}${e.to}\n${fmtSize(e.wall_ns)} (${fmtPct(e.wall_ns, total)})` +
      (e.elided ? '\nthrough calls under the threshold' : '')));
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

export function bindGraph() {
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
