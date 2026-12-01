import { api } from '../api.js';
import { formatTime } from '../ui.js';

export function renderAuthView(container, mode, onSuccess) {
  container.innerHTML = '';

  const card = document.createElement('div');
  card.className = 'auth-container';

  const h1 = document.createElement('h1');
  const subtitle = document.createElement('p');
  subtitle.className = 'auth-subtitle';

  if (mode === 'setup') {
    h1.textContent = 'Welcome to Eiga';
    subtitle.textContent = 'Create the initial administrator account to get started.';
  } else if (mode === 'register') {
    h1.textContent = 'Create Account';
    subtitle.textContent = 'Register a new user profile for personal watch history.';
  } else {
    h1.textContent = 'Sign In';
    subtitle.textContent = 'Your media. Your space.';
  }

  const errBox = document.createElement('div');
  errBox.className = 'error-banner hidden';

  const form = document.createElement('form');

  const userGroup = document.createElement('div');
  userGroup.className = 'form-group';
  const userLabel = document.createElement('label');
  userLabel.textContent = 'Username';
  const userInput = document.createElement('input');
  userInput.className = 'input';
  userInput.type = 'text';
  userInput.required = true;
  userInput.autocomplete = 'username';
  userGroup.append(userLabel, userInput);

  const passGroup = document.createElement('div');
  passGroup.className = 'form-group';
  const passLabel = document.createElement('label');
  passLabel.textContent = 'Password';
  const passInput = document.createElement('input');
  passInput.className = 'input';
  passInput.type = 'password';
  passInput.required = true;
  passInput.autocomplete = mode === 'login' ? 'current-password' : 'new-password';
  passGroup.append(passLabel, passInput);

  const submitBtn = document.createElement('button');
  submitBtn.className = 'btn btn-primary';
  submitBtn.type = 'submit';
  submitBtn.style.width = '100%';
  submitBtn.textContent = mode === 'setup' ? 'Create Admin Account' : mode === 'register' ? 'Register' : 'Sign In';

  form.append(userGroup, passGroup, submitBtn);

  form.addEventListener('submit', async (e) => {
    e.preventDefault();
    errBox.classList.add('hidden');
    submitBtn.disabled = true;

    const endpoint =
      mode === 'setup'
        ? '/api/auth/setup'
        : mode === 'register'
          ? '/api/auth/register'
          : '/api/auth/login';

    try {
      const res = await api.post(endpoint, {
        username: userInput.value.trim(),
        password: passInput.value,
      });
      await onSuccess(res.user);
    } catch (err) {
      errBox.textContent = err.message || 'Authentication failed';
      errBox.classList.remove('hidden');
      submitBtn.disabled = false;
    }
  });

  card.append(h1, subtitle, errBox, form);

  if (mode === 'login' || mode === 'register') {
    const toggle = document.createElement('div');
    toggle.style.marginTop = '16px';
    toggle.style.fontSize = '0.88rem';
    toggle.style.color = 'var(--text-secondary)';
    toggle.style.textAlign = 'center';

    const link = document.createElement('a');
    link.href = mode === 'login' ? '#/register' : '#/login';
    link.style.color = 'var(--text-primary)';
    link.style.textDecoration = 'underline';
    link.textContent = mode === 'login' ? 'Create an account' : 'Already have an account? Sign in';

    toggle.appendChild(link);
    card.appendChild(toggle);
  }

  container.appendChild(card);
  userInput.focus();
}

export async function renderProfileView(container, ctx) {
  container.innerHTML = '';

  const section = document.createElement('section');
  section.className = 'section';

  const header = document.createElement('div');
  header.className = 'section-header';

  const title = document.createElement('h1');
  title.className = 'section-title';
  title.textContent = `Account — ${ctx.user.username}`;

  const actions = document.createElement('div');
  actions.style.display = 'flex';
  actions.style.gap = '10px';

  const scanAllBtn = document.createElement('button');
  scanAllBtn.className = 'btn btn-sm';
  scanAllBtn.textContent = 'Rescan All Libraries';
  scanAllBtn.addEventListener('click', async () => {
    scanAllBtn.disabled = true;
    scanAllBtn.textContent = 'Scanning...';
    for (const lib of ctx.libraries) {
      try {
        await api.post(`/api/libraries/${encodeURIComponent(lib.id)}/scan`, {});
      } catch (_) {}
    }
    await ctx.refreshLibraries();
    scanAllBtn.textContent = 'Scan Complete';
    setTimeout(() => {
      scanAllBtn.disabled = false;
      scanAllBtn.textContent = 'Rescan All Libraries';
    }, 1500);
  });

  const logoutBtn = document.createElement('button');
  logoutBtn.className = 'btn btn-sm btn-primary';
  logoutBtn.textContent = 'Sign Out';
  logoutBtn.addEventListener('click', async () => {
    await ctx.logout();
  });

  actions.append(scanAllBtn, logoutBtn);
  header.append(title, actions);

  const meta = document.createElement('p');
  meta.style.color = 'var(--text-secondary)';
  meta.style.marginBottom = '24px';
  meta.textContent = ctx.user.is_admin ? 'Role: Administrator' : 'Role: Standard User';

  const historyTitle = document.createElement('h2');
  historyTitle.className = 'section-title';
  historyTitle.style.marginBottom = '14px';
  historyTitle.textContent = 'Watch History';

  const historyList = document.createElement('div');
  historyList.className = 'episode-list';
  historyList.textContent = 'Loading history...';

  section.append(header, meta, historyTitle, historyList);
  container.appendChild(section);

  try {
    const res = await api.get('/api/history');
    const items = res.items || [];
    historyList.innerHTML = '';

    if (items.length === 0) {
      const empty = document.createElement('div');
      empty.className = 'empty-state';
      empty.textContent = 'No watch history yet.';
      historyList.appendChild(empty);
      return;
    }

    for (const entry of items) {
      const row = document.createElement('div');
      row.className = 'episode-row';

      const info = document.createElement('div');
      info.className = 'episode-info';
      const t = document.createElement('div');
      t.className = 'episode-title';
      t.textContent = entry.media.title;
      const sub = document.createElement('div');
      sub.className = 'episode-sub';
      sub.textContent = entry.completed
        ? 'Completed'
        : `Stopped at ${formatTime(entry.position)}${entry.duration ? ' / ' + formatTime(entry.duration) : ''}`;
      info.append(t, sub);

      const playBtn = document.createElement('a');
      playBtn.className = 'btn btn-sm';
      playBtn.href = `#/player/${encodeURIComponent(entry.media.id)}`;
      playBtn.textContent = entry.completed ? 'Replay' : 'Resume';

      row.append(info, playBtn);
      historyList.appendChild(row);
    }
  } catch (err) {
    historyList.innerHTML = '';
    const errDiv = document.createElement('div');
    errDiv.className = 'error-banner';
    errDiv.textContent = err.message || 'Failed to load history';
    historyList.appendChild(errDiv);
  }
}
