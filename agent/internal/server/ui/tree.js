// The call tree.

import { $, el, fmtBytes, fmtNs, fmtPct, state } from './core.js';
import { libraryColor, libraryOf, shortName } from './names.js';

export function expandHotPath() {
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

export function renderTree() {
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
