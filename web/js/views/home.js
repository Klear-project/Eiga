import { api } from '../api.js';
import { createMediaCard } from '../ui.js';

export async function renderHomeView(container, ctx) {
  container.innerHTML = '<div class="empty-state">Loading home...</div>';

  try {
    const [progressRes, libs] = await Promise.all([
      api.get('/api/progress'),
      Promise.resolve(ctx.libraries || []),
    ]);

    container.innerHTML = '';

    const cw = progressRes.continue_watching || [];
    if (cw.length > 0) {
      const sec = document.createElement('section');
      sec.className = 'section';
      sec.innerHTML = '<div class="section-header"><h2 class="section-title">Continue Watching</h2></div>';

      const grid = document.createElement('div');
      grid.className = 'media-grid';
      for (const entry of cw) {
        grid.appendChild(
          createMediaCard(entry.media, {
            progress: { position: entry.position, duration: entry.duration },
            onClick: () => ctx.router.navigate(`/player/${encodeURIComponent(entry.media.id)}`),
          }),
        );
      }
      sec.appendChild(grid);
      container.appendChild(sec);
    }

    if (libs.length > 0) {
      const libSec = document.createElement('section');
      libSec.className = 'section';
      libSec.innerHTML = '<div class="section-header"><h2 class="section-title">Libraries</h2></div>';

      const pills = document.createElement('div');
      pills.className = 'library-pills';
      for (const lib of libs) {
        const a = document.createElement('a');
        a.className = 'library-pill';
        a.href = `#/library/${encodeURIComponent(lib.id)}`;

        const left = document.createElement('div');
        const name = document.createElement('div');
        name.style.fontWeight = '600';
        name.textContent = lib.name;
        const typ = document.createElement('div');
        typ.style.fontSize = '0.82rem';
        typ.style.color = 'var(--text-secondary)';
        typ.textContent = lib.type;
        left.append(name, typ);

        const count = document.createElement('span');
        count.className = 'btn btn-sm';
        count.textContent = `${lib.item_count}`;

        a.append(left, count);
        pills.appendChild(a);
      }
      libSec.appendChild(pills);
      container.appendChild(libSec);
    }

    const recent = progressRes.recently_added || [];
    const recSec = document.createElement('section');
    recSec.className = 'section';
    recSec.innerHTML = '<div class="section-header"><h2 class="section-title">Recently Added</h2></div>';

    if (recent.length === 0) {
      const empty = document.createElement('div');
      empty.className = 'empty-state';
      empty.textContent = 'No media discovered yet. Open a library and run a scan or add files to your configured library paths.';
      recSec.appendChild(empty);
    } else {
      const grid = document.createElement('div');
      grid.className = 'media-grid';
      for (const item of recent) {
        grid.appendChild(
          createMediaCard(item, {
            onClick: () => {
              if (item.type === 'folder') {
                ctx.router.navigate(`/library/${encodeURIComponent(item.library_id)}?parent=${encodeURIComponent(item.id)}`);
              } else {
                ctx.router.navigate(`/media/${encodeURIComponent(item.id)}`);
              }
            },
          }),
        );
      }
      recSec.appendChild(grid);
    }
    container.appendChild(recSec);
  } catch (err) {
    container.innerHTML = '';
    const errDiv = document.createElement('div');
    errDiv.className = 'error-banner';
    errDiv.textContent = err.message || 'Failed to load home view';
    container.appendChild(errDiv);
  }
}
