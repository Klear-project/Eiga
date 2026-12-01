import { api } from '../api.js';
import { castController } from '../cast.js';
import { eiga } from '../plugins.js';
import { formatTime } from '../ui.js';

export async function renderPlayerView(container, ctx, mediaID) {
  container.innerHTML = '';
  container.classList.add('player-fullscreen');
  const navbar = document.getElementById('navbar');
  if (navbar) navbar.classList.add('hidden');

  const shell = document.createElement('div');
  shell.className = 'player-shell';

  const video = document.createElement('video');
  video.className = 'player-video';
  video.src = `/media/${encodeURIComponent(mediaID)}`;
  video.playsInline = true;
  video.preload = 'metadata';

  const castBanner = document.createElement('div');
  castBanner.className = 'cast-status-banner hidden';

  const overlay = document.createElement('div');
  overlay.className = 'player-overlay';

  // Top bar
  const topBar = document.createElement('div');
  topBar.className = 'player-top';
  const topLeft = document.createElement('div');
  topLeft.className = 'player-top-left';

  const backBtn = document.createElement('button');
  backBtn.className = 'ctrl-btn';
  backBtn.textContent = '← Back';

  const titleWrap = document.createElement('div');
  const titleEl = document.createElement('div');
  titleEl.className = 'player-title';
  titleEl.textContent = 'Loading...';
  const subTitleEl = document.createElement('div');
  subTitleEl.className = 'player-subtitle';
  titleWrap.append(titleEl, subTitleEl);

  topLeft.append(backBtn, titleWrap);
  topBar.appendChild(topLeft);

  // Bottom bar
  const bottomBar = document.createElement('div');
  bottomBar.className = 'player-bottom';

  const seekWrap = document.createElement('div');
  seekWrap.className = 'seek-wrap';
  const seekTrack = document.createElement('div');
  seekTrack.className = 'seek-track';
  const seekFill = document.createElement('div');
  seekFill.className = 'seek-fill';
  seekTrack.appendChild(seekFill);
  const seekPreview = document.createElement('div');
  seekPreview.className = 'seek-preview';
  seekWrap.append(seekTrack, seekPreview);

  const controlsRow = document.createElement('div');
  controlsRow.className = 'controls-row';

  const leftCtrls = document.createElement('div');
  leftCtrls.className = 'controls-left';

  const playBtn = document.createElement('button');
  playBtn.className = 'ctrl-btn';
  playBtn.textContent = 'Play';

  const timeReadout = document.createElement('span');
  timeReadout.className = 'time-readout';
  timeReadout.textContent = '0:00 / 0:00';

  const muteBtn = document.createElement('button');
  muteBtn.className = 'ctrl-btn';
  muteBtn.textContent = 'Mute';

  const volSlider = document.createElement('input');
  volSlider.className = 'volume-slider';
  volSlider.type = 'range';
  volSlider.min = '0';
  volSlider.max = '1';
  volSlider.step = '0.05';
  volSlider.value = '1';

  leftCtrls.append(playBtn, timeReadout, muteBtn, volSlider);

  const rightCtrls = document.createElement('div');
  rightCtrls.className = 'controls-right';

  const subMenuWrap = document.createElement('div');
  subMenuWrap.className = 'subtitle-menu-wrap hidden';
  const subBtn = document.createElement('button');
  subBtn.className = 'ctrl-btn';
  subBtn.textContent = 'CC';
  const subMenu = document.createElement('div');
  subMenu.className = 'subtitle-menu hidden';
  subMenuWrap.append(subBtn, subMenu);

  const nextBtn = document.createElement('button');
  nextBtn.className = 'ctrl-btn hidden';
  nextBtn.textContent = 'Next Episode →';

  const dlLink = document.createElement('a');
  dlLink.className = 'ctrl-btn hidden';
  dlLink.href = `/media/${encodeURIComponent(mediaID)}?download=true`;
  dlLink.textContent = 'Download';

  const castBtn = document.createElement('button');
  castBtn.className = 'ctrl-btn hidden';
  castBtn.textContent = 'Cast';

  const fsBtn = document.createElement('button');
  fsBtn.className = 'ctrl-btn';
  fsBtn.textContent = 'Fullscreen';

  rightCtrls.append(subMenuWrap, nextBtn, dlLink, castBtn, fsBtn);
  controlsRow.append(leftCtrls, rightCtrls);
  bottomBar.append(seekWrap, controlsRow);
  overlay.append(topBar, bottomBar);

  const nextUpCard = document.createElement('div');
  nextUpCard.className = 'next-up-card hidden';

  shell.append(video, castBanner, nextUpCard, overlay);
  container.appendChild(shell);

  let mediaData = null;
  let nextEpisode = null;
  let subtitles = [];
  let lastProgressSentAt = 0;
  let startedSent = false;
  let nextUpDismissed = false;
  let idleTimer = null;

  const showControls = () => {
    shell.classList.remove('idle');
    clearTimeout(idleTimer);
    if (!video.paused) {
      idleTimer = setTimeout(() => shell.classList.add('idle'), 3000);
    }
  };

  shell.addEventListener('mousemove', showControls);
  shell.addEventListener('touchstart', showControls);

  const reportProgress = (force = false, eventType = 'progress', overridePos = null, overrideDur = null) => {
    const pos = overridePos !== null ? overridePos : video.currentTime || 0;
    const dur = overrideDur !== null ? overrideDur : video.duration || 0;
    if (!Number.isFinite(pos) || !Number.isFinite(dur) || dur <= 0) return;

    const now = Date.now();
    if (!force && now - lastProgressSentAt < 10000) return;
    lastProgressSentAt = now;

    api.post('/api/progress', {
      media_id: mediaID,
      position: pos,
      duration: dur,
      event: eventType,
    }).catch(() => {});
  };

  const onBeforeUnload = () => {
    const pos = video.currentTime || 0;
    const dur = video.duration || 0;
    if (dur > 0) {
      fetch('/api/progress', {
        method: 'POST',
        credentials: 'same-origin',
        keepalive: true,
        headers: {
          'Content-Type': 'application/json',
          'X-Requested-With': 'Eiga',
        },
        body: JSON.stringify({
          media_id: mediaID,
          position: pos,
          duration: dur,
          event: 'progress',
        }),
      }).catch(() => {});
    }
  };
  window.addEventListener('beforeunload', onBeforeUnload);

  const togglePlay = () => {
    if (video.paused) {
      video.play().catch(() => {});
    } else {
      video.pause();
    }
  };

  playBtn.addEventListener('click', togglePlay);
  video.addEventListener('click', togglePlay);

  video.addEventListener('play', () => {
    playBtn.textContent = 'Pause';
    if (!startedSent) {
      startedSent = true;
      reportProgress(true, 'start');
    }
    showControls();
  });

  video.addEventListener('pause', () => {
    playBtn.textContent = 'Play';
    reportProgress(true);
    showControls();
  });

  video.addEventListener('seeked', () => {
    reportProgress(true);
  });

  video.addEventListener('ended', () => {
    reportProgress(true);
    showControls();
  });

  video.addEventListener('timeupdate', () => {
    const cur = video.currentTime || 0;
    const dur = video.duration || 0;
    timeReadout.textContent = `${formatTime(cur)} / ${formatTime(dur)}`;
    if (dur > 0) {
      seekFill.style.width = `${Math.min(100, (cur / dur) * 100).toFixed(2)}%`;
      if (nextEpisode && !nextUpDismissed && cur >= 0.9 * dur) {
        nextUpCard.classList.remove('hidden');
      }
    }
    if (!video.paused) {
      reportProgress(false);
    }
  });

  seekWrap.addEventListener('mousemove', (e) => {
    const dur = video.duration || 0;
    if (dur <= 0) return;
    const rect = seekWrap.getBoundingClientRect();
    const ratio = Math.min(1, Math.max(0, (e.clientX - rect.left) / rect.width));
    seekPreview.textContent = formatTime(ratio * dur);
    seekPreview.style.left = `${(ratio * 100).toFixed(1)}%`;
  });

  seekWrap.addEventListener('click', (e) => {
    const dur = video.duration || 0;
    if (dur <= 0) return;
    const rect = seekWrap.getBoundingClientRect();
    const ratio = Math.min(1, Math.max(0, (e.clientX - rect.left) / rect.width));
    video.currentTime = ratio * dur;
  });

  muteBtn.addEventListener('click', () => {
    video.muted = !video.muted;
    muteBtn.textContent = video.muted ? 'Unmute' : 'Mute';
  });

  volSlider.addEventListener('input', () => {
    video.volume = Number(volSlider.value);
    video.muted = video.volume === 0;
    muteBtn.textContent = video.muted ? 'Unmute' : 'Mute';
  });

  subBtn.addEventListener('click', (e) => {
    e.stopPropagation();
    subMenu.classList.toggle('hidden');
  });

  fsBtn.addEventListener('click', () => {
    if (document.fullscreenElement) {
      document.exitFullscreen().catch(() => {});
    } else {
      shell.requestFullscreen().catch(() => {});
    }
  });

  backBtn.addEventListener('click', () => {
    reportProgress(true);
    if (mediaData && mediaData.type === 'episode' && mediaData.breadcrumbs && mediaData.breadcrumbs.length > 0) {
      ctx.router.navigate(`/media/${encodeURIComponent(mediaData.breadcrumbs[0].id)}`);
    } else {
      ctx.router.navigate(`/media/${encodeURIComponent(mediaID)}`);
    }
  });

  const onKeyDown = (e) => {
    if (e.target && (e.target.tagName === 'INPUT' || e.target.tagName === 'TEXTAREA')) return;
    switch (e.key) {
      case ' ':
      case 'k':
      case 'K':
        e.preventDefault();
        togglePlay();
        break;
      case 'ArrowLeft':
        e.preventDefault();
        video.currentTime = Math.max(0, (video.currentTime || 0) - 10);
        break;
      case 'ArrowRight':
        e.preventDefault();
        video.currentTime = Math.min(video.duration || 0, (video.currentTime || 0) + 10);
        break;
      case 'm':
      case 'M':
        video.muted = !video.muted;
        muteBtn.textContent = video.muted ? 'Unmute' : 'Mute';
        break;
      case 'f':
      case 'F':
        fsBtn.click();
        break;
    }
  };
  window.addEventListener('keydown', onKeyDown);

  const updateCastUI = () => {
    const castingEnabled = !ctx.config || ctx.config.casting_enabled !== false;
    if (castingEnabled && castController.isAvailable()) {
      castBtn.classList.remove('hidden');
    } else {
      castBtn.classList.add('hidden');
    }
    if (castController.isCasting()) {
      castBtn.classList.add('active');
      castBtn.textContent = 'Casting';
      castBanner.textContent = 'Casting to Chromecast';
      castBanner.classList.remove('hidden');
    } else {
      castBtn.classList.remove('active');
      castBtn.textContent = 'Cast';
      castBanner.classList.add('hidden');
    }
  };
  const unsubCast = castController.subscribe(updateCastUI);

  castBtn.addEventListener('click', async () => {
    if (castController.isCasting()) {
      castController.stopCasting();
      return;
    }
    if (!mediaData) return;
    try {
      video.pause();
      await castController.castMedia({
        media: mediaData,
        subtitles,
        startTime: video.currentTime || 0,
        config: ctx.config || {},
        onSync: (pos, dur) => reportProgress(false, 'progress', pos, dur),
      });
    } catch (err) {
      alert(err.message || 'Cast failed');
    }
  });

  // Register cleanup when navigating away from player
  ctx.router.setCleanup(() => {
    reportProgress(true);
    clearTimeout(idleTimer);
    window.removeEventListener('beforeunload', onBeforeUnload);
    window.removeEventListener('keydown', onKeyDown);
    unsubCast();
    container.classList.remove('player-fullscreen');
    if (navbar) navbar.classList.remove('hidden');
    video.pause();
    video.removeAttribute('src');
    video.load();
  });

  try {
    const [detail, subRes, nextRes] = await Promise.all([
      api.get(`/api/media/${encodeURIComponent(mediaID)}`),
      api.get(`/api/media/${encodeURIComponent(mediaID)}/subtitles`).catch(() => ({ subtitles: [] })),
      api.get(`/api/media/${encodeURIComponent(mediaID)}/next-episode`).catch(() => ({ next_episode: null })),
    ]);

    mediaData = detail;
    titleEl.textContent = detail.title;
    if (detail.type === 'episode') {
      subTitleEl.textContent = `S${String(detail.season_number || 0).padStart(2, '0')}E${String(detail.episode_number || 0).padStart(2, '0')}`;
    } else if (detail.year) {
      subTitleEl.textContent = String(detail.year);
    }

    if (ctx.config && ctx.config.download_enabled) {
      dlLink.classList.remove('hidden');
    }

    // Resume saved position on loadedmetadata
    if (detail.progress && !detail.progress.completed && detail.progress.position > 0) {
      const resumeAt = detail.progress.position;
      video.addEventListener(
        'loadedmetadata',
        () => {
          if (video.duration && resumeAt < video.duration - 2) {
            video.currentTime = resumeAt;
          }
        },
        { once: true },
      );
    }

    // Subtitles
    subtitles = subRes.subtitles || [];
    if (subtitles.length > 0) {
      subMenuWrap.classList.remove('hidden');
      const selectTrack = (targetIndex) => {
        for (let i = 0; i < video.textTracks.length; i++) {
          video.textTracks[i].mode = i === targetIndex ? 'showing' : 'disabled';
        }
        Array.from(subMenu.children).forEach((el, idx) => {
          el.classList.toggle('selected', idx - 1 === targetIndex);
        });
        subMenu.classList.add('hidden');
      };

      const offOpt = document.createElement('button');
      offOpt.className = 'subtitle-option selected';
      offOpt.textContent = 'Off';
      offOpt.addEventListener('click', () => selectTrack(-1));
      subMenu.appendChild(offOpt);

      subtitles.forEach((sub, idx) => {
        const track = document.createElement('track');
        track.kind = 'subtitles';
        track.srclang = sub.language || 'und';
        track.label = sub.label || sub.language || 'Subtitles';
        track.src = sub.url;
        video.appendChild(track);

        const opt = document.createElement('button');
        opt.className = 'subtitle-option';
        opt.textContent = track.label;
        opt.addEventListener('click', () => selectTrack(idx));
        subMenu.appendChild(opt);
      });
    }

    // Next Episode
    if (nextRes && nextRes.next_episode) {
      nextEpisode = nextRes.next_episode;
      const goNext = () => {
        reportProgress(true);
        ctx.router.navigate(`/player/${encodeURIComponent(nextEpisode.id)}`);
      };
      nextBtn.classList.remove('hidden');
      nextBtn.addEventListener('click', goNext);

      const upText = document.createElement('div');
      upText.innerHTML = `<div style="font-size:0.78rem;color:#94a3b8;">Up Next</div><div style="font-weight:600;"></div>`;
      upText.children[1].textContent = nextEpisode.title;
      const upPlay = document.createElement('button');
      upPlay.className = 'btn btn-sm btn-primary';
      upPlay.textContent = 'Play Next';
      upPlay.addEventListener('click', goNext);
      const upDismiss = document.createElement('button');
      upDismiss.className = 'btn btn-sm';
      upDismiss.textContent = '×';
      upDismiss.addEventListener('click', () => {
        nextUpDismissed = true;
        nextUpCard.classList.add('hidden');
      });
      nextUpCard.append(upText, upPlay, upDismiss);
    }

    // Plugin player buttons
    for (const btnDef of eiga.getPlayerButtons()) {
      const pBtn = document.createElement('button');
      pBtn.className = 'ctrl-btn';
      pBtn.title = btnDef.tooltip;
      pBtn.textContent = btnDef.icon;
      pBtn.addEventListener('click', () => {
        try {
          btnDef.onClick(mediaData);
        } catch (err) {
          console.warn(`Plugin button ${btnDef.id} error:`, err);
        }
      });
      rightCtrls.insertBefore(pBtn, fsBtn);
    }

    updateCastUI();
    video.play().catch(() => {});
  } catch (err) {
    titleEl.textContent = err.message || 'Failed to load media';
  }
}
