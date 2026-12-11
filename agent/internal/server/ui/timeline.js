// The timeline of one request: its stacks over time, its queries and calls below.

import { $, api, el, fmtBytes, fmtNs, state } from './core.js';
import { frameColor, libraryOf, shortName } from './names.js';
import { KIND_LABELS } from './io.js';

const timeline = { data: null, id: null, start: 0, end: 1, boxes: [], drag: null };

const TL_ROW = 16;

const LANE = 14;

const MEMORY_LANE = 40;

const KIND_COLORS = { sql: '#93b4ff', http: '#c4a5ff', file: '#e5d27a', cache: '#6ee7c8', queue: '#fdba74', exec: '#fda4af', sleep: '#a8b3c2' };

export async function loadTimeline() {
  const hint = $('#timeline-hint');
  if (state.scope.kind !== 'request') {
    hint.hidden = false; timeline.data = null; drawTimeline(); return;
  }
  hint.hidden = true;
  const id = state.scope.id;
  const data = await api(`api/timeline/${encodeURIComponent(id)}` + (state.group ? '?group=1' : ''));
  if (timeline.id !== id) { timeline.start = 0; timeline.end = Math.max(data.wall_ns, 1); }
  timeline.id = id;
  timeline.data = data;
  drawTimeline();
}

// Consecutive samples with the same frame at the same depth become one box, as in a flame chart.
function timelineSpans(data) {
  const spans = [];
  const open = [];
  // Ticks drift: a sample may start a little after the previous one ended and still continue the same frames.
  const gap = Math.max(data.interval_ns, 1) * 1.5;
  for (const s of data.samples) {
    const frames = data.stacks[s.stack];
    // A sample is taken at the end of the time it stands for.
    const end = s.offset_ns;
    const start = Math.max(s.offset_ns - s.duration_ns, 0);
    let d = 0;
    while (d < frames.length && d < open.length && open[d].name === frames[d] && start - open[d].end <= gap) {
      open[d].end = end; d++;
    }
    for (let k = d; k < open.length; k++) spans.push(open[k]);
    open.length = d;
    for (let k = d; k < frames.length; k++) open.push({ name: frames[k], depth: k, start, end });
  }
  spans.push(...open);
  return spans;
}

function drawTimeline() {
  const canvas = $('#timeline');
  const ctx = canvas.getContext('2d');
  const dpr = window.devicePixelRatio || 1;
  const width = canvas.parentElement.clientWidth;
  const data = timeline.data;
  timeline.boxes = [];
  if (!data || !data.samples.length) {
    canvas.width = width * dpr; canvas.height = 30 * dpr; canvas.style.height = '30px';
    ctx.scale(dpr, dpr);
    if (data) { ctx.fillStyle = '#8b95a5'; ctx.font = '13px system-ui'; ctx.fillText('No samples in this request.', 4, 20); }
    return;
  }
  if (!data.spans) data.spans = timelineSpans(data);
  const depth = Math.max(...data.spans.map((sp) => sp.depth)) + 1;
  const kinds = [...new Set(data.events.map((e) => e.kind))];
  const AXIS = 20;
  const flameTop = AXIS;
  const lanesTop = flameTop + depth * TL_ROW + 10;
  const memory = data.samples.filter((p) => p.memory);
  const memoryTop = lanesTop + kinds.length * (LANE + 4) + 4;
  const height = memoryTop + (memory.length ? MEMORY_LANE + 4 : 0) + 6;
  canvas.width = width * dpr; canvas.height = height * dpr; canvas.style.height = height + 'px';
  ctx.scale(dpr, dpr);
  ctx.font = '11px ' + getComputedStyle(document.body).getPropertyValue('--mono');
  ctx.textBaseline = 'middle';
  const { start, end } = timeline;
  const scale = width / (end - start);
  const x = (ns) => (ns - start) * scale;

  // Axis: about 8 ticks on round values.
  const step = niceStep((end - start) / 8);
  ctx.fillStyle = '#8b95a5';
  ctx.strokeStyle = '#2c323c';
  for (let t = Math.ceil(start / step) * step; t <= end; t += step) {
    const px = Math.round(x(t)) + 0.5;
    ctx.beginPath(); ctx.moveTo(px, AXIS - 4); ctx.lineTo(px, height); ctx.stroke();
    ctx.fillText(fmtNs(t), px + 3, 8);
  }
  const libraries = new Set();
  for (const sp of data.spans) {
    if (sp.end < start || sp.start > end) continue;
    const x0 = Math.max(x(sp.start), 0);
    const w = Math.min(x(sp.end), width) - x0;
    if (w < 0.4) continue;
    const y = flameTop + sp.depth * TL_ROW;
    ctx.fillStyle = frameColor(sp.name);
    ctx.fillRect(x0, y, Math.max(w - 0.5, 0.5), TL_ROW - 1);
    libraries.add(libraryOf(sp.name));
    if (w > 36) {
      ctx.save(); ctx.beginPath(); ctx.rect(x0, y, w - 3, TL_ROW); ctx.clip();
      ctx.fillStyle = '#111';
      ctx.fillText(shortName(sp.name), x0 + 3, y + TL_ROW / 2);
      ctx.restore();
    }
    timeline.boxes.push({ x: x0, y, w, h: TL_ROW, span: sp });
  }
  kinds.forEach((k, i) => {
    const y = lanesTop + i * (LANE + 4);
    ctx.fillStyle = '#1b2028';
    ctx.fillRect(0, y, width, LANE);
    for (const e of data.events) {
      if (e.kind !== k) continue;
      const e0 = e.offset_ns, e1 = e.offset_ns + e.duration_ns;
      if (e1 < start || e0 > end) continue;
      const x0 = Math.max(x(e0), 0);
      const w = Math.max(Math.min(x(e1), width) - x0, 1.5);
      ctx.fillStyle = e.status === 1 || (e.status >= 400) ? '#f87171' : KIND_COLORS[k] || '#ccc';
      ctx.fillRect(x0, y + 1, w, LANE - 2);
      timeline.boxes.push({ x: x0, y, w, h: LANE, event: e });
    }
    ctx.fillStyle = '#e6e9ef';
    ctx.fillText(KIND_LABELS[k] || k, 3, y + LANE / 2);
  });
  if (memory.length) drawMemory(ctx, memory, memoryTop, width, x);
}

// drawMemory plots the memory in use at each sample, on a scale from the lowest to the highest of the request:
// a line that only climbs is memory the request keeps.
function drawMemory(ctx, memory, top, width, x) {
  const low = Math.min(...memory.map((p) => p.memory));
  const high = Math.max(...memory.map((p) => p.memory));
  const y = (m) => top + MEMORY_LANE - 2 - (high > low ? (m - low) / (high - low) : 0.5) * (MEMORY_LANE - 4);
  ctx.fillStyle = '#1b2028';
  ctx.fillRect(0, top, width, MEMORY_LANE);
  ctx.strokeStyle = '#f472b6';
  ctx.lineWidth = 1.5;
  ctx.beginPath();
  memory.forEach((p, i) => {
    const px = x(p.offset_ns);
    if (i === 0) ctx.moveTo(px, y(p.memory)); else ctx.lineTo(px, y(p.memory));
  });
  ctx.stroke();
  ctx.lineWidth = 1;
  ctx.fillStyle = '#e6e9ef';
  ctx.fillText(`Memory ${fmtBytes(low)} – ${fmtBytes(high)}`, 3, top + 8);
  timeline.boxes.push({ x: 0, y: top, w: width, h: MEMORY_LANE, memory, at: (px) => {
    const ns = timeline.start + px / width * (timeline.end - timeline.start);
    let near = memory[0];
    for (const p of memory) if (Math.abs(p.offset_ns - ns) < Math.abs(near.offset_ns - ns)) near = p;
    return near;
  } });
}

function niceStep(raw) {
  const p = Math.pow(10, Math.floor(Math.log10(Math.max(raw, 1))));
  for (const m of [1, 2, 5, 10]) if (m * p >= raw) return m * p;
  return 10 * p;
}

function timelineHit(ev) {
  const rect = $('#timeline').getBoundingClientRect();
  const px = ev.clientX - rect.left, py = ev.clientY - rect.top;
  for (let i = timeline.boxes.length - 1; i >= 0; i--) {
    const b = timeline.boxes[i];
    if (px >= b.x && px <= b.x + b.w && py >= b.y && py < b.y + b.h) return b;
  }
  return null;
}

function showTimelineTooltip(ev) {
  const tt = $('#tooltip');
  const b = timeline.drag ? null : timelineHit(ev);
  if (!b) { tt.hidden = true; return; }
  if (b.memory) {
    const p = b.at(ev.clientX - $('#timeline').getBoundingClientRect().left);
    tt.replaceChildren(el('div', { class: 'fn' }, 'Memory in use'), el('dl', {},
      el('dt', {}, 'At'), el('dd', {}, fmtNs(p.offset_ns)),
      el('dt', {}, 'Memory'), el('dd', {}, fmtBytes(p.memory)),
      el('dt', {}, 'Since start'), el('dd', {}, (p.memory >= b.memory[0].memory ? '+' : '−') + fmtBytes(Math.abs(p.memory - b.memory[0].memory)))));
  } else if (b.span) {
    tt.replaceChildren(el('div', { class: 'fn' }, b.span.name), el('dl', {},
      el('dt', {}, 'From'), el('dd', {}, fmtNs(b.span.start)),
      el('dt', {}, 'Duration'), el('dd', {}, fmtNs(b.span.end - b.span.start))));
  } else {
    const e = b.event;
    tt.replaceChildren(el('div', { class: 'fn' }, e.label || e.fingerprint), el('dl', {},
      el('dt', {}, 'Kind'), el('dd', {}, KIND_LABELS[e.kind] || e.kind),
      el('dt', {}, 'From'), el('dd', {}, fmtNs(e.offset_ns)),
      el('dt', {}, 'Duration'), el('dd', {}, fmtNs(e.duration_ns)),
      ...(e.status ? [el('dt', {}, 'Status'), el('dd', {}, e.status === 1 ? 'failed' : String(e.status))] : []),
      ...(e.origin ? [el('dt', {}, 'From code'), el('dd', {}, e.origin)] : [])));
  }
  tt.hidden = false;
  tt.style.left = Math.min(ev.clientX + 14, window.innerWidth - tt.offsetWidth - 8) + 'px';
  tt.style.top = Math.min(ev.clientY + 14, window.innerHeight - tt.offsetHeight - 8) + 'px';
}

export function bindTimeline() {
  const canvas = $('#timeline');
  const total = () => (timeline.data ? Math.max(timeline.data.wall_ns, 1) : 1);
  const clamp = () => {
    const span = Math.min(Math.max(timeline.end - timeline.start, 10_000), total());
    timeline.start = Math.min(Math.max(timeline.start, 0), total() - span);
    timeline.end = timeline.start + span;
  };
  canvas.addEventListener('wheel', (ev) => {
    if (!timeline.data) return;
    ev.preventDefault();
    const rect = canvas.getBoundingClientRect();
    const at = timeline.start + (ev.clientX - rect.left) / rect.width * (timeline.end - timeline.start);
    const factor = ev.deltaY < 0 ? 0.8 : 1.25;
    timeline.start = at - (at - timeline.start) * factor;
    timeline.end = at + (timeline.end - at) * factor;
    clamp(); drawTimeline();
  }, { passive: false });
  canvas.addEventListener('mousedown', (ev) => {
    timeline.drag = { x: ev.clientX, start: timeline.start, end: timeline.end };
    canvas.classList.add('dragging');
  });
  window.addEventListener('mouseup', () => { timeline.drag = null; canvas.classList.remove('dragging'); });
  window.addEventListener('mousemove', (ev) => {
    if (!timeline.drag) return;
    const d = timeline.drag;
    const shift = (d.x - ev.clientX) / canvas.getBoundingClientRect().width * (d.end - d.start);
    timeline.start = d.start + shift; timeline.end = d.end + shift;
    clamp(); drawTimeline();
  });
  canvas.addEventListener('mousemove', showTimelineTooltip);
  canvas.addEventListener('mouseleave', () => { $('#tooltip').hidden = true; });
  canvas.addEventListener('dblclick', (ev) => {
    const b = timelineHit(ev);
    if (b && b.span) { timeline.start = b.span.start; timeline.end = b.span.end; clamp(); drawTimeline(); }
  });
  $('#timeline-reset').addEventListener('click', () => { timeline.start = 0; timeline.end = total(); drawTimeline(); });
  window.addEventListener('resize', () => { if (state.view === 'timeline') drawTimeline(); });
}
