import { api } from './api.js';

class CastController {
  constructor() {
    this.sdkReady = false;
    this.deviceAvailable = false;
    this.session = null;
    this.remotePlayer = null;
    this.remoteController = null;
    this.listeners = new Set();
    this.activeSyncCallback = null;
    this.lastSyncSent = 0;

    window.__onGCastApiAvailable = (isAvailable) => {
      if (isAvailable) {
        this.initSDK();
      }
    };

    if (window.cast && window.cast.framework) {
      this.initSDK();
    }
  }

  initSDK() {
    if (this.sdkReady || !window.cast || !window.cast.framework || !window.chrome || !window.chrome.cast) {
      return;
    }
    this.sdkReady = true;

    const ctx = cast.framework.CastContext.getInstance();
    ctx.setOptions({
      receiverApplicationId: chrome.cast.media.DEFAULT_MEDIA_RECEIVER_APP_ID,
      autoJoinPolicy: chrome.cast.AutoJoinPolicy.ORIGIN_SCOPED,
    });

    ctx.addEventListener(cast.framework.CastContextEventType.CAST_STATE_CHANGED, (evt) => {
      this.deviceAvailable = evt.castState !== cast.framework.CastState.NO_DEVICES_AVAILABLE;
      this.notify();
    });

    ctx.addEventListener(cast.framework.CastContextEventType.SESSION_STATE_CHANGED, (evt) => {
      const state = evt.sessionState;
      if (
        state === cast.framework.SessionState.SESSION_STARTED ||
        state === cast.framework.SessionState.SESSION_RESUMED
      ) {
        this.session = ctx.getCurrentSession();
      } else if (state === cast.framework.SessionState.SESSION_ENDED) {
        this.session = null;
      }
      this.notify();
    });

    this.remotePlayer = new cast.framework.RemotePlayer();
    this.remoteController = new cast.framework.RemotePlayerController(this.remotePlayer);

    this.remoteController.addEventListener(
      cast.framework.RemotePlayerEventType.CURRENT_TIME_CHANGED,
      () => this.syncRemoteProgress(false),
    );
    this.remoteController.addEventListener(
      cast.framework.RemotePlayerEventType.IS_PAUSED_CHANGED,
      () => this.syncRemoteProgress(true),
    );

    const state = ctx.getCastState();
    this.deviceAvailable = state !== cast.framework.CastState.NO_DEVICES_AVAILABLE;
    this.notify();
  }

  subscribe(fn) {
    this.listeners.add(fn);
    return () => this.listeners.delete(fn);
  }

  notify() {
    for (const fn of this.listeners) {
      try {
        fn({ available: this.deviceAvailable, casting: this.isCasting() });
      } catch (_) {}
    }
  }

  isAvailable() {
    return this.sdkReady && this.deviceAvailable;
  }

  isCasting() {
    return Boolean(this.session);
  }

  syncRemoteProgress(force) {
    if (!this.activeSyncCallback || !this.remotePlayer) return;
    const now = Date.now();
    if (!force && now - this.lastSyncSent < 10000) return;
    this.lastSyncSent = now;
    this.activeSyncCallback(
      this.remotePlayer.currentTime || 0,
      this.remotePlayer.duration || 0,
      Boolean(this.remotePlayer.isPaused),
    );
  }

  buildBaseURL(config) {
    if (config && config.public_url) {
      return config.public_url.replace(/\/+$/, '');
    }
    const port = window.location.port ? `:${window.location.port}` : '';
    return `${window.location.protocol}//${window.location.hostname}${port}`;
  }

  async castMedia({ media, subtitles = [], startTime = 0, config = {}, onSync }) {
    if (!this.sdkReady) {
      throw new Error('Google Cast SDK not ready');
    }

    const baseURL = this.buildBaseURL(config);
    if (!config.public_url && (window.location.hostname === 'localhost' || window.location.hostname === '127.0.0.1')) {
      throw new Error('Cannot cast from localhost; open Eiga via your LAN IP or set server.public_url in config.toml');
    }

    const ctx = cast.framework.CastContext.getInstance();
    if (!this.session) {
      await ctx.requestSession();
      this.session = ctx.getCurrentSession();
    }

    const tokRes = await api.get(`/api/media/${encodeURIComponent(media.id)}/stream-token`);
    const token = tokRes.token;
    const streamURL = `${baseURL}/media/${encodeURIComponent(media.id)}?token=${encodeURIComponent(token)}&remux=true`;

    const mediaInfo = new chrome.cast.media.MediaInfo(streamURL, 'video/mp4');
    mediaInfo.streamType = chrome.cast.media.StreamType.BUFFERED;

    const meta = new chrome.cast.media.GenericMediaMetadata();
    meta.title = media.title;
    if (media.artwork_url) {
      meta.images = [new chrome.cast.Image(`${baseURL}${media.artwork_url}`)];
    }
    mediaInfo.metadata = meta;

    if (subtitles.length > 0) {
      mediaInfo.tracks = subtitles.map((sub, idx) => {
        const track = new chrome.cast.media.Track(idx + 1, chrome.cast.media.TrackType.TEXT);
        track.trackContentId = `${baseURL}${sub.url}?token=${encodeURIComponent(token)}`;
        track.trackContentType = 'text/vtt';
        track.subtype = chrome.cast.media.TextTrackType.SUBTITLES;
        track.name = sub.label || sub.language;
        track.language = sub.language || 'en';
        return track;
      });
    }

    const req = new chrome.cast.media.LoadRequest(mediaInfo);
    req.currentTime = startTime || 0;
    req.autoplay = true;

    this.activeSyncCallback = onSync || null;
    await this.session.loadMedia(req);
    this.notify();
  }

  stopCasting() {
    if (this.session) {
      this.session.endSession(true);
      this.session = null;
      this.activeSyncCallback = null;
      this.notify();
    }
  }
}

export const castController = new CastController();
window.eigaCast = castController;
