// Sortable tables: functions and endpoints.

import { $, el, fmtBytes, fmtNs, siteTag, state, svgEl } from './core.js';
import { selectScope } from './requests.js';
import { showView } from './navigation.js';

export function sortRows(tableId, rows, defaultKey) {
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

export function bindSort(tableId, rerender) {
  for (const th of document.querySelectorAll(`#${tableId} th`)) {
    th.addEventListener('click', () => {
      const s = state.sorts[tableId];
      state.sorts[tableId] = { key: th.dataset.key, asc: s && s.key === th.dataset.key ? !s.asc : th.dataset.key === 'name' || th.dataset.key === 'endpoint' };
      rerender();
    });
  }
}

export let lastFunctions = [];

export function renderFunctions(rows) {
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

export let lastEndpoints = [];

export function renderEndpoints(rows) {
  lastEndpoints = rows;
  const data = rows.map((e) => ({ ...e, total_ns: e.avg_wall_ns * e.requests }));
  $('#ep-table tbody').replaceChildren(...sortRows('ep-table', data, 'total_ns').map((e) => el('tr', {
    class: 'clickable', title: 'Show the requests of this endpoint',
    onclick: () => { state.endpoint = e.endpoint; state.site = e.site || state.site; $('#endpoint-filter').value = e.endpoint; selectScope({ kind: 'all' }); showView('flame'); },
  },
    el('td', { class: 'name' }, e.endpoint, ' ', siteTag(e.site)),
    el('td', { class: 'num' }, e.requests),
    el('td', { class: 'num' }, fmtNs(e.total_ns)),
    el('td', { class: 'num' }, fmtNs(e.avg_wall_ns)),
    el('td', { class: 'num' }, fmtNs(e.p95_wall_ns)),
    el('td', { class: 'num' }, fmtNs(e.max_wall_ns)),
    el('td', { class: 'num' }, fmtNs(e.avg_cpu_ns)),
    el('td', { class: 'num' }, fmtBytes(e.peak_memory)),
    el('td', { class: 'trend' }, sparkline(e.trend || [])),
    el('td', { class: 'num ' + (e.change_pct >= 20 ? 'delta-up' : e.change_pct <= -20 ? 'delta-down' : '') },
      e.change_pct ? (e.change_pct > 0 ? '+' : '−') + Math.abs(e.change_pct) + '%' : ''),
  )));
}

// sparkline draws the wall time of an endpoint's latest requests, oldest on the left, on a scale from 0.
function sparkline(walls) {
  const width = 120, height = 22;
  if (walls.length < 2) return '';
  const top = Math.max(...walls);
  const points = walls.map((w, i) => `${(i * width / (walls.length - 1)).toFixed(1)},${(height - 1 - w / top * (height - 2)).toFixed(1)}`);
  return svgEl('svg', { width, height, viewBox: `0 0 ${width} ${height}`, class: 'sparkline', role: 'img',
    'aria-label': `${walls.length} latest requests, slowest ${fmtNs(top)}` },
  svgEl('title', {}, `${walls.length} latest requests, oldest first; slowest ${fmtNs(top)}`),
  svgEl('polyline', { points: points.join(' ') }));
}
