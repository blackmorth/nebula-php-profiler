// The bookmarklet that turns profiling on and off for a site, through the nebula_profile cookie.

import { $ } from './core.js';

// Toggles the nebula_profile cookie on the current site, then reloads: the extension profiles every request that
// carries the cookie (nebula.trigger_key, when set, must be its value).
function bookmarkletCode(key) {
  const value = JSON.stringify(key || '1');
  return 'javascript:(()=>{const v=' + value + ',on=document.cookie.split("; ").some(c=>c.startsWith("nebula_profile="));' +
    'document.cookie="nebula_profile="+(on?";max-age=0":encodeURIComponent(v)+";max-age=86400")+";path=/;SameSite=Lax";' +
    'alert("Nebula profiling "+(on?"off":"on")+" for "+location.host);location.reload()})()';
}

export function bindBookmarklet() {
  const link = $('#bookmarklet');
  const input = $('#bookmarklet-key');
  input.value = localStorage.getItem('nebula.trigger_key') || '';
  const update = () => { link.href = bookmarkletCode(input.value.trim()); localStorage.setItem('nebula.trigger_key', input.value.trim()); };
  input.addEventListener('input', update);
  link.addEventListener('click', (ev) => { ev.preventDefault(); alert('Drag this button to your bookmarks bar, then click it on a page of your site.'); });
  update();
}
