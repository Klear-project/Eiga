export class Router {
  constructor() {
    this.routes = [];
    this.cleanupFn = null;
    this.onRoute = null;
    window.addEventListener('hashchange', () => this.resolve());
  }

  add(pattern, handler) {
    const parts = pattern.split('/').filter(Boolean);
    this.routes.push({ parts, handler });
  }

  setCleanup(fn) {
    this.cleanupFn = typeof fn === 'function' ? fn : null;
  }

  navigate(hashPath) {
    if (!hashPath.startsWith('#')) {
      hashPath = '#' + hashPath;
    }
    if (window.location.hash === hashPath) {
      this.resolve();
    } else {
      window.location.hash = hashPath;
    }
  }

  currentPath() {
    const raw = window.location.hash.replace(/^#/, '');
    if (!raw || raw === '') return '/';
    return raw.startsWith('/') ? raw : '/' + raw;
  }

  async resolve() {
    if (this.cleanupFn) {
      try {
        this.cleanupFn();
      } catch (_) {}
      this.cleanupFn = null;
    }

    const fullPath = this.currentPath();
    const [pathOnly, queryStr] = fullPath.split('?');
    const query = new URLSearchParams(queryStr || '');
    const segments = pathOnly.split('/').filter(Boolean);

    for (const route of this.routes) {
      if (route.parts.length !== segments.length) continue;
      const params = {};
      let matched = true;
      for (let i = 0; i < route.parts.length; i++) {
        const rp = route.parts[i];
        const seg = decodeURIComponent(segments[i]);
        if (rp.startsWith(':')) {
          params[rp.slice(1)] = seg;
        } else if (rp !== seg) {
          matched = false;
          break;
        }
      }
      if (matched) {
        if (this.onRoute) this.onRoute(pathOnly);
        await route.handler({ params, query, path: pathOnly });
        return;
      }
    }

    if (this.onRoute) this.onRoute('/');
    this.navigate('/');
  }
}
