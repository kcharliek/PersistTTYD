const page = document.querySelector('#page');
const sessionList = document.querySelector('#sessionList');
const topbarTabs = document.querySelector('#topbarTabs');
const sidebarToggleButton = document.querySelector('#sidebarToggleButton');
const sidebarToggleIcon = document.querySelector('.topbar-toggle-icon');
const sidebarBackdrop = document.querySelector('#sidebarBackdrop');
const template = document.querySelector('#sessionTemplate');
const emptyState = document.querySelector('#emptyState');
const feedback = document.querySelector('#feedback');
const createForm = document.querySelector('#createSessionForm');
const sessionNameInput = document.querySelector('#sessionNameInput');
const createButton = document.querySelector('#createButton');
const settingsForm = document.querySelector('#settingsForm');
const sessionStartDirInput = document.querySelector('#sessionStartDirInput');
const saveSettingsButton = document.querySelector('#saveSettingsButton');
const viewSwitch = document.querySelector('#viewSwitch');
const terminalPanel = document.querySelector('#terminalPanel');
const terminalEmpty = document.querySelector('#terminalEmpty');
const terminalViewport = document.querySelector('#terminalViewport');
const terminalFrameStack = document.querySelector('#terminalFrameStack');

let isBusy = false;
let currentView = 'managed';
let currentSession = null;
let sidebarOpen = true;
let visibleSessions = [];
const frameCache = new Map();
const frameCacheOrder = [];
const maxCachedFrames = 3;

async function loadSettings() {
  try {
    const payload = await requestJSON('/api/settings');
    sessionStartDirInput.value = payload.sessionStartDir || '';
  } catch (error) {
    console.error(error);
    setFeedback('error', error.message);
  }
}

function renderTopbarTabs() {
  topbarTabs.innerHTML = '';

  if (!visibleSessions.length) {
    const emptyTab = document.createElement('span');
    emptyTab.className = 'topbar-tab is-empty';
    emptyTab.textContent = 'No sessions';
    topbarTabs.appendChild(emptyTab);
    return;
  }

  for (const session of visibleSessions) {
    const button = document.createElement('button');
    button.type = 'button';
    button.className = 'topbar-tab';
    button.dataset.sessionName = session.name;
    button.dataset.sessionUrl = session.connectUrl;
    button.setAttribute('role', 'tab');
    button.setAttribute('aria-selected', String(session.name === currentSession?.name));
    button.title = session.name;
    button.textContent = session.name;
    if (session.name === currentSession?.name) {
      button.classList.add('is-active');
    }
    topbarTabs.appendChild(button);
  }
}

function touchFrameCache(sessionName) {
  const index = frameCacheOrder.indexOf(sessionName);
  if (index >= 0) {
    frameCacheOrder.splice(index, 1);
  }
  frameCacheOrder.push(sessionName);
}

function removeFrameFromCache(sessionName) {
  const frame = frameCache.get(sessionName);
  if (frame) {
    frame.src = 'about:blank';
    frame.remove();
    frameCache.delete(sessionName);
  }
  const index = frameCacheOrder.indexOf(sessionName);
  if (index >= 0) {
    frameCacheOrder.splice(index, 1);
  }
}

function trimFrameCache() {
  while (frameCacheOrder.length > maxCachedFrames) {
    const evictSession = frameCacheOrder[0];
    if (evictSession === currentSession?.name) {
      frameCacheOrder.push(frameCacheOrder.shift());
      continue;
    }
    removeFrameFromCache(evictSession);
  }
}

function getOrCreateFrame(sessionName, sessionUrl) {
  let frame = frameCache.get(sessionName);
  if (!frame) {
    frame = document.createElement('iframe');
    frame.className = 'terminal-frame';
    frame.title = `tmux terminal ${sessionName}`;
    frame.dataset.sessionName = sessionName;
    frame.src = sessionUrl;
    terminalFrameStack.appendChild(frame);
    frameCache.set(sessionName, frame);
  } else if (frame.src !== new URL(sessionUrl, window.location.href).href) {
    frame.src = sessionUrl;
  }
  touchFrameCache(sessionName);
  trimFrameCache();
  return frame;
}

function showCachedFrame(sessionName, sessionUrl) {
  const activeFrame = getOrCreateFrame(sessionName, sessionUrl);
  for (const [name, frame] of frameCache.entries()) {
    frame.classList.toggle('is-active', name === sessionName);
  }
  return activeFrame;
}

function hideCachedFrames() {
  for (const frame of frameCache.values()) {
    frame.classList.remove('is-active');
  }
}

function updateNavigation() {
  renderTopbarTabs();
}

async function loadSessions() {
  try {
    const search = currentView === 'all' ? '?all=1' : '';
    const response = await fetch(`/api/sessions${search}`, { headers: { accept: 'application/json' } });
    const payload = await response.json();

    if (!response.ok) {
      throw new Error(payload.error || 'Failed to load sessions');
    }

    renderSessions(payload.sessions || [], payload.counts || { managed: 0, all: 0 });
  } catch (error) {
    console.error(error);
    sessionList.innerHTML = '';
    emptyState.hidden = false;
    emptyState.innerHTML = `
      <strong>Could not load sessions.</strong>
      <p>${error.message}</p>
    `;
  }
}

function renderSessions(sessions, counts) {
  sessionList.innerHTML = '';
  visibleSessions = sessions;

  if (!sessions.length) {
    emptyState.hidden = false;
    emptyState.innerHTML = currentView === 'managed'
      ? `
        <strong>No managed sessions.</strong>
        <p>Create one here, or switch to All.</p>
      `
      : `
        <strong>No tmux sessions found.</strong>
        <p>Create one here, or run <code>tmux new -s demo</code>.</p>
      `;
    updateNavigation();
    return;
  }

  emptyState.hidden = true;

  for (const session of sessions) {
    const fragment = template.content.cloneNode(true);
    fragment.querySelector('.session-name').textContent = session.name;
    fragment.querySelector('.session-source').textContent = session.managed ? 'Managed' : 'External';
    const badge = fragment.querySelector('.session-activity-badge');
    badge.textContent = activityBadgeLabel(session.activityStatus);
    badge.dataset.state = session.activityStatus || 'inactive';
    badge.hidden = !session.managed;
    badge.title = buildActivityTitle(session);
    fragment.querySelector('.session-meta').textContent = `${session.windowCount}w · ${session.attachedCount}a`;

    const openButton = fragment.querySelector('.open-button');
    openButton.dataset.sessionName = session.name;
    openButton.dataset.sessionUrl = session.connectUrl;

    const deleteButton = fragment.querySelector('.delete-button');
    deleteButton.dataset.sessionName = session.name;
    deleteButton.hidden = !session.managed;
    deleteButton.disabled = isBusy || !session.managed;

    sessionList.appendChild(fragment);
  }

  if (currentSession && !sessions.some((session) => session.name === currentSession.name)) {
    removeFrameFromCache(currentSession.name);
    closeTerminal();
    if (counts.all > 0 && currentView === 'managed') {
      setFeedback('error', 'The open session is not in the managed list anymore.');
    }
  }

  updateNavigation();
}

function activityBadgeLabel(status) {
  switch (status) {
    case 'active':
      return 'Live';
    default:
      return 'Idle';
  }
}

function buildActivityTitle(session) {
  if (!session.managed) {
    return '';
  }
  if (session.activityDetail === 'recent-activity') {
    return `Recent tmux activity was detected within the last 10 seconds.${session.lastVisualAt ? ` Last activity: ${session.lastVisualAt}` : ''}`;
  }
  return session.lastVisualAt
    ? `No recent tmux activity detected for at least 10 seconds. Last activity: ${session.lastVisualAt}`
    : 'No recent tmux activity detected.';
}

function setFeedback(kind, message) {
  if (!message) {
    feedback.hidden = true;
    feedback.textContent = '';
    feedback.dataset.kind = '';
    return;
  }

  feedback.hidden = false;
  feedback.dataset.kind = kind;
  feedback.textContent = message;
}

function setBusy(nextBusy) {
  isBusy = nextBusy;
  createButton.disabled = nextBusy;
  saveSettingsButton.disabled = nextBusy;
  sessionNameInput.disabled = nextBusy;
  sessionStartDirInput.disabled = nextBusy;
  sidebarToggleButton.disabled = nextBusy && !currentSession;

  for (const button of document.querySelectorAll('.delete-button')) {
    button.disabled = nextBusy || button.hidden;
  }

  updateNavigation();
}

async function requestJSON(url, options = {}) {
  const response = await fetch(url, {
    ...options,
    headers: {
      accept: 'application/json',
      ...(options.headers || {}),
    },
  });

  const payload = await response.json().catch(() => ({}));
  if (!response.ok) {
    throw new Error(payload.error || 'Request failed');
  }

  return payload;
}

function syncLayoutState() {
  const terminalActive = Boolean(currentSession);
  page.classList.toggle('sidebar-open', sidebarOpen);
  terminalPanel.classList.toggle('is-active', terminalActive);
  sidebarToggleButton.setAttribute('aria-label', sidebarOpen ? 'Hide sessions' : 'Show sessions');
  sidebarToggleButton.title = sidebarOpen ? 'Hide sessions' : 'Show sessions';
  sidebarToggleIcon.textContent = sidebarOpen ? '✕' : '☰';
  updateNavigation();
}

function openTerminal(sessionName, sessionUrl) {
  currentSession = { name: sessionName, url: sessionUrl };
  showCachedFrame(sessionName, sessionUrl);
  sidebarOpen = false;
  syncLayoutState();
}

function closeTerminal() {
  currentSession = null;
  hideCachedFrames();
  sidebarOpen = true;
  syncLayoutState();
}

function setView(nextView) {
  currentView = nextView;
  for (const button of viewSwitch.querySelectorAll('[data-view]')) {
    button.classList.toggle('is-active', button.dataset.view === nextView);
  }
}

function toggleSidebar() {
  const willOpen = !sidebarOpen;
  sidebarOpen = willOpen;
  syncLayoutState();
  if (willOpen && !isBusy) {
    void loadSessions();
  }
}

createForm.addEventListener('submit', async (event) => {
  event.preventDefault();
  if (isBusy) return;

  const name = sessionNameInput.value.trim();
  if (!name) {
    setFeedback('error', 'Enter a session name.');
    sessionNameInput.focus();
    return;
  }

  setBusy(true);
  setFeedback('', '');

  try {
    const payload = await requestJSON('/api/sessions', {
      method: 'POST',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ name }),
    });

    sessionNameInput.value = '';
    setView('managed');
    setFeedback('success', `Created session ${payload.name}.`);
    openTerminal(payload.name, payload.connectUrl);
    await loadSessions();
  } catch (error) {
    console.error(error);
    setFeedback('error', error.message);
  } finally {
    setBusy(false);
  }
});

settingsForm.addEventListener('submit', async (event) => {
  event.preventDefault();
  if (isBusy) return;

  setBusy(true);
  setFeedback('', '');

  try {
    const payload = await requestJSON('/api/settings', {
      method: 'PUT',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ sessionStartDir: sessionStartDirInput.value.trim() }),
    });

    sessionStartDirInput.value = payload.sessionStartDir || '';
    setFeedback('success', payload.sessionStartDir
      ? `New sessions will start in ${payload.sessionStartDir}.`
      : 'Cleared the default start path.');
  } catch (error) {
    console.error(error);
    setFeedback('error', error.message);
  } finally {
    setBusy(false);
  }
});

sessionList.addEventListener('click', async (event) => {
  const openButton = event.target.closest('.open-button');
  if (openButton) {
    openTerminal(openButton.dataset.sessionName, openButton.dataset.sessionUrl);
    return;
  }

  const deleteButton = event.target.closest('.delete-button');
  if (!deleteButton || isBusy) return;

  const { sessionName } = deleteButton.dataset;
  if (!sessionName) return;

  const confirmed = window.confirm(`Delete tmux session \"${sessionName}\"?`);
  if (!confirmed) return;

  setBusy(true);
  setFeedback('', '');

  try {
    await requestJSON(`/api/sessions/${encodeURIComponent(sessionName)}`, {
      method: 'DELETE',
      headers: { 'content-type': 'application/json' },
    });

    removeFrameFromCache(sessionName);
    if (currentSession?.name === sessionName) {
      closeTerminal();
    }
    setFeedback('success', `Deleted session ${sessionName}.`);
    await loadSessions();
  } catch (error) {
    console.error(error);
    setFeedback('error', error.message);
  } finally {
    setBusy(false);
  }
});

viewSwitch.addEventListener('click', (event) => {
  const button = event.target.closest('[data-view]');
  if (!button || isBusy) return;
  setView(button.dataset.view);
  void loadSessions();
});

sidebarToggleButton.addEventListener('click', () => {
  toggleSidebar();
});

sidebarBackdrop.addEventListener('click', () => {
  sidebarOpen = false;
  syncLayoutState();
});

setView('managed');
syncLayoutState();
void loadSettings();
void loadSessions();
setInterval(() => {
  if (!isBusy) {
    void loadSessions();
  }
}, 5000);


topbarTabs.addEventListener('click', (event) => {
  const button = event.target.closest('.topbar-tab[data-session-name]');
  if (!button || isBusy) return;
  openTerminal(button.dataset.sessionName, button.dataset.sessionUrl);
});
