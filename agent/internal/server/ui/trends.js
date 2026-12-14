// Trends: what the history keeps beyond the latest requests, an endpoint over days against the period before.

import { $, api, el, fmtBytes, fmtNs, siteTag, state, svgEl } from './core.js';
import { sortRows } from './tables.js';

export let lastTrends = [];

export async function loadTrends() {
  const days = $('#trend-days').value;
  renderTrends((await api('api/trends?days=' + days)).filter((t) => !state.site || t.site === state.site));
  if (state.trendEndpoint) await loadCourse(state.trendEndpoint);
  else $('#trend-course').hidden = true;
}

function changeText(pct) {
  if (pct === undefined) return '';
  return (pct > 0 ? '+' : pct < 0 ? '−' : '') + Math.abs(pct) + '%';
}

function changeClass(pct) {
  return pct >= 20 ? 'num delta-up' : pct <= -20 ? 'num delta-down' : 'num';
}

export function renderTrends(rows) {
  lastTrends = rows;
  $('#trend-empty').hidden = rows.length > 0;
  const data = rows.map((t) => ({
    ...t, requests: t.now.requests, median_ns: t.now.median_ns, p95_ns: t.now.p95_ns, before_ns: t.before.median_ns,
    avg_cpu_ns: t.now.avg_cpu_ns, sql: t.now.sql_per_request, errors: t.now.errors,
    // New endpoints sort below every change.
    change: t.change_pct ?? -Infinity,
  }));
  $('#trend-table tbody').replaceChildren(...sortRows('trend-table', data, 'requests').map((t) => el('tr', {
    class: 'clickable' + (t.endpoint === state.trendEndpoint?.endpoint && t.site === state.trendEndpoint.site ? ' selected' : ''), title: 'Show its course',
    onclick: () => { state.trendEndpoint = { endpoint: t.endpoint, site: t.site }; renderTrends(lastTrends); loadCourse(state.trendEndpoint); },
  },
    el('td', { class: 'name' }, t.endpoint, ' ', siteTag(t.site)),
    el('td', { class: 'num' }, t.requests),
    el('td', { class: 'num' }, fmtNs(t.median_ns)),
    el('td', { class: 'num' }, fmtNs(t.p95_ns)),
    el('td', { class: 'num' }, t.before_ns ? fmtNs(t.before_ns) : '–'),
    el('td', { class: changeClass(t.change_pct) }, changeText(t.change_pct)),
    el('td', { class: 'num' }, fmtNs(t.avg_cpu_ns)),
    el('td', { class: 'num' }, t.sql.toFixed(1)),
    el('td', { class: 'num' }, t.errors || ''),
    el('td', { class: 'trend' }, medianLine(t.medians)),
  )));
}

// medianLine draws the median over the period, a gap where there was no request.
function medianLine(medians) {
  const width = 120, height = 22;
  const top = Math.max(...medians, 1);
  const x = (i) => (i * width / Math.max(medians.length - 1, 1)).toFixed(1);
  const y = (v) => (height - 1 - v / top * (height - 2)).toFixed(1);
  return svgEl('svg', { width, height, viewBox: `0 0 ${width} ${height}`, class: 'sparkline', role: 'img',
    'aria-label': `median over the period, highest ${fmtNs(top)}` },
  svgEl('title', {}, `Median over the period, oldest on the left; highest ${fmtNs(top)}`),
  svgEl('path', { d: pathOf(medians.map((v, i) => (v ? [x(i), y(v)] : null))) }));
}

// pathOf joins the points that follow each other; null breaks the line.
function pathOf(points) {
  let d = '', open = false;
  for (const p of points) {
    if (!p) { open = false; continue; }
    d += (open ? 'L' : 'M') + p[0] + ',' + p[1];
    open = true;
  }
  return d;
}

async function loadCourse({ endpoint, site }) {
  const days = $('#trend-days').value;
  const course = await api('api/trends/course?days=' + days + '&endpoint=' + encodeURIComponent(endpoint) + (site ? '&site=' + encodeURIComponent(site) : ''));
  $('#trend-course').hidden = false;
  $('#trend-title').replaceChildren(endpoint, ' ', siteTag(site) ?? '');
  $('#trend-chart').replaceChildren(chart(course));
  $('#trend-fn-table tbody').replaceChildren(...course.functions.map((f) => {
    const pct = f.before_ns ? Math.round((f.now_ns / f.before_ns - 1) * 100) : undefined;
    return el('tr', {},
      el('td', { class: 'name', title: f.name }, f.name),
      el('td', { class: 'num' }, f.before_ns ? fmtNs(f.before_ns) : '–'),
      el('td', { class: 'num' }, f.now_ns ? fmtNs(f.now_ns) : '–'),
      el('td', { class: changeClass(pct) }, f.before_ns ? changeText(pct) : 'new'));
  }));
  $('#trend-fn-empty').hidden = course.functions.length > 0;
}

function stepLabel(start, stepHours) {
  const d = new Date(start);
  const day = d.toLocaleDateString(undefined, { weekday: 'short', day: 'numeric', month: 'short' });
  return stepHours >= 24 ? day : day + ' ' + d.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' });
}

// chart draws the median and p95 wall time of each step, above bars of its number of requests.
function chart(course) {
  const width = 900, height = 240, left = 64, right = 8, top = 10, timeHeight = 160, barsTop = 190, barsHeight = 36;
  const points = course.points;
  const slowest = Math.max(...points.map((p) => p.p95_ns), 1);
  const busiest = Math.max(...points.map((p) => p.requests), 1);
  const step = (width - left - right) / points.length;
  const x = (i) => left + step * (i + 0.5);
  const y = (ns) => top + timeHeight - ns / slowest * timeHeight;
  const line = (key) => pathOf(points.map((p, i) => (p.requests ? [x(i).toFixed(1), y(p[key]).toFixed(1)] : null)));

  const svg = svgEl('svg', { viewBox: `0 0 ${width} ${height}`, class: 'trend-chart', role: 'img',
    'aria-label': `Median and p95 wall time of ${course.endpoint}, steps of ${course.step_hours} hour(s)` },
  svgEl('line', { x1: left, x2: width - right, y1: top + timeHeight, y2: top + timeHeight, class: 'axis' }),
  svgEl('text', { x: left - 6, y: top + 8, class: 'axis-label', 'text-anchor': 'end' }, fmtNs(slowest)),
  svgEl('text', { x: left - 6, y: top + timeHeight, class: 'axis-label', 'text-anchor': 'end' }, '0'),
  svgEl('text', { x: left - 6, y: barsTop + barsHeight, class: 'axis-label', 'text-anchor': 'end' }, busiest + ' req.'),
  svgEl('text', { x: left, y: height - 2, class: 'axis-label' }, stepLabel(points[0].start, course.step_hours)),
  svgEl('text', { x: width - right, y: height - 2, class: 'axis-label', 'text-anchor': 'end' },
    stepLabel(points[points.length - 1].start, course.step_hours)),
  svgEl('path', { d: line('p95_ns'), class: 'p95' }),
  svgEl('path', { d: line('median_ns'), class: 'median' }));

  points.forEach((p, i) => {
    const h = p.requests / busiest * barsHeight;
    const tip = `${stepLabel(p.start, course.step_hours)}: ${p.requests} request(s)` + (p.requests
      ? `, median ${fmtNs(p.median_ns)}, p95 ${fmtNs(p.p95_ns)}, CPU ${fmtNs(p.avg_cpu_ns)}, ${p.sql_per_request.toFixed(1)} SQL, peak ${fmtBytes(p.peak_memory)}` +
        (p.errors ? `, ${p.errors} PHP error(s)` : '') + (p.fatal ? `, ${p.fatal} fatal` : '')
      : '');
    svg.append(svgEl('rect', { x: (left + step * i + 0.5).toFixed(1), y: (barsTop + barsHeight - h).toFixed(1), width: Math.max(step - 1, 0.5).toFixed(1), height: h.toFixed(1), class: 'requests' }));
    // A column the height of the chart, so that the tooltip comes anywhere above the step.
    svg.append(svgEl('rect', { x: (left + step * i).toFixed(1), y: top, width: step.toFixed(1), height: barsTop + barsHeight - top, class: 'hover' },
      svgEl('title', {}, tip)));
  });
  return svg;
}
