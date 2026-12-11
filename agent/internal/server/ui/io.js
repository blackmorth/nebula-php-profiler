// I/O: queries, HTTP calls and files, grouped, and the events of one request in order.

import { $, el, fmtNs, state } from './core.js';
import { libraryColor, libraryOf, shortName } from './names.js';
import { sortRows } from './tables.js';
import { selectScope, subRequests } from './requests.js';

// statementText shows a file path by its end, which names the file: the start is the same directory on every row.
function statementText(kind, text) {
  if (kind !== 'file' || !text) return text;
  return el('span', { class: 'path-tail' }, el('bdi', {}, text));
}

export const KIND_LABELS = { sql: 'SQL', http: 'HTTP', file: 'File', cache: 'Cache', queue: 'Queue', exec: 'Command', sleep: 'Sleep' };

const KIND_UNITS = { sql: 'queries', http: 'calls', file: 'accesses', cache: 'calls', queue: 'messages', exec: 'commands', sleep: 'sleeps' };

export let lastIO = null;

let ioFocus = '';  // fingerprint whose runs the timeline highlights

// The profiled request an HTTP call reached: called by this request, to the same path, started during the call.
function calledRequest(parent, event, calls) {
  let path;
  try { path = new URL(event.label).pathname; } catch { return null; }
  const from = Date.parse(parent.start) + event.offset_ns / 1e6;
  const to = from + event.duration_ns / 1e6;
  // A little slack: the two clocks are the same machine's, or synchronised ones.
  return calls.find((c) => {
    const at = Date.parse(c.start);
    return at >= from - 50 && at <= to + 50 && new URL(c.uri, 'http://x').pathname === path;
  }) || null;
}

export function renderIO(report) {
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
      g.failed ? el('span', { class: 'badge err' }, `${g.failed} failed`) : null, ' ', statementText(g.kind, g.fingerprint)),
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
  const calls = subRequests(state.scope.id);
  const rows = [];
  for (const e of events.slice(0, 3000)) {
    const child = e.kind === 'http' && r ? calledRequest(r, e, calls) : null;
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
      el('td', { class: 'statement', title: e.label },
        child ? el('a', { class: 'request-link sub', title: 'Open the profile of the called request',
          onclick: (ev) => { ev.stopPropagation(); selectScope({ kind: 'request', id: child.id }); } }, 'profiled') : null,
        child ? ' ' : null, statementText(e.kind, e.label) || '(no text)'),
      el('td', { class: 'num' }, failed ? el('span', { class: 'badge err' }, e.status === 1 ? 'failed' : e.status) : (e.status || '')),
      el('td', { class: 'name', title: e.origin }, shortName(e.origin)),
    ), stack);
  }
  $('#io-events tbody').replaceChildren(...rows);
}
