import { api } from '../api.js';
import { eiga } from '../plugins.js';
import { formatTime } from '../ui.js';

export async function renderDetailView(container, ctx, mediaID) {
  container.innerHTML = '<div class="empty-state">Loading details...</div>';

  try {
    const item = await api.get(`/api/media/${encodeURIComponent(mediaID)}`);
    container.innerHTML = '';

    // Breadcrumbs
    if (item.breadcrumbs && item.breadcrumbs.length > 0) {
      const bc = document.createElement('div');
      bc.className = 'breadcrumbs';
      const libLink = document.createElement('a');
      libLink.href = `#/library/${encodeURIComponent(item.library_id)}`;
      libLink.textContent = 'Library';
      bc.appendChild(libLink);

      for (const crumb of item.breadcrumbs) {
        const sep = document.createElement('span');
        sep.textContent = '>';
        const a = document.createElement('a');
        a.href = `#/library/${encodeURIComponent(item.library_id)}?parent=${encodeURIComponent(crumb.id)}`;
        a.textContent = crumb.title;
        bc.append(sep, a);
      }
      container.appendChild(bc);
    }

    const hero = document.createElement('div');
    hero.className = 'detail-hero';

    const poster = document.createElement('div');
    poster.className = 'detail-poster';
    if (item.artwork_url) {
      const img = document.createElement('img');
      img.src = item.artwork_url;
      img.alt = item.title;
      poster.appendChild(img);
    } else {
      const ph = document.createElement('div');
      ph.className = 'poster-placeholder';
      ph.textContent = item.title;
      poster.appendChild(ph);
    }

    const info = document.createElement('div');
    info.className = 'detail-info';

    const h1 = document.createElement('h1');
    h1.textContent = item.title;

    const meta = document.createElement('div');
    meta.className = 'detail-meta';
    const metaParts = [];
    if (item.year) metaParts.push(String(item.year));
    if (item.duration > 0) metaParts.push(formatTime(item.duration));
    if (item.progress && item.progress.completed) {
      metaParts.push('Watched');
    } else if (item.progress && item.progress.position > 10) {
      metaParts.push(`Resume at ${formatTime(item.progress.position)}`);
    }
    meta.textContent = metaParts.join(' • ');

    info.append(h1, meta);

    if (item.type !== 'series' && item.type !== 'season' && item.type !== 'folder') {
      const actions = document.createElement('div');
      actions.className = 'detail-actions';

      const playBtn = document.createElement('a');
      playBtn.className = 'btn btn-primary';
      playBtn.href = `#/player/${encodeURIComponent(item.id)}`;
      if (item.progress && !item.progress.completed && item.progress.position > 10) {
        playBtn.textContent = `Resume at ${formatTime(item.progress.position)}`;
      } else {
        playBtn.textContent = 'Play';
      }
      actions.appendChild(playBtn);

      if (ctx.config && ctx.config.download_enabled) {
        const dlBtn = document.createElement('a');
        dlBtn.className = 'btn';
        dlBtn.href = `/media/${encodeURIComponent(item.id)}?download=true`;
        dlBtn.textContent = 'Download';
        actions.appendChild(dlBtn);
      }

      info.appendChild(actions);
    }

    hero.append(poster, info);
    container.appendChild(hero);

    // Series season & episode selector
    if (item.type === 'series') {
      const epData = await api.get(`/api/media/${encodeURIComponent(item.id)}/episodes`);
      const seasons = epData.seasons || [];

      if (seasons.length === 0) {
        const empty = document.createElement('div');
        empty.className = 'empty-state';
        empty.textContent = 'No episodes found in this series.';
        container.appendChild(empty);
      } else {
        let activeIdx = 0;
        const seasonTabs = document.createElement('div');
        seasonTabs.className = 'season-tabs';
        const epList = document.createElement('div');
        epList.className = 'episode-list';

        const renderSeason = (idx) => {
          activeIdx = idx;
          Array.from(seasonTabs.children).forEach((btn, i) => {
            btn.className = i === idx ? 'btn btn-sm btn-primary' : 'btn btn-sm';
          });
          epList.innerHTML = '';

          const season = seasons[idx];
          for (const ep of season.episodes || []) {
            const row = document.createElement('div');
            row.className = 'episode-row';

            const epInfo = document.createElement('div');
            epInfo.className = 'episode-info';

            const epTitle = document.createElement('div');
            epTitle.className = 'episode-title';
            const numPrefix = ep.episode_number ? `${ep.episode_number}. ` : '';
            epTitle.textContent = `${numPrefix}${ep.title}`;

            const epSub = document.createElement('div');
            epSub.className = 'episode-sub';
            if (ep.progress && ep.progress.completed) {
              epSub.textContent = 'Watched';
            } else if (ep.progress && ep.progress.position > 10) {
              epSub.textContent = `Resume at ${formatTime(ep.progress.position)}`;
            } else if (ep.duration > 0) {
              epSub.textContent = formatTime(ep.duration);
            }

            epInfo.append(epTitle, epSub);

            if (ep.progress && ep.progress.duration > 0) {
              const bar = document.createElement('div');
              bar.className = 'episode-progress-bar';
              const fill = document.createElement('div');
              fill.style.width = `${Math.min(100, (ep.progress.position / ep.progress.duration) * 100).toFixed(1)}%`;
              bar.appendChild(fill);
              epInfo.appendChild(bar);
            }

            const playLink = document.createElement('a');
            playLink.className = 'btn btn-sm btn-primary';
            playLink.href = `#/player/${encodeURIComponent(ep.id)}`;
            playLink.textContent = ep.progress && !ep.progress.completed && ep.progress.position > 10 ? 'Resume' : 'Play';

            row.append(epInfo, playLink);
            epList.appendChild(row);
          }
        };

        seasons.forEach((s, idx) => {
          const btn = document.createElement('button');
          btn.className = idx === activeIdx ? 'btn btn-sm btn-primary' : 'btn btn-sm';
          btn.textContent = s.title || `Season ${s.season_number}`;
          btn.addEventListener('click', () => renderSeason(idx));
          seasonTabs.appendChild(btn);
        });

        container.append(seasonTabs, epList);
        renderSeason(0);
      }
    }

    // Plugin detail panels
    for (const panel of eiga.getDetailPanels()) {
      const panelEl = document.createElement('div');
      panelEl.className = 'plugin-panel';
      const panelTitle = document.createElement('h3');
      panelTitle.textContent = panel.title;
      const body = document.createElement('div');
      panelEl.append(panelTitle, body);
      container.appendChild(panelEl);
      try {
        panel.render(body, item);
      } catch (err) {
        console.warn(`Plugin detail panel ${panel.id} failed:`, err);
      }
    }
  } catch (err) {
    container.innerHTML = '';
    const errDiv = document.createElement('div');
    errDiv.className = 'error-banner';
    errDiv.textContent = err.message || 'Failed to load media details';
    container.appendChild(errDiv);
  }
}
