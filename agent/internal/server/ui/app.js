// Nebula PHP Profiler — web interface. No dependency; data is always inserted as text, never as HTML,
// since function names and URIs come from the profiled application. This module wires the page.

import { $, showError, state } from './core.js';
import { refreshList, selectScope } from './requests.js';
import { applyHash, showView, writeHash } from './navigation.js';
import { bindTimeline } from './timeline.js';
import { bindBookmarklet } from './bookmarklet.js';
import { drawFlame, flameHit, setGroup, showTooltip } from './flame.js';
import { expandHotPath, renderTree } from './tree.js';
import { bindSort, lastEndpoints, lastFunctions, renderEndpoints, renderFunctions } from './tables.js';
import { drawCompare, drawDiffFlame, pickBaseline, renderCompare, showDiffTooltip } from './compare.js';
import { bindGraph, drawGraph, graph } from './graph.js';
import { lastIO, renderIO } from './io.js';
import { lastErrors, renderErrors } from './errors.js';
import { lastTrends, loadTrends, renderTrends } from './trends.js';

function init() {
  for (const tab of document.querySelectorAll('nav button')) tab.addEventListener('click', () => showView(tab.dataset.view));
  $('#refresh').addEventListener('click', () => { state.signature = ''; state.listSignature = ''; refreshList().catch(showError); });
  $('#reset').addEventListener('click', async () => {
    if (!confirm('Forget every profiled request kept by the agent?')) return;
    await fetch('api/reset', { method: 'POST', headers: { 'X-Nebula-Action': 'reset' } });
    selectScope({ kind: 'all' });
  });
  $('#scope-all').addEventListener('click', () => selectScope({ kind: 'all' }));
  $('#site-filter').addEventListener('change', (e) => {
    Object.assign(state, { site: e.target.value, endpoint: '', trendEndpoint: null });
    $('#endpoint-filter').value = '';
    selectScope({ kind: 'all' });
  });
  $('#endpoint-filter').addEventListener('change', (e) => { state.endpoint = e.target.value; selectScope({ kind: 'all' }); });

  const canvas = $('#flame');
  canvas.addEventListener('mousemove', (e) => showTooltip(e, flameHit(e)));
  canvas.addEventListener('mouseleave', () => { $('#tooltip').hidden = true; });
  canvas.addEventListener('click', (e) => { const n = flameHit(e); if (n) { state.zoom = n; drawFlame(); } });
  $('#flame-unzoom').addEventListener('click', () => { state.zoom = null; drawFlame(); });
  $('#flame-search').addEventListener('input', drawFlame);
  for (const box of document.querySelectorAll('.group-libraries')) {
    box.checked = state.group;
    box.addEventListener('change', () => setGroup(box.checked));
  }
  window.addEventListener('resize', () => { if (state.view === 'flame') drawFlame(); if (state.view === 'compare') drawDiffFlame(); });
  $('#diff-flame').addEventListener('mousemove', showDiffTooltip);
  $('#diff-flame').addEventListener('mouseleave', () => { $('#tooltip').hidden = true; });

  $('#share').addEventListener('click', async () => {
    writeHash();
    const button = $('#share');
    try {
      await navigator.clipboard.writeText(location.href);
      button.textContent = 'Copied';
    } catch {
      prompt('Link to this view:', location.href);
    }
    setTimeout(() => { button.textContent = 'Copy link'; }, 1500);
  });
  $('#tree-search').addEventListener('input', renderTree);
  $('#tree-expand').addEventListener('click', expandHotPath);
  $('#fn-search').addEventListener('input', () => renderFunctions(lastFunctions));
  bindGraph();
  bindTimeline();
  bindBookmarklet();
  for (const select of document.querySelectorAll('select.metric')) {
    select.addEventListener('change', () => {
      state.metric = select.value;
      for (const other of document.querySelectorAll('select.metric')) other.value = state.metric;
      state.zoom = null;
      graph.placed = false;
      if (state.view === 'graph') drawGraph(); else drawFlame();
    });
  }
  $('#io-search').addEventListener('input', () => lastIO && renderIO(lastIO));
  $('#io-kind').addEventListener('change', () => lastIO && renderIO(lastIO));
  bindSort('io-table', () => lastIO && renderIO(lastIO));
  $('#err-search').addEventListener('input', () => lastErrors && renderErrors(lastErrors));
  $('#err-level').addEventListener('change', () => lastErrors && renderErrors(lastErrors));
  bindSort('err-table', () => lastErrors && renderErrors(lastErrors));
  bindSort('fn-table', () => renderFunctions(lastFunctions));
  bindSort('ep-table', () => renderEndpoints(lastEndpoints));
  bindSort('trend-table', () => renderTrends(lastTrends));
  $('#trend-days').addEventListener('change', () => loadTrends().catch(showError));
  bindSort('cmp-table', drawCompare);
  $('#baseline').addEventListener('change', (e) => { pickBaseline(e.target.value); renderCompare().catch(showError); });

  window.addEventListener('hashchange', applyHash);
  if (location.hash) applyHash();
  refreshList().catch(showError);
  setInterval(() => { if ($('#auto').checked && !document.hidden) refreshList().catch(showError); }, 2000);
}

init();
