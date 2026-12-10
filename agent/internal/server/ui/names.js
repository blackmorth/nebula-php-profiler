// Frame names: their library, their short form and the colour that says whose code it is.

import { state } from './core.js';

function hue(name) {
  let h = 0;
  for (let i = 0; i < name.length; i++) h = (h * 31 + name.charCodeAt(i)) >>> 0;
  return h;
}

// The first namespace segment, as the agent's libraryOf: "" for global functions, PHP's classes, {main}…
// Twig templates, named by the probe after their file: the application's own code, or a bundle's (@EasyAdmin/…).
export const TEMPLATES = 'Templates';

export function libraryOf(name) {
  if (name.startsWith('{') || name.startsWith('include ')) return '';
  const cls = name.split('::')[0];
  if (cls.endsWith('.twig')) return cls.startsWith('@') ? cls.slice(1).split('/')[0] : TEMPLATES;
  if (name.endsWith(' …')) return name.split(' ')[0]; // "Symfony › Twig …", folded by the agent
  const i = name.indexOf('\\');
  const j = name.indexOf('::');
  return i > 0 && (j < 0 || i < j) ? name.slice(0, i) : '';
}

// The name without its namespace: "Connection::executeQuery" for "Doctrine\\DBAL\\Connection::executeQuery".
export function shortName(name) {
  if (name.startsWith('{') || name.startsWith('include ')) return name;
  const j = name.indexOf('::');
  const cls = j < 0 ? name : name.slice(0, j);
  const k = cls.lastIndexOf('\\');
  return k < 0 ? name : name.slice(k + 1);
}

export function isAppLibrary(lib) {
  return (state.appNamespaces || ['App']).includes(lib);
}

// Colours say whose code it is: the application in green, each library in a hue of its own, PHP itself grey.
const LIBRARY_HUES = [210, 265, 28, 330, 190, 48, 290, 0];

export function libraryColor(lib, name) {
  if (lib === '') {
    if (name === 'all' || name.startsWith('{') || name.startsWith('include ')) return 'hsl(220, 12%, 62%)';
    return 'hsl(220, 8%, 48%)';
  }
  if (isAppLibrary(lib)) return 'hsl(145, 55%, 46%)';
  if (lib === TEMPLATES) return 'hsl(168, 48%, 58%)';
  return `hsl(${LIBRARY_HUES[hue(lib) % LIBRARY_HUES.length]}, 58%, 60%)`;
}

export function frameColor(name, match) {
  if (match === false) return '#2a2f38';
  if (match === true) return '#f59e0b';
  return libraryColor(libraryOf(name), name);
}
