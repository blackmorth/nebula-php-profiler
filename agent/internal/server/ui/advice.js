// Recommendations: the problems found, above every view.

import { $, api, el, fmtNs, state } from './core.js';

let adviceKey = '';

// Open until the user folds it; kept across visits.
let adviceOpen = localStorage.getItem('nebula.advice') !== '0';

// A problem that comes from the same calls as the one it is listed under. Its time is the same time: not shown.
function sameCause(r) {
  return el('details', { class: 'same-cause' },
    el('summary', {}, 'Same cause: ', r.title),
    el('span', { class: 'detail' }, r.detail),
    el('span', { class: 'fix' }, r.fix));
}

// cost: what a problem takes from each request, or from those that have it when the others do not.
function cost(r) {
  if (r.concerned?.impact_ns) return ` (≈ ${fmtNs(r.concerned.impact_ns)} in ${r.concerned.requests} of ${r.concerned.of} requests)`;
  return r.impact_ns ? ` (≈ ${fmtNs(r.impact_ns)} per request)` : '';
}

export async function loadAdvice(suffix) {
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
      el('span', { class: 'title' }, r.title, cost(r)),
      el('span', { class: 'detail' + (r.id.startsWith('loop') || r.id === 'slow-query' ? ' code' : '') }, r.detail),
      el('span', { class: 'fix' }, r.fix),
      ...(r.related ?? []).map(sameCause)))));
  details.open = adviceOpen;
  details.addEventListener('toggle', () => { adviceOpen = details.open; localStorage.setItem('nebula.advice', adviceOpen ? '1' : '0'); });
  box.replaceChildren(details);
  box.hidden = false;
}
