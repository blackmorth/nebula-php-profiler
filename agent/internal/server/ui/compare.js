// Comparing a request with a baseline.

import { $, api, el, fmtNs, scopeQuery, scopeRequestCount, state } from './core.js';
import { sortRows } from './tables.js';

let lastCompare = [];

export async function renderCompare() {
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
