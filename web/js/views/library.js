import { api } from '../api.js';
import { createMediaCard } from '../ui.js';

export async function renderLibraryView(container, ctx, libID, parentID = '') {
  container.innerHTML = '<div class="empty-state">Loading library...</div>';

  const sort = ctx.query.get('sort') || 'name';

  try {
    const lib = await api.get(`/api/libraries/${encodeURIComponent(libID)}`);

    let parentDetail = null;
    if (parentID) {
      try {
        parentDetail = await api.get(`/api/media/${encodeURIComponent(parentID)}`);
      } catch (_) {}
    }

    const params = new URLSearchParams({ library_id: libID, sort });
    if (parentID) params.set('parent_id', parentID);

    const mediaRes = await api.get(`/api/media?${params.toString()}`);
    const items = mediaRes.items || [];

    container.innerHTML = '';

    // Breadcrumbs for folder browsing
    if (parentDetail) {
      const bc = document.createElement('div');
      bc.className = 'breadcrumbs';

      const rootLink = document.createElement('a');
      rootLink.href = `#/library/${encodeURIComponent(libID)}`;
      rootLink.textContent = lib.name;
      bc.appendChild(rootLink);

      for (const crumb of parentDetail.breadcrumbs || []) {
        const sep = document.createElement('span');
        sep.textContent = '>';
        const link = document.createElement('a');
        link.href = `#/library/${encodeURIComponent(libID)}?parent=${encodeURIComponent(crumb.id)}`;
        link.textContent = crumb.title;
        bc.append(sep, link);
      }

      const sep = document.createElement('span');
      sep.textContent = '>';
      const current = document.createElement('span');
      current.style.color = 'var(--text-primary)';
      current.textContent = parentDetail.title;
      bc.append(sep, current);
      container.appendChild(bc);
    }

    const header = document.createElement('div');
    header.className = 'section-header';

    const title = document.createElement('h1');
    title.className = 'section-title';
    title.textContent = parentDetail ? parentDetail.title : lib.name;

    const controls = document.createElement('div');
    controls.style.display = 'flex';
    controls.style.gap = '10px';
    controls.style.alignItems = 'center';

    const sortSel = document.createElement('select');
    sortSel.className = 'select';
    for (const opt of [
      { value: 'name', label: 'Sort: Name' },
      { value: 'recent', label: 'Sort: Recently Added' },
      { value: 'year', label: 'Sort: Year' },
    ]) {
      const o = document.createElement('option');
      o.value = opt.value;
      o.textContent = opt.label;
      if (opt.value === sort) o.selected = true;
      sortSel.appendChild(o);
    }
    sortSel.addEventListener('change', () => {
      const q = new URLSearchParams();
      if (parentID) q.set('parent', parentID);
      q.set('sort', sortSel.value);
      ctx.router.navigate(`/library/${encodeURIComponent(libID)}?${q.toString()}`);
    });

    const scanBtn = document.createElement('button');
    scanBtn.className = 'btn btn-sm';
    scanBtn.textContent = 'Scan';
    scanBtn.addEventListener('click', async () => {
      scanBtn.disabled = true;
      scanBtn.textContent = 'Scanning...';
      try {
        await api.post(`/api/libraries/${encodeURIComponent(libID)}/scan`, {});
        await ctx.refreshLibraries();
        await renderLibraryView(container, ctx, libID, parentID);
      } catch (err) {
        scanBtn.disabled = false;
        scanBtn.textContent = 'Scan';
        alert(err.message || 'Scan failed');
      }
    });

    controls.append(sortSel, scanBtn);
    header.append(title, controls);
    container.appendChild(header);

    if (items.length === 0) {
      const empty = document.createElement('div');
      empty.className = 'empty-state';
      empty.textContent = 'No items found in this folder.';
      container.appendChild(empty);
      return;
    }

    const grid = document.createElement('div');
    grid.className = 'media-grid';
    for (const item of items) {
      grid.appendChild(
        createMediaCard(item, {
          onClick: () => {
            if (item.type === 'folder') {
              ctx.router.navigate(`/library/${encodeURIComponent(libID)}?parent=${encodeURIComponent(item.id)}`);
            } else {
              ctx.router.navigate(`/media/${encodeURIComponent(item.id)}`);
            }
          },
        }),
      );
    }
    container.appendChild(grid);
  } catch (err) {
    container.innerHTML = '';
    const errDiv = document.createElement('div');
    errDiv.className = 'error-banner';
    errDiv.textContent = err.message || 'Failed to load library';
    container.appendChild(errDiv);
  }
}
