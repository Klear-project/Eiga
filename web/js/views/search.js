import { api } from '../api.js';
import { createMediaCard } from '../ui.js';

export function renderSearchView(container, ctx) {
  container.innerHTML = '';

  const header = document.createElement('div');
  header.className = 'section-header';
  const title = document.createElement('h1');
  title.className = 'section-title';
  title.textContent = 'Search';
  header.appendChild(title);

  const input = document.createElement('input');
  input.className = 'input search-bar';
  input.type = 'search';
  input.placeholder = 'Search movies, series, episodes, videos...';
  input.value = ctx.query.get('q') || '';

  const resultsContainer = document.createElement('div');

  container.append(header, input, resultsContainer);

  let timer = null;

  const runSearch = async (q) => {
    const trimmed = q.trim();
    if (!trimmed) {
      resultsContainer.innerHTML = '<div class="empty-state">Type to search across your enabled libraries.</div>';
      return;
    }

    resultsContainer.innerHTML = '<div class="empty-state">Searching...</div>';
    try {
      const res = await api.get(`/api/search?q=${encodeURIComponent(trimmed)}`);
      const items = res.items || [];
      resultsContainer.innerHTML = '';

      if (items.length === 0) {
        resultsContainer.innerHTML = '<div class="empty-state">No matching items found.</div>';
        return;
      }

      const groups = [
        { key: 'movie', label: 'Movies' },
        { key: 'series', label: 'Series' },
        { key: 'episode', label: 'Episodes' },
        { key: 'video', label: 'Videos' },
      ];

      for (const g of groups) {
        const subset = items.filter((item) => item.type === g.key);
        if (subset.length === 0) continue;

        const sec = document.createElement('section');
        sec.className = 'section';
        const h2 = document.createElement('h2');
        h2.className = 'section-title';
        h2.style.marginBottom = '14px';
        h2.textContent = g.label;

        const grid = document.createElement('div');
        grid.className = 'media-grid';
        for (const item of subset) {
          grid.appendChild(
            createMediaCard(item, {
              onClick: () => {
                if (item.type === 'episode') {
                  ctx.router.navigate(`/player/${encodeURIComponent(item.id)}`);
                } else {
                  ctx.router.navigate(`/media/${encodeURIComponent(item.id)}`);
                }
              },
            }),
          );
        }
        sec.append(h2, grid);
        resultsContainer.appendChild(sec);
      }
    } catch (err) {
      resultsContainer.innerHTML = '';
      const errDiv = document.createElement('div');
      errDiv.className = 'error-banner';
      errDiv.textContent = err.message || 'Search failed';
      resultsContainer.appendChild(errDiv);
    }
  };

  input.addEventListener('input', () => {
    clearTimeout(timer);
    timer = setTimeout(() => runSearch(input.value), 300);
  });

  runSearch(input.value);
  input.focus();
}
