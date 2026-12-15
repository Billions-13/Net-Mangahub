(() => {
  'use strict';

  const STATUSES = ['plan-to-read', 'reading', 'completed'];
  const ROOM_RE = /^[a-z0-9][a-z0-9_-]{0,63}$/;
  const $ = (selector, root = document) => root.querySelector(selector);

  const state = {
    token: null, username: null,
    catalog: new Map(), results: [], entries: [],
    es: null, ws: null, room: '', wantRoom: '',
    alerts: [], unread: 0, view: 'login', busy: false,
  };

  // ---------- helpers ----------
  function remember(key, value) {
    try { value == null ? sessionStorage.removeItem(key) : sessionStorage.setItem(key, value); } catch { /* storage may be blocked */ }
  }
  function recall(key) {
    try { return sessionStorage.getItem(key); } catch { return null; }
  }

  // Builds DOM with textContent only, so server data can never inject markup.
  function el(tag, props = {}, ...kids) {
    const node = document.createElement(tag);
    for (const [key, value] of Object.entries(props)) {
      if (value == null || value === false) continue;
      if (key === 'class') node.className = value;
      else if (key === 'text') node.textContent = value;
      else if (key.startsWith('on')) node.addEventListener(key.slice(2), value);
      else node.setAttribute(key, value === true ? '' : value);
    }
    for (const kid of kids.flat()) {
      if (kid == null) continue;
      node.append(kid.nodeType ? kid : document.createTextNode(String(kid)));
    }
    return node;
  }

  function toast(text, kind = '') {
    const node = el('div', { class: 'toast ' + kind, text });
    $('#toasts').append(node);
    setTimeout(() => node.remove(), 4500);
  }

  const COVER_IDS = new Set(["one-piece","naruto","bleach","dragon-ball","death-note","demon-slayer","jujutsu-kaisen","my-hero-academia","haikyu","the-promised-neverland","dr-stone","assassination-classroom","chainsaw-man","spy-x-family","sakamoto-days","black-clover","one-punch-man","kaiju-no-8","kaguya-sama","golden-kamuy","mashle","hells-paradise","food-wars","yu-yu-hakusho","blue-flag","undead-unluck","attack-on-titan","fairy-tail","a-silent-voice","your-lie-in-april","fire-force","vinland-saga","blue-lock","kurokos-basketball","slam-dunk"]);
  function cover(manga, className) {
    const node = el('div', { class: className, 'aria-hidden': 'true' });
    const id = manga && manga.id;
    const image = el('img', { src: '/covers/' + (COVER_IDS.has(id) ? id : 'default') + '.svg',
      alt: '', loading: 'lazy', decoding: 'async' });
    image.addEventListener('error', () => {
      if (!image.src.endsWith('/covers/default.svg')) image.src = '/covers/default.svg';
    }, { once: true });
    node.append(image);
    return node;
  }
  const titleOf = id => (state.catalog.get(id) || {}).title || id;
  const clockTime = stamp => {
    const t = new Date(stamp);
    return isNaN(t) ? '' : t.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
  };

  // ---------- API ----------
  class ApiError extends Error {
    constructor(status, message) { super(message); this.status = status; }
  }

  async function api(path, { method = 'GET', body, auth = true } = {}) {
    const headers = {};
    if (body !== undefined) headers['Content-Type'] = 'application/json';
    if (auth && state.token) headers.Authorization = 'Bearer ' + state.token;
    let res;
    try {
      res = await fetch(path, { method, headers, body: body === undefined ? undefined : JSON.stringify(body) });
    } catch {
      throw new ApiError(0, 'Cannot reach the server.');
    }
    let data = null;
    try { data = await res.json(); } catch { /* empty body */ }
    if (!res.ok) {
      if (res.status === 401 && auth && state.token) logout('Session expired. Please log in again.');
      throw new ApiError(res.status, (data && data.error) || res.statusText || 'Request failed');
    }
    return data;
  }

  // ---------- views ----------
  function show(view) {
    state.view = view;
    document.querySelectorAll('.view').forEach(v => v.classList.toggle('active', v.id === 'view-' + view));
    document.querySelectorAll('.tab').forEach(t => t.classList.toggle('active', t.dataset.view === view));
    if (view === 'library') reloadLibrary();
    if (view === 'alerts') { state.unread = 0; renderBadge(); }
    if (view === 'chat') $(state.room ? '#chat-text' : '#room-name').focus();
  }
  document.querySelectorAll('.tab').forEach(t => t.addEventListener('click', () => show(t.dataset.view)));

  function setPill(name, tone, label) {
    const pill = $('#pill-' + name);
    pill.className = 'pill ' + tone;
    pill.title = label;
  }
  const tone = s => /^(connected|subscribed)$/.test(s) ? 'on' : /^(connecting|subscribing|off)$/.test(s) ? 'wait' : 'off';

  $('#brand-home').addEventListener('click', () => {
    if (state.token) {
        show('browse');
        $('#search-q').value = '';
        $('#genre-filter').value = '';
        $('#status-filter').value = '';
        loadCatalog('');
    } else {
        show('login');
        setAuthMode(false);
    }
    window.scrollTo({ top: 0, behavior: 'smooth' });
});
  // ---------- login ----------
  function loginError(text) { $('#login-error').textContent = text || ''; }
  function setAuthMode(register) {
    $('#login-form').hidden = register;
    $('#register-form').hidden = !register;
    loginError('');
    $('#register-error').textContent = '';
    $('#auth-notice').textContent = '';
    for (const id of ['login-pass', 'register-pass', 'register-confirm']) {
      const input = $('#' + id);
      input.value = '';
      input.type = 'password';
      const toggle = document.querySelector('[data-password="' + id + '"]');
      toggle.textContent = 'Show';
      toggle.setAttribute('aria-label', 'Show password');
      toggle.setAttribute('aria-pressed', 'false');
    }
    $(register ? '#register-user' : '#login-user').focus();
  }
  document.querySelectorAll('[data-password]').forEach(button => {
    button.addEventListener('click', () => {
      const field = $('#' + button.dataset.password);
      const visible = field.type === 'password';
      field.type = visible ? 'text' : 'password';
      button.textContent = visible ? 'Hide' : 'Show';
      button.setAttribute('aria-label', visible ? 'Hide password' : 'Show password');
      button.setAttribute('aria-pressed', String(visible));
    });
  });
  $('#btn-register').addEventListener('click', () => { if (!state.busy) setAuthMode(true); });
  $('#back-login').addEventListener('click', () => { if (!state.busy) setAuthMode(false); });
  function validCredentials(username, password) {
    const bytes = new TextEncoder().encode(password).length;
    return /^[A-Za-z0-9_]{3,32}$/.test(username) && bytes >= 8 && bytes <= 72;
  }
  async function authenticate(register) {
    if (state.busy) return;
    const username = $(register ? '#register-user' : '#login-user').value.trim();
    const password = $(register ? '#register-pass' : '#login-pass').value;
    const error = register ? $('#register-error') : $('#login-error');
    const submit = register ? $('#register-submit') : $('#btn-login');
    error.textContent = '';
    $('#auth-notice').textContent = '';
    if (!validCredentials(username, password)) {
      error.textContent = 'Use 3–32 letters, numbers or underscores; password must be 8–72 bytes.';
      return;
    }
    if (register && password !== $('#register-confirm').value) {
      error.textContent = 'Passwords do not match.';
      return;
    }
    state.busy = true;
    submit.disabled = true;
    try {
      if (register) {
        await api('/api/auth/register', { method: 'POST', body: { username, password }, auth: false });
        $('#register-form').reset();
        setAuthMode(false);
        $('#login-user').value = username;
        $('#auth-notice').textContent = 'Account created. Sign in with your new password.';
        $('#login-pass').focus();
      } else {
        const data = await api('/api/auth/login', { method: 'POST', body: { username, password }, auth: false });
        $('#login-pass').value = '';
        startSession(username, data.access_token);
      }
    } catch (err) {
      error.textContent = err.message;
    } finally {
      state.busy = false;
      submit.disabled = false;
    }
  }
  $('#login-form').addEventListener('submit', e => { e.preventDefault(); authenticate(false); });
  $('#register-form').addEventListener('submit', e => { e.preventDefault(); authenticate(true); });
  $('#logout').addEventListener('click', () => logout('Logged out.'));

  function startSession(username, token) {
    state.token = token; state.username = username;
    remember('mh.token', token); remember('mh.user', username);
    $('#nav').hidden = $('#status').hidden = $('#user').hidden = false;
    $('#user-name').textContent = username;
    loadCatalog('');
    connectEvents();
    show('browse');
    toast('Welcome, ' + username + '.', 'ok');
  }

  function logout(reason) {
    if (state.es) state.es.close();
    if (state.ws) { const ws = state.ws; state.ws = null; ws.close(); }
    Object.assign(state, { token: null, username: null, es: null, room: '', wantRoom: '', alerts: [], unread: 0 });
    state.catalog = new Map(); state.results = []; state.entries = [];
    remember('mh.token', null); remember('mh.user', null);
    $('#nav').hidden = $('#status').hidden = $('#user').hidden = true;
    for (const id of ['#grid', '#library-body', '#alert-list']) $(id).replaceChildren();
    $('#alert-list').append(el('li', { class: 'muted', text: 'No chapter alerts yet.' }));
    $('#chat-log').replaceChildren(el('p', { class: 'muted', text: 'Join a room to start talking.' }));
    $('#library-table').hidden = true;
    setChatEnabled(false);
    renderBadge();
    $('#login-user').value = '';
    $('#search-q').value = '';
    $('#genre-filter').value = $('#status-filter').value = '';
    show('login');
    setAuthMode(false);
    loginError(reason || '');
    $('#login-user').focus();
  }

  // ---------- browse ----------
  let searchRequest = 0;
  $('#search-form').addEventListener('submit', e => { e.preventDefault(); loadCatalog($('#search-q').value.trim()); });
  $('#genre-filter').addEventListener('change', renderGrid);
  $('#status-filter').addEventListener('change', renderGrid);
  $('#hero-explore').addEventListener('click', () => {
    $('#catalog-heading').scrollIntoView({ behavior: 'auto', block: 'start' });
    $('#search-q').focus({ preventScroll: true });
  });
  $('#reset-filters').addEventListener('click', () => {
    $('#search-q').value = $('#genre-filter').value = $('#status-filter').value = '';
    loadCatalog('');
  });

  async function loadCatalog(query) {
    const request = ++searchRequest;
    const token = state.token;
    $('#browse-loading').hidden = false;
    $('#browse-empty').hidden = true;
    try {
      const data = await api('/api/manga?q=' + encodeURIComponent(query));
      if (request !== searchRequest || state.token !== token) return;
      state.results = data.manga || [];
      for (const m of state.results) state.catalog.set(m.id, m);
      const filter = $('#genre-filter');
      const keep = filter.value;
      const genres = [...new Set([...state.catalog.values()].flatMap(m => m.genres || []))].sort();
      filter.replaceChildren(el('option', { value: '', text: 'All genres' }),
        ...genres.map(g => el('option', { value: g, text: g })));
      filter.value = genres.includes(keep) ? keep : '';
      renderGrid();
      renderReleaseOptions();
      renderLibrary();
    } catch (err) {
      if (request !== searchRequest || state.token !== token) return;
      state.results = [];
      renderGrid();
      toast(err.message, 'bad');
    } finally {
      if (request === searchRequest) $('#browse-loading').hidden = true;
    }
  }

  function renderGrid() {
    const genre = $('#genre-filter').value, status = $('#status-filter').value;
    const visible = state.results.filter(m => (!genre || (m.genres || []).includes(genre)) &&
      (!status || m.status === status));
    $('#result-count').textContent = visible.length + (visible.length === 1 ? ' title' : ' titles');
    $('#browse-empty').hidden = visible.length > 0;
    $('#grid').replaceChildren(...visible.map(m =>
      el('button', { class: 'manga', type: 'button', onclick: () => openDetail(m.id),
        'aria-label': 'View details for ' + m.title },
        el('div', { class: 'cover-wrap' }, cover(m, 'cover'),
          el('span', { class: 'manga-status ' + (m.status === 'ongoing' ? 'ongoing' : 'finished'), text: m.status }),
          el('span', { class: 'cover-action', text: 'View details →' })),
        el('div', { class: 'meta' },
          el('span', { class: 'title', text: m.title }),
          el('span', { class: 'sub', text: m.author }),
          el('span', { class: 'chapter-count', text: m.total_chapters + ' chapters' }),
          el('span', {}, (m.genres || []).slice(0, 3).map(g => el('span', { class: 'tag', text: g })))))));
  }

  async function openDetail(id) {
    let manga;
    try { manga = (await api('/api/manga/' + encodeURIComponent(id))).manga; }
    catch (err) { toast(err.message, 'bad'); return; }
    state.catalog.set(manga.id, manga);

    const inLibrary = state.entries.some(e => e.manga_id === manga.id);
    const status = el('select', { 'aria-label': 'Reading status' },
      STATUSES.map(s => el('option', { value: s, text: s, selected: s === 'reading' })));
    const add = el('button', { class: 'primary', type: 'button', disabled: inLibrary,
      text: inLibrary ? 'In your library' : 'Add to library',
      onclick: async () => {
        add.disabled = true;
        try {
          await api('/api/library', { method: 'POST', body: { manga_id: manga.id, status: status.value } });
          add.textContent = 'Added';
          toast('Added to your library.', 'ok');
          reloadLibrary();
        } catch (err) { add.disabled = false; toast(err.message, 'bad'); }
      } });
    const discuss = el('button', { type: 'button', text: 'Discuss', onclick: () => {
      $('#detail').close();
      $('#room-name').value = manga.id.toLowerCase().replace(/[^a-z0-9_-]/g, '-').slice(0, 64);
      show('chat');
      joinRoom();
    } });

    $('#detail-body').replaceChildren(
      cover(manga, 'detail-cover'),
      el('p', { class: 'eyebrow', text: 'MANGA PROFILE' }),
      el('h2', { id: 'detail-title', text: manga.title }),
      el('div', {}, (manga.genres || []).map(g => el('span', { class: 'tag', text: g }))),
      el('dl', { class: 'facts' },
        el('dt', { text: 'Author' }), el('dd', { text: manga.author }),
        el('dt', { text: 'Status' }), el('dd', { text: manga.status }),
        el('dt', { text: 'Chapters' }), el('dd', { text: String(manga.total_chapters) })),
      el('p', { class: 'description', text: manga.description }),
      el('p', { class: 'muted tracker-note', text: 'Track your reading here. MangaHub does not host chapter pages.' }),
      el('div', { class: 'row' }, status, add, discuss));
    $('#detail').showModal();
  }

  // ---------- library ----------
  $('#reload-library').addEventListener('click', reloadLibrary);

  // A slow response must not overwrite a newer version learned through sync.
  function mergeEntries(old, fresh) {
    const known = new Map(old.map(e => [e.manga_id, e]));
    return fresh.map(e => {
      const prev = known.get(e.manga_id);
      return prev && prev.version > e.version ? prev : e;
    });
  }

  async function reloadLibrary() {
    if (!state.token) return;
    const token = state.token;
    try {
      const data = await api('/api/library');
      if (state.token !== token) return; // logged out meanwhile
      state.entries = mergeEntries(state.entries, data.library || []);
      renderLibrary();
    } catch (err) {
      if (err.status !== 401) toast('Library: ' + err.message, 'bad');
    }
  }

  function renderLibrary(flashId) {
    const body = $('#library-body');
    $('#library-empty').hidden = state.entries.length > 0;
    $('#library-table').hidden = state.entries.length === 0;
    body.replaceChildren(...state.entries.map(entry => libraryRow(entry, entry.manga_id === flashId)));
  }

  function libraryRow(entry, flash) {
    const manga = state.catalog.get(entry.manga_id);
    const total = manga ? manga.total_chapters : null;
    const status = el('select', { 'aria-label': 'Status' },
      STATUSES.map(s => el('option', { value: s, text: s, selected: s === entry.status })));
    const chapter = el('input', { type: 'number', min: '0', max: total == null ? null : String(total),
      value: String(entry.current_chapter), 'aria-label': 'Current chapter' });
    const save = el('button', { type: 'button', class: 'primary', text: 'Save', onclick: async () => {
      const n = Number(chapter.value);
      if (!Number.isInteger(n) || n < 0) { toast('Chapter must be a whole number.', 'bad'); return; }
      save.disabled = true;
      try {
        const data = await api('/api/library/' + encodeURIComponent(entry.manga_id) + '/progress', {
          method: 'PUT', body: { current_chapter: n, status: status.value, version: entry.version } });
        const i = state.entries.findIndex(e => e.manga_id === entry.manga_id);
        if (i >= 0 && data.entry.version >= state.entries[i].version) state.entries[i] = data.entry;
        renderLibrary(entry.manga_id);
        toast('Progress saved.', 'ok');
      } catch (err) {
        save.disabled = false;
        toast(err.status === 409 ? 'Changed elsewhere. Reloaded the latest version.' : err.message, 'bad');
        if (err.status === 409) reloadLibrary();
      }
    } });

    const percent = total ? Math.min(100, Math.round(entry.current_chapter / total * 100)) : 0;
    const bar = el('div', { class: 'bar', role: 'img', 'aria-label': percent + ' percent read' }, el('span'));
    bar.firstChild.style.width = percent + '%';
    return el('tr', { class: flash ? 'flash' : '' },
      el('td', {}, el('div', { class: 'library-title' }, cover(manga || { id: entry.manga_id }, 'mini-cover'), el('strong', { text: titleOf(entry.manga_id) }))),
      el('td', {}, status),
      el('td', {}, bar, el('small', { class: 'muted', text: `${entry.current_chapter} / ${total ?? '?'}` })),
      el('td', {}, el('div', { class: 'inline' }, chapter)),
      el('td', {}, save));
  }

  // ---------- live events (TCP progress + UDP alerts, via Server-Sent Events) ----------
  function connectEvents() {
    if (state.es) state.es.close();
    setPill('sync', 'wait', 'connecting'); setPill('udp', 'wait', 'connecting');
    const es = new EventSource('/events?token=' + encodeURIComponent(state.token));
    state.es = es;
    const data = e => { try { return JSON.parse(e.data); } catch { return {}; } };

    es.addEventListener('tcp', e => {
      const s = data(e).state || '';
      setPill('sync', tone(s), s);
      if (s === 'connected') reloadLibrary(); // the server does not store missed events
      if (s === 'authentication failed') logout('Session expired. Please log in again.');
    });
    es.addEventListener('udp', e => {
      const s = data(e).state || '';
      setPill('udp', tone(s), s);
      $('#alerts-state').textContent = 'Alerts: ' + s;
    });
    es.addEventListener('progress', e => applyProgress(data(e)));
    es.addEventListener('chapter', e => onChapter(data(e)));
    es.onerror = () => {
      if (state.es !== es) return;
      setPill('sync', 'off', 'reconnecting'); setPill('udp', 'off', 'reconnecting');
    };
  }

  function applyProgress(ev) {
    const entry = state.entries.find(e => e.manga_id === ev.manga_id);
    if (entry && ev.version <= entry.version) return; // duplicate, or the echo of our own save
    if (entry) {
      entry.current_chapter = ev.chapter; entry.version = ev.version;
      renderLibrary(ev.manga_id);
      toast(`Synced: ${titleOf(ev.manga_id)} is now at chapter ${ev.chapter}.`, 'ok');
    }
    reloadLibrary(); // the event has no status field, and the row may be new
  }

  function renderBadge() {
    const badge = $('#alert-badge');
    badge.hidden = state.unread === 0;
    badge.textContent = String(state.unread);
  }

  function onChapter(ev) {
    const manga = state.catalog.get(ev.manga_id);
    if (manga) {
      manga.total_chapters = ev.total_chapters;
      const i = state.results.findIndex(m => m.id === ev.manga_id);
      if (i >= 0) state.results[i].total_chapters = ev.total_chapters;
      renderGrid(); renderLibrary();
    }
    state.alerts.unshift(ev);
    state.alerts.length = Math.min(state.alerts.length, 100);
    $('#alert-list').replaceChildren(...state.alerts.map(a =>
      el('li', {}, el('strong', { text: a.title }), ` now has ${a.total_chapters} chapters `,
        el('small', { class: 'muted', text: clockTime(a.released_at) }))));
    if (state.view !== 'alerts') { state.unread += 1; renderBadge(); }
    toast(`New chapter: ${ev.title} (${ev.total_chapters})`);
  }

  // ---------- discussion (WebSocket) ----------
  function setChatEnabled(on) {
    $('#chat-text').disabled = $('#chat-send').disabled = !on;
  }

  function chatLine(kind, ...parts) {
    const log = $('#chat-log');
    if (log.firstElementChild && log.firstElementChild.tagName === 'P') log.replaceChildren();
    log.append(el('div', { class: 'msg ' + kind }, ...parts));
    while (log.children.length > 500) log.firstChild.remove();
    log.scrollTop = log.scrollHeight;
  }

  $('#room-form').addEventListener('submit', e => { e.preventDefault(); joinRoom(); });

  function joinRoom() {
    const room = $('#room-name').value.trim().toLowerCase();
    if (!ROOM_RE.test(room)) { toast("Room names use a-z, 0-9, '-' and '_' (max 64).", 'bad'); return; }
    state.wantRoom = room;
    const ws = state.ws;
    if (ws && ws.readyState === WebSocket.OPEN) { ws.send(JSON.stringify({ type: 'join', room })); return; }
    if (ws && ws.readyState === WebSocket.CONNECTING) return;

    setPill('chat', 'wait', 'connecting');
    const scheme = location.protocol === 'https:' ? 'wss:' : 'ws:';
    const socket = new WebSocket(`${scheme}//${location.host}/ws?token=${encodeURIComponent(state.token)}`);
    state.ws = socket;
    socket.onopen = () => {
      setPill('chat', 'on', 'connected');
      socket.send(JSON.stringify({ type: 'join', room: state.wantRoom }));
    };
    socket.onmessage = e => { try { onChat(JSON.parse(e.data)); } catch { /* ignore malformed frame */ } };
    socket.onclose = () => {
      if (state.ws !== socket) return;
      state.ws = null; state.room = '';
      setPill('chat', 'off', 'disconnected');
      setChatEnabled(false);
      chatLine('system', 'Connection lost. Press Join room to reconnect.');
    };
  }

  function onChat(m) {
    switch (m.type) {
      case 'joined':
        if (state.room !== m.room) $('#chat-log').replaceChildren();
        state.room = m.room;
        setPill('chat', 'on', 'in ' + m.room);
        setChatEnabled(true);
        chatLine('system', 'You joined #' + m.room);
        $('#chat-text').focus();
        break;
      case 'message':
        if (m.room === state.room) {
          chatLine(m.username === state.username ? 'mine' : '',
            el('time', { text: clockTime(m.sent_at) }), el('b', { text: m.username }), m.text);
        }
        break;
      case 'system':
        if (m.room === state.room) chatLine('system', el('time', { text: clockTime(m.sent_at) }), m.text);
        break;
      case 'error':
        toast('Chat: ' + m.error, 'bad');
        break;
    }
  }

  $('#chat-form').addEventListener('submit', e => {
    e.preventDefault();
    const text = $('#chat-text').value.trim();
    if (!text || !state.ws || state.ws.readyState !== WebSocket.OPEN || !state.room) return;
    state.ws.send(JSON.stringify({ type: 'message', room: state.room, text }));
    $('#chat-text').value = '';
  });

  // ---------- presenter tools ----------
  function renderReleaseOptions() {
    const select = $('#release-manga');
    const keep = select.value;
    select.replaceChildren(...[...state.catalog.values()].sort((a, b) => a.title.localeCompare(b.title))
      .map(m => el('option', { value: m.id, text: `${m.title} (${m.total_chapters})`, selected: m.id === keep })));
  }

  $('#release-form').addEventListener('submit', async e => {
    e.preventDefault();
    const id = $('#release-manga').value;
    const total = Number($('#release-total').value);
    const tokenInput = $('#release-token');
    const out = $('#release-result');
    out.textContent = 'Publishing...';
    try {
      const res = await fetch('/api/admin/manga/' + encodeURIComponent(id) + '/release', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', 'X-Admin-Token': tokenInput.value },
        body: JSON.stringify({ total_chapters: total }),
      });
      const data = await res.json().catch(() => ({}));
      out.textContent = res.ok
        ? `Published: ${data.manga.title} now has ${data.manga.total_chapters} chapters. Alerts sent: ${data.notified}.`
        : `${data.error || 'Failed'} (HTTP ${res.status})`;
    } catch {
      out.textContent = 'Cannot reach the server.';
    }
    tokenInput.value = '';
  });

  // ---------- start ----------
  const savedToken = recall('mh.token');
  const savedUser = recall('mh.user');
  if (savedToken && savedUser) {
    startSession(savedUser, savedToken); // an expired token logs out on the first 401
  } else {
    $('#login-user').focus();
  }
})();
