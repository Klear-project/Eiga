export function formatTime(seconds) {
  if (!seconds || !Number.isFinite(seconds) || seconds < 0) return '0:00';
  const total = Math.floor(seconds);
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  const pad = (n) => String(n).padStart(2, '0');
  return h > 0 ? `${h}:${pad(m)}:${pad(s)}` : `${m}:${pad(s)}`;
}

export function createMediaCard(item, options = {}) {
  const {
    onClick,
    progress = null,
    wide = false,
    badge = '',
  } = options;

  const card = document.createElement('div');
  card.className = 'media-card';
  card.tabIndex = 0;

  const posterWrap = document.createElement('div');
  posterWrap.className = wide ? 'poster-wrap wide' : 'poster-wrap';

  if (item.artwork_url) {
    const img = document.createElement('img');
    img.src = item.artwork_url;
    img.alt = item.title || 'Media artwork';
    img.loading = 'lazy';
    posterWrap.appendChild(img);
  } else {
    const ph = document.createElement('div');
    ph.className = 'poster-placeholder';
    const icon = document.createElement('span');
    icon.style.fontSize = '1.8rem';
    icon.textContent = item.type === 'folder' ? '📁' : item.type === 'series' ? '📺' : '🎬';
    const label = document.createElement('span');
    label.textContent = item.title || 'Untitled';
    ph.append(icon, label);
    posterWrap.appendChild(ph);
  }

  const badgeText = badge || (item.year ? String(item.year) : '');
  if (badgeText) {
    const b = document.createElement('span');
    b.className = 'card-badge';
    b.textContent = badgeText;
    posterWrap.appendChild(b);
  }

  if (progress && progress.duration > 0) {
    const pct = Math.min(100, Math.max(0, (progress.position / progress.duration) * 100));
    const track = document.createElement('div');
    track.className = 'card-progress-track';
    const fill = document.createElement('div');
    fill.className = 'card-progress-fill';
    fill.style.width = `${pct.toFixed(1)}%`;
    track.appendChild(fill);
    posterWrap.appendChild(track);
  }

  const body = document.createElement('div');
  body.className = 'card-body';

  const title = document.createElement('div');
  title.className = 'card-title';
  title.textContent = item.title || 'Untitled';
  title.title = item.title || '';

  const meta = document.createElement('div');
  meta.className = 'card-meta';
  if (progress && progress.duration > 0) {
    const remaining = Math.max(0, progress.duration - progress.position);
    meta.textContent = `${formatTime(remaining)} left`;
  } else if (item.type === 'episode') {
    meta.textContent = `S${String(item.season_number || 0).padStart(2, '0')}E${String(item.episode_number || 0).padStart(2, '0')}`;
  } else if (item.type === 'folder') {
    meta.textContent = 'Folder';
  } else if (item.year) {
    meta.textContent = String(item.year);
  } else {
    meta.textContent = item.type ? item.type.charAt(0).toUpperCase() + item.type.slice(1) : '';
  }

  body.append(title, meta);
  card.append(posterWrap, body);

  if (onClick) {
    card.addEventListener('click', onClick);
    card.addEventListener('keydown', (e) => {
      if (e.key === 'Enter' || e.key === ' ') {
        e.preventDefault();
        onClick();
      }
    });
  }

  return card;
}
