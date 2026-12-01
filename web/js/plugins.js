import { api } from './api.js';

const registry = {
  themes: [],
  playerButtons: [],
  detailPanels: [],
  menuItems: [],
};

const loadedAssets = new Set();

function injectStylesheet(href) {
  if (!href || loadedAssets.has(href)) return;
  loadedAssets.add(href);
  const link = document.createElement('link');
  link.rel = 'stylesheet';
  link.href = href;
  document.head.appendChild(link);
}

function injectScript(src) {
  if (!src || loadedAssets.has(src)) return Promise.resolve();
  loadedAssets.add(src);
  return new Promise((resolve) => {
    const s = document.createElement('script');
    s.src = src;
    s.async = true;
    s.onload = () => resolve();
    s.onerror = () => resolve();
    document.head.appendChild(s);
  });
}

export const eiga = {
  registerTheme({ id, name, cssPath }) {
    if (!id || !cssPath) return;
    registry.themes.push({ id, name: name || id, cssPath });
    injectStylesheet(cssPath);
  },

  registerPlayerButton({ id, icon, tooltip, onClick }) {
    if (!id || typeof onClick !== 'function') return;
    registry.playerButtons.push({ id, icon: icon || '*', tooltip: tooltip || id, onClick });
  },

  registerDetailPanel({ id, title, render }) {
    if (!id || typeof render !== 'function') return;
    registry.detailPanels.push({ id, title: title || id, render });
  },

  registerMenuItem({ id, label, onClick }) {
    if (!id || typeof onClick !== 'function') return;
    registry.menuItems.push({ id, label: label || id, onClick });
  },

  getThemes: () => [...registry.themes],
  getPlayerButtons: () => [...registry.playerButtons],
  getDetailPanels: () => [...registry.detailPanels],
  getMenuItems: () => [...registry.menuItems],
};

window.eiga = eiga;

export async function loadPlugins() {
  try {
    const res = await api.get('/api/plugins');
    const list = res.plugins || [];
    const promises = [];
    for (const p of list) {
      if (p.client && p.client.style_url) {
        injectStylesheet(p.client.style_url);
      }
      if (p.client && p.client.script_url) {
        promises.push(injectScript(p.client.script_url));
      }
    }
    await Promise.all(promises);
  } catch (err) {
    console.warn('Plugin load skipped:', err);
  }
}
