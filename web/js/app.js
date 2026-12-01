import { api } from './api.js';
import './cast.js';
import { eiga, loadPlugins } from './plugins.js';
import { Router } from './router.js';
import { renderAuthView, renderProfileView } from './views/auth.js';
import { renderDetailView } from './views/detail.js';
import { renderHomeView } from './views/home.js';
import { renderLibraryView } from './views/library.js';
import { renderPlayerView } from './views/player.js';
import { renderSearchView } from './views/search.js';

const appEl = document.getElementById('app');
const navbarEl = document.getElementById('navbar');
const navLibsEl = document.getElementById('nav-libraries');
const navPluginsEl = document.getElementById('nav-plugin-items');
const navProfileEl = document.getElementById('nav-profile');

const router = new Router();

const state = {
  user: null,
  hasUsers: true,
  libraries: [],
  config: null,
};

function renderNavbar(activePath = '/') {
  if (!state.user) {
    navbarEl.classList.add('hidden');
    return;
  }
  navbarEl.classList.remove('hidden');
  navProfileEl.textContent = state.user.username;

  navLibsEl.innerHTML = '';

  const homeLink = document.createElement('a');
  homeLink.href = '#/';
  homeLink.className = activePath === '/' ? 'nav-link active' : 'nav-link';
  homeLink.textContent = 'Home';
  navLibsEl.appendChild(homeLink);

  for (const lib of state.libraries) {
    const a = document.createElement('a');
    const target = `/library/${encodeURIComponent(lib.id)}`;
    a.href = `#${target}`;
    a.className = activePath === `/library/${lib.id}` ? 'nav-link active' : 'nav-link';
    a.textContent = lib.name;
    navLibsEl.appendChild(a);
  }

  navPluginsEl.innerHTML = '';
  for (const item of eiga.getMenuItems()) {
    const btn = document.createElement('button');
    btn.className = 'nav-link';
    btn.style.background = 'transparent';
    btn.style.border = 'none';
    btn.style.cursor = 'pointer';
    btn.textContent = item.label;
    btn.addEventListener('click', () => {
      try {
        item.onClick();
      } catch (err) {
        console.warn(`Plugin menu item ${item.id} error:`, err);
      }
    });
    navPluginsEl.appendChild(btn);
  }
}

async function refreshSessionData() {
  const [libsRes, cfgRes] = await Promise.all([
    api.get('/api/libraries'),
    api.get('/api/config'),
  ]);
  state.libraries = libsRes.libraries || [];
  state.config = cfgRes;
}

const ctx = {
  router,
  get user() {
    return state.user;
  },
  get libraries() {
    return state.libraries;
  },
  get config() {
    return state.config;
  },
  refreshLibraries: async () => {
    const libsRes = await api.get('/api/libraries');
    state.libraries = libsRes.libraries || [];
    renderNavbar(router.currentPath().split('?')[0]);
  },
  logout: async () => {
    await api.post('/api/auth/logout', {});
    state.user = null;
    state.libraries = [];
    renderNavbar('/');
    router.navigate('/login');
  },
};

function requireUser() {
  if (!state.hasUsers) {
    router.navigate('/setup');
    return false;
  }
  if (!state.user) {
    router.navigate('/login');
    return false;
  }
  return true;
}

router.onRoute = (path) => renderNavbar(path);

router.add('/setup', async () => {
  const status = await api.get('/api/auth/status');
  state.hasUsers = status.has_users;
  if (state.hasUsers) {
    router.navigate('/login');
    return;
  }
  renderNavbar('/setup');
  renderAuthView(appEl, 'setup', async (user) => {
    state.hasUsers = true;
    state.user = user;
    await refreshSessionData();
    router.navigate('/');
  });
});

router.add('/login', async () => {
  if (!state.hasUsers) {
    router.navigate('/setup');
    return;
  }
  renderNavbar('/login');
  renderAuthView(appEl, 'login', async (user) => {
    state.user = user;
    await refreshSessionData();
    router.navigate('/');
  });
});

router.add('/register', async () => {
  if (!state.hasUsers) {
    router.navigate('/setup');
    return;
  }
  renderNavbar('/register');
  renderAuthView(appEl, 'register', async (user) => {
    state.user = user;
    await refreshSessionData();
    router.navigate('/');
  });
});

router.add('/', async () => {
  if (!requireUser()) return;
  await renderHomeView(appEl, ctx);
});

router.add('/library/:id', async ({ params, query }) => {
  if (!requireUser()) return;
  await renderLibraryView(appEl, { ...ctx, query }, params.id, query.get('parent') || '');
});

router.add('/media/:id', async ({ params }) => {
  if (!requireUser()) return;
  await renderDetailView(appEl, ctx, params.id);
});

router.add('/player/:id', async ({ params }) => {
  if (!requireUser()) return;
  await renderPlayerView(appEl, ctx, params.id);
});

router.add('/search', async ({ query }) => {
  if (!requireUser()) return;
  renderSearchView(appEl, { ...ctx, query });
});

router.add('/profile', async () => {
  if (!requireUser()) return;
  await renderProfileView(appEl, ctx);
});

async function init() {
  await loadPlugins();

  try {
    const status = await api.get('/api/auth/status');
    state.hasUsers = status.has_users;
  } catch (err) {
    console.error('Failed to check auth status:', err);
  }

  if (state.hasUsers) {
    try {
      const me = await api.get('/api/auth/me');
      state.user = me.user;
      await refreshSessionData();
    } catch (_) {
      state.user = null;
    }
  }

  if (!state.hasUsers) {
    window.location.hash = '#/setup';
  } else if (!state.user && !['#/login', '#/register'].includes(window.location.hash)) {
    window.location.hash = '#/login';
  }

  await router.resolve();
}

init();
