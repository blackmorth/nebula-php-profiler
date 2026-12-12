// Errors: the PHP warnings, notices, deprecations, fatal errors and exceptions, one row per place they come from.

import { $, el } from './core.js';
import { libraryColor, libraryOf, shortName } from './names.js';
import { sortRows } from './tables.js';

const LEVEL_LABELS = { fatal: 'Fatal', warning: 'Warning', exception: 'Exception', notice: 'Notice', deprecated: 'Deprecated' };
const LEVEL_ORDER = Object.keys(LEVEL_LABELS);

export let lastErrors = null;

const openStacks = new Set(); // rows whose call stack is shown, by place

// The end of a path is what tells files apart: /app/src/Cart/Total.php reads Cart/Total.php.
function shortPath(file) {
  return file.split('/').slice(-2).join('/');
}

// The first line of the message; an exception's starts with its class, already in the type column.
function headline(g) {
  const message = g.kind === 'exception' && g.message.startsWith(g.type + ': ') ? g.message.slice(g.type.length + 2) : g.message;
  return message.split('\n')[0];
}

export function renderErrors(report) {
  lastErrors = report;
  const term = $('#err-search').value.trim().toLowerCase();
  const level = $('#err-level').value;
  const keep = (g) => (!level || g.level === level) &&
    (!term || g.message.toLowerCase().includes(term) || g.file.toLowerCase().includes(term) || g.type.toLowerCase().includes(term));

  $('#err-totals').replaceChildren(
    ...LEVEL_ORDER.map((l) => {
      const count = report.totals.find((t) => t.level === l)?.count || 0;
      return el('div', { class: 'io-total' + (count ? '' : ' none') },
        el('span', { class: 'level ' + l }, LEVEL_LABELS[l]), el('strong', {}, count.toLocaleString()));
    }),
    ...(report.left_out ? [el('div', { class: 'io-total warn' }, `${report.left_out.toLocaleString()} more from places past the limit per request`)] : []),
  );

  // Sorted by seriousness first, not by the name of the level; the server's order breaks ties.
  const ranked = report.groups.filter(keep).map((g) => ({ ...g, seriousness: LEVEL_ORDER.length - LEVEL_ORDER.indexOf(g.level) }));
  const groups = sortRows('err-table', ranked, 'seriousness');
  $('#err-empty').hidden = report.groups.length > 0;
  const rows = [];
  for (const g of groups) {
    const place = `${g.kind} ${g.type} ${g.file}:${g.line}`;
    const stack = el('tr', { class: 'stack', hidden: openStacks.has(place) ? null : '' }, el('td', {}), el('td', { colspan: 6 },
      el('div', { class: 'err-message' }, g.message),
      g.stack.length
        ? el('ol', {}, ...g.stack.map((f) => el('li', { style: `border-left-color:${libraryColor(libraryOf(f), f)}` }, f)))
        : el('p', { class: 'empty' }, 'Raised outside any PHP function.')));
    rows.push(el('tr', {
      class: 'error-row',
      title: 'Click for the message and the call stack',
      onclick: () => { stack.hidden = !stack.hidden; if (stack.hidden) openStacks.delete(place); else openStacks.add(place); },
    },
      el('td', {}, el('span', { class: 'level ' + g.level }, LEVEL_LABELS[g.level])),
      el('td', { class: 'statement', title: g.message }, el('div', { class: 'clamp' }, el('span', { class: 'err-type' }, g.type), ' ', headline(g))),
      el('td', { class: 'name', title: `${g.file}:${g.line}` }, el('span', { class: 'path-tail' }, el('bdi', {}, `${shortPath(g.file)}:${g.line}`))),
      el('td', { class: 'num' }, g.count.toLocaleString()),
      el('td', { class: 'num' + (g.max_per_request >= 5 ? ' hot' : '') }, g.max_per_request.toLocaleString()),
      el('td', { class: 'num' }, g.requests.toLocaleString()),
      el('td', { class: 'name', title: g.origin }, shortName(g.origin)),
    ), stack);
  }
  $('#err-table tbody').replaceChildren(...rows);
}
