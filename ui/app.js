'use strict';

// send any script error to the app's log.txt, so problems on Windows can be diagnosed
function reportError(msg) {
  try { fetch('/api/log', { method: 'POST', headers: { 'X-Token': location.hash.slice(1), 'Content-Type': 'application/json' }, body: JSON.stringify({ msg: String(msg).slice(0, 2000) }) }); } catch (e) { /* ignore */ }
}
addEventListener('error', (e) => reportError((e.error && e.error.stack) || e.message));
addEventListener('unhandledrejection', (e) => reportError((e.reason && e.reason.stack) || e.reason));

const TOKEN = location.hash.slice(1);
const $ = (id) => document.getElementById(id);
const esc = (s) => String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));

const SOURCES = {
  tv: [['tvmaze', 'TVMaze (no key needed)'], ['itunes', 'Apple iTunes (no key needed)'], ['tmdb', 'TheMovieDB'], ['tvdb', 'TheTVDB'], ['imdb', 'IMDb (via OMDb)'], ['anilist', 'AniList (anime, no key needed)'], ['kitsu', 'Kitsu (anime, no key needed)']],
  movie: [['itunes', 'Apple iTunes (no key needed)'], ['tmdb', 'TheMovieDB'], ['tvdb', 'TheTVDB'], ['imdb', 'IMDb (via OMDb)'], ['anilist', 'AniList (anime films, no key needed)'], ['kitsu', 'Kitsu (anime films, no key needed)']],
  music: [['musicbrainz', 'MusicBrainz (no key needed)'], ['deezer', 'Deezer (no key needed)'], ['itunes', 'Apple iTunes (no key needed)']],
};
const EMPTY = {
  tv: ['Add some TV episodes', 'Add a folder of episodes, then press <b>Look up</b>. You\'ll see every new name before anything is renamed.'],
  movie: ['Add some movies', 'Add a folder of movies, then press <b>Look up</b>. You\'ll see every new name before anything is renamed.'],
  music: ['Add some music', 'Add an album folder (or a folder of albums), then press <b>Look up</b>. You can also edit any tag by hand before saving.'],
};
const TAGS = ['track', 'title', 'artist', 'album', 'year', 'genre'];
const SOURCE_NAMES = { tvmaze: 'TVMaze', itunes: 'Apple iTunes', tmdb: 'TheMovieDB', tvdb: 'TheTVDB', imdb: 'IMDb (OMDb)', anilist: 'AniList', kitsu: 'Kitsu', deezer: 'Deezer', musicbrainz: 'MusicBrainz' };
const KEY_FIELD = { tmdb: 'tmdbKey', tvdb: 'tvdbKey', imdb: 'omdbKey' };
const BUNDLED_FLAG = { tmdb: 'tmdb', tvdb: 'tvdb', imdb: 'omdb' };
let BUNDLED = {};
const NEXT = Symbol('next source');

// whether a source can be used with the given settings (keys typed or built in)
function hasKey(id, st = S.settings) {
  const f = KEY_FIELD[id];
  if (!f) return true;
  return !!String(st[f] || '').trim() || !!BUNDLED[BUNDLED_FLAG[id]];
}
// the sources a look-up in this tab will try, in order
function chain(mode = S.mode) {
  const sel = $('source').value;
  if (mode === S.mode && sel && sel !== 'auto') return [sel];
  return ((S.settings.sourceOrder || {})[mode] || []).filter((e) => e.on && hasKey(e.id)).map((e) => e.id);
}

const S = { mode: 'tv', rows: { tv: [], movie: [], music: [] }, settings: {}, busy: false, cancel: false,
  sources: { tv: [], movie: [], music: [] }, // what was added to each tab, for Refresh
  dropped: { tv: [], movie: [], music: [] } }; // files removed by hand, so Refresh doesn't bring them back
const rows = () => S.rows[S.mode];

// ---------- server calls ----------
// look-up calls can be cut short by Stop: the request is dropped, and the app stops
// waiting on the sources at once
const STOPPABLE = new Set(['search', 'match', 'songmatch', 'subs/search']);
async function api(path, body, method = 'POST') {
  const signal = STOPPABLE.has(path) && S.abort ? S.abort.signal : undefined;
  if (signal && signal.aborted) throw new Error('Stopped');
  let res;
  try {
    res = await fetch('/api/' + path, {
      method,
      headers: { 'X-Token': TOKEN, 'Content-Type': 'application/json' },
      body: method === 'GET' ? undefined : JSON.stringify(body || {}),
      signal,
    });
  } catch (e) {
    if (e && e.name === 'AbortError') throw new Error('Stopped');
    throw e;
  }
  let data = {};
  try { data = await res.json(); } catch (e) { /* empty */ }
  if (!res.ok) throw new Error(data.error || ('The app stopped responding (' + res.status + '). Close and reopen it.'));
  return data;
}

// ---------- small UI helpers ----------
let toastTimer;
function toast(msg, bad) {
  const t = $('toast');
  t.textContent = msg;
  t.className = 'toast' + (bad ? ' bad' : '');
  t.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => (t.hidden = true), bad ? 7000 : 3500);
}
function setStatus(msg) { $('statusText').textContent = msg; }
function busy(on, text) {
  S.busy = on;
  $('progress').hidden = !on;
  $('progressText').textContent = text || '';
  for (const id of ['btnLookup', 'btnRename', 'btnUndo', 'btnClear', 'btnStrip', 'btnFolder', 'btnFiles', 'btnFolder2', 'btnRefresh', 'btnDupes']) $(id).disabled = on;
  document.querySelectorAll('.modes button').forEach((b) => (b.disabled = on));
  $('source').disabled = on;
}
function progress(text) { $('progressText').textContent = text; }

// kind names a box the user can switch off with "Don't ask me again" (Settings brings it back)
const CONFIRM_NAMES = { rename: 'Rename', clear: 'Clear metadata', undo: 'Undo last rename' };
function confirmBox(title, html, yesLabel = 'OK', kind = '') {
  if (kind && (S.settings.skipConfirm || {})[kind]) return Promise.resolve(true);
  return new Promise((resolve) => {
    $('cfTitle').textContent = title;
    $('cfBody').innerHTML = html;
    $('cfYes').textContent = yesLabel;
    $('cfSkipWrap').hidden = !kind;
    $('cfSkip').checked = false;
    $('confirm').hidden = false;
    $('cfYes').focus();
    const done = (v) => {
      $('confirm').hidden = true; $('cfYes').onclick = $('cfNo').onclick = null;
      if (v && kind && $('cfSkip').checked) {
        S.settings.skipConfirm = { ...(S.settings.skipConfirm || {}), [kind]: true };
        api('settings', S.settings).then((s) => { S.settings = s; }).catch(() => {});
        toast(`${CONFIRM_NAMES[kind] || 'This'} won't ask again. Settings > Confirmation boxes brings it back.`);
      }
      resolve(v);
    };
    $('cfYes').onclick = () => done(true);
    $('cfNo').onclick = () => done(false);
  });
}

const stem = (name) => { const i = name.lastIndexOf('.'); return i > 0 ? name.slice(0, i) : name; };
const base = (p) => p.split(/[\\/]/).pop();

// ---------- rendering ----------
function renderHead() {
  const music = S.mode === 'music';
  $('thead').innerHTML = `<tr>
    <th class="cb"><input type="checkbox" id="checkAll" title="Select all"></th>
    <th>Current name</th><th>New name</th>
    ${music ? '<th>#</th><th>Title</th><th>Artist</th><th>Album</th><th>Year</th><th>Genre</th>' : ''}
    <th>Status</th><th></th></tr>`;
  $('checkAll').checked = rows().length > 0 && rows().every((r) => r.checked);
  $('checkAll').onchange = (e) => { rows().forEach((r) => (r.checked = e.target.checked)); render(); refreshPlan(); };
}

function pill(r) {
  const m = esc(r.message || '');
  switch (r.status) {
    case 'ok': return `<span class="pill ok" title="${m}">${m || 'Ready'}</span>`;
    case 'warn': return `<span class="pill warn" title="${m}">${m}</span>`;
    case 'error': return `<span class="pill error" title="${m}">${m}</span>`;
    case 'done': return `<span class="pill done" title="${m}">✓ ${m || 'Done'}</span>`;
    case 'busy': return `<span class="pill busy"><span class="spinner"></span>${m || 'Looking up…'}</span>`;
    case 'skip': return `<span class="pill none" title="${m}">${m || 'Skipped'}</span>`;
    default: return r.message ? `<span class="pill warn" title="${m}">${m}</span>` : '<span class="pill none">—</span>';
  }
}

function render() {
  const list = rows();
  const music = S.mode === 'music';
  document.body.classList.toggle('music', music);
  document.body.classList.toggle('tv', S.mode === 'tv');
  $('empty').hidden = list.length > 0;
  $('tableWrap').hidden = list.length === 0;
  $('emptyTitle').textContent = EMPTY[S.mode][0];
  $('emptyText').innerHTML = EMPTY[S.mode][1];
  renderHead();
  const cols = music ? 11 : 5;
  let html = '';
  let lastDir = null;
  for (const r of list) {
    if (r.dir !== lastDir) {
      lastDir = r.dir;
      const inDir = list.filter((x) => x.dir === r.dir);
      const n = inDir.length;
      // what the look-up found missing from this folder's season(s) or album
      const notes = [...new Set(inDir.filter((x) => x.setNote).map((x) => x.setNote + (x.setWarn ? '\u0001' : '')))];
      const setHtml = notes.map((t) => {
        const warn = t.endsWith('\u0001');
        t = t.replace('\u0001', '');
        return `<div class="setnote${warn ? ' warn' : ''}">${warn ? '⚠ ' : '✓ '}${esc(t)}</div>`;
      }).join('');
      // one note per line under the folder name, wrapping, so the window never widens
      html += `<tr class="dir"><td colspan="${cols}">📁 <b>${esc(base(r.dir))}</b> &nbsp;${esc(r.dir)} · ${n} file${n === 1 ? '' : 's'} <button class="link" data-open="${esc(r.path)}">${SHOW_IN}</button>${setHtml ? `<div class="setnotes">${setHtml}</div>` : ''}</td></tr>`;
    }
    const changed = r.newName && r.newName !== stem(r.name);
    html += `<tr class="file${r.checked ? '' : ' unchecked'}${changed ? ' changed' : ''}${r.orderNote ? ' reordered' : ''}${r.dup ? ' dup-' + r.dup.role : ''}" data-id="${r.id}">
      <td class="cb"><input type="checkbox" data-check ${r.checked ? 'checked' : ''}></td>
      <td class="cur"><span class="fn" title="${esc(r.path)}">${esc(r.name)}</span>${r.inside ? `<span class="inside" title="Title stored inside the file. Media players may show this instead of the file name. Clear metadata removes it.">Inside: ${esc(r.inside)}</span>` : ''}${r.dup && r.dup.role === 'dupe' ? `<span class="dupline" title="The same ${{ music: 'song', movie: 'film', tv: 'episode' }[S.mode]} as ${esc(r.dup.of)}">Duplicate of ${esc(r.dup.of)}</span>` : ''}</td>
      <td class="new"><div class="newwrap"><input data-new value="${esc(r.newName || '')}" placeholder="${r.status === 'busy' ? '' : 'press Look up'}" spellcheck="false"><span class="ext">${esc(r.ext)}</span></div>${r.orderNote ? `<div class="ordline">${esc(r.orderNote)}</div>` : ''}${subsLine(r)}</td>`;
    if (music) {
      for (const k of TAGS) {
        const v = r.tags ? (r.tags[k] || '') : '';
        const edited = r.orig && String(r.orig[k] || '') !== String(v);
        const cls = k === 'track' ? 'num' : k;
        html += `<td class="tag ${cls}"><input data-tag="${k}" value="${esc(v === 0 ? '' : v)}" ${r.canTag ? '' : 'disabled title="Tags can\'t be edited for this file type"'} class="${edited ? 'edited' : ''}" spellcheck="false" ${k === 'track' || k === 'year' ? 'inputmode="numeric"' : ''}></td>`;
      }
    }
    const canFix = r.status && r.status !== 'busy';
    const dupHtml = !r.dup ? '' : r.dup.role === 'dupe'
      ? `<span class="dupetag" title="Possible duplicate: the same ${{ music: 'song', movie: 'film', tv: 'episode' }[S.mode]} as ${esc(r.dup.of)}. Move duplicates puts it in a Duplicates folder.">Duplicate</span>`
      : `<span class="dupetag keep" title="Kept: the largest copy. Other copies here: ${esc(r.dup.of)}">Has duplicate</span>`;
    html += `<td class="st"><div class="stcell">${dupHtml}${pill(r)}${canFix ? '<button class="link fix" data-fix title="Wrong match? Pick from other results">Fix match</button>' : ''}${!music && isVideo(r) && !r.subs ? '<button class="link fix" data-subs title="Find subtitles on OpenSubtitles">Subtitles</button>' : ''}</div></td><td class="x"><button class="ghost" data-remove title="Remove from list (the file isn't touched)">×</button></td></tr>`;
  }
  $('tbody').innerHTML = html;
  updateCounts();
}

function updateCounts() {
  const list = rows();
  const ready = list.filter((r) => r.checked && r.newName && r.newName !== stem(r.name)).length;
  const problems = list.filter((r) => r.status === 'error' || r.status === 'warn').length;
  const tagChanges = S.mode === 'music' ? list.filter((r) => r.checked && tagsChanged(r)).length : 0;
  const parts = [`${list.length} file${list.length === 1 ? '' : 's'}`];
  if (ready) parts.push(`${ready} to rename`);
  const pl = (S.plan && S.plan[S.mode]) || { folders: 0, subs: 0, organise: 0, junk: 0 };
  if (pl.subs) parts.push(`${pl.subs} subtitle${pl.subs === 1 ? '' : 's'}`);
  if (pl.folders) parts.push(`${pl.folders} folder${pl.folders === 1 ? '' : 's'}`);
  if (pl.junk) parts.push(`${pl.junk} junk file${pl.junk === 1 ? '' : 's'}`);
  const oo = orgOpt();
  if (pl.organise && oo.action) parts.push(`${pl.organise} to ${oo.action === 'copy' ? 'copy' : 'move'} to the library`);
  $('btnRename').textContent = oo.action && oo.path ? (oo.action === 'copy' ? 'Rename & copy' : 'Rename & move') : 'Rename';
  if (tagChanges) parts.push(`${tagChanges} with tag changes`);
  if (problems) parts.push(`${problems} need a look`);
  $('counts').textContent = list.length ? parts.join(' · ') : '';
  $('btnRename').disabled = S.busy || !(ready || (tagChanges && $('writeTags').checked) || pl.subs || pl.folders || pl.junk || (pl.organise && oo.action));
  $('btnLookup').disabled = S.busy || !!S.ordering || !list.some((r) => r.checked);
  if (S.ordering) { $('btnRename').disabled = true; $('btnRename').title = 'Keep or cancel the episode order first'; } else $('btnRename').title = '';
  const shows = S.mode === 'tv' ? orderShows() : [];
  $('btnOrder').disabled = S.busy || !shows.length;
  $('btnOrder').title = shows.length ? 'Switch between aired, DVD and other episode orders' : 'Look up the episodes first, then switch their order here';
  $('btnOrder').classList.toggle('on', !!S.ordering);
  $('btnStrip').disabled = S.busy || !list.some((r) => r.checked);
  const dupes = list.filter((r) => r.dup && r.dup.role === 'dupe').length;
  $('btnDupes').hidden = !dupes;
  $('btnDupes').disabled = S.busy;
  $('btnDupes').textContent = `Move ${dupes} duplicate${dupes === 1 ? '' : 's'}`;
}

function tagsChanged(r) {
  if (!r.tags || !r.orig || !r.canTag) return false;
  return TAGS.some((k) => String(r.tags[k] || '') !== String(r.orig[k] || ''));
}

function rowById(id) { return rows().find((r) => r.id === id); }

// ---------- table events ----------
$('tbody').addEventListener('change', (e) => {
  const tr = e.target.closest('tr.file');
  if (!tr) return;
  const r = rowById(+tr.dataset.id);
  if (e.target.matches('[data-check]')) {
    r.checked = e.target.checked;
    tr.classList.toggle('unchecked', !r.checked);
    $('checkAll').checked = rows().every((x) => x.checked);
    updateCounts();
    refreshPlan();
  }
});
$('tbody').addEventListener('input', (e) => {
  const tr = e.target.closest('tr.file');
  if (!tr) return;
  const r = rowById(+tr.dataset.id);
  if (e.target.matches('[data-new]')) {
    r.newName = e.target.value;
    r.nameEdited = true;
    tr.classList.toggle('changed', !!r.newName && r.newName !== stem(r.name));
    updateCounts();
    refreshPlan();
    if (S.mode !== 'music') { clearTimeout(S.dupTimer); S.dupTimer = setTimeout(markDupes, 600); } // a name typed to match another
  } else if (e.target.matches('[data-tag]')) {
    const k = e.target.dataset.tag;
    let v = e.target.value;
    if (k === 'track' || k === 'year') v = parseInt(v, 10) || 0;
    r.tags = r.tags || {};
    r.tags[k] = v;
    e.target.classList.toggle('edited', String(r.orig?.[k] || '') !== String(v || ''));
    scheduleMusicName(r, tr);
    updateCounts();
  }
});
$('tbody').addEventListener('click', async (e) => {
  const open = e.target.closest('[data-open]');
  if (open) { api('open', { path: open.dataset.open }).catch(() => {}); return; }
  const fix = e.target.closest('[data-fix]');
  if (fix) { fixMatch(+fix.closest('tr.file').dataset.id); return; }
  const sb = e.target.closest('[data-subs]');
  if (sb) { openSubs(+sb.closest('tr.file').dataset.id); return; }
  const rm = e.target.closest('[data-remove]');
  if (rm) {
    const id = +rm.closest('tr.file').dataset.id;
    const gone = rowById(id);
    if (gone) S.dropped[S.mode].push(gone.path);
    S.rows[S.mode] = rows().filter((r) => r.id !== id);
    api('remove', { ids: [id] }).catch(() => {});
    render();
  }
});

// when tags are edited by hand, rebuild the music filename from them
const nameTimers = new Map();
function scheduleMusicName(r, tr) {
  if (r.nameEdited) return;
  clearTimeout(nameTimers.get(r.id));
  nameTimers.set(r.id, setTimeout(async () => {
    if (!r.tags || !r.tags.title) return;
    try {
      const { name } = await api('musicname', { tags: r.tags, discs: r.discs || 1 });
      r.newName = name;
      const input = tr.querySelector('[data-new]');
      if (input) input.value = name;
      tr.classList.toggle('changed', !!name && name !== stem(r.name));
      updateCounts();
    } catch (e) { /* ignore */ }
  }, 300));
}

// ---------- adding files ----------
function rememberSource(mode, paths, recursive) {
  for (let p of paths) {
    p = p.trim().replace(/^"|"$/g, '');
    if (!p) continue;
    const i = S.sources[mode].findIndex((x) => x.path.toLowerCase() === p.toLowerCase());
    if (i >= 0) S.sources[mode][i].recursive = recursive; else S.sources[mode].push({ path: p, recursive });
  }
}
function newRows(items) {
  return (items || []).map((it) => ({
    ...it, checked: true, newName: '', status: it.note ? 'warn' : '', message: it.note || '',
    orig: it.tags ? { ...it.tags } : null, tags: it.tags ? { ...it.tags } : null,
  }));
}
// adds to a tab without the status messages (start-up folders)
async function addQuiet(paths, mode) {
  const res = await api('add', { paths, recursive: $('recursive').checked, mode, skipMissing: true });
  if ((res.missing || []).length) throw new Error(`${res.missing[0]} wasn't found`);
  rememberSource(mode, paths, $('recursive').checked);
  S.rows[mode] = S.rows[mode].concat(newRows(res.items));
  return (res.items || []).length;
}
async function addPaths(paths) {
  if (!paths.length) return;
  busy(true, 'Reading files…');
  try {
    const res = await api('add', { paths, recursive: $('recursive').checked, mode: S.mode });
    rememberSource(S.mode, paths, $('recursive').checked);
    const added = newRows(res.items);
    S.rows[S.mode] = rows().concat(added);
    render();
    let msg = `Added ${added.length} file${added.length === 1 ? '' : 's'}`;
    if (res.skipped) msg += ` (skipped ${res.skipped} that aren't ${S.mode === 'music' ? 'audio' : 'video'})`;
    if (res.extras) msg += ` · ${res.extras} extra${res.extras === 1 ? '' : 's'} (featurettes, deleted scenes…) set aside: they'll go in the movie's Other folder (Plex's folder for extras)`;
    if (res.otherTab) msg += ` · ${res.otherTab} left out: they look like ${S.mode === 'movie' ? 'TV episodes (use the TV Shows tab)' : 'movies (use the Movies tab)'}`;
    setStatus(msg);
    if (!added.length) toast(res.skipped ? `No ${S.mode === 'music' ? 'audio' : 'video'} files there (or they're already in the list).` : 'No new files found there.');
  } catch (e) {
    toast(e.message, true);
  } finally {
    busy(false);
    updateCounts();
  }
}

// look in the same folders again: new files are added (keeping everything already listed
// as it is) and files that have gone are dropped
async function refresh() {
  const mode = S.mode;
  const srcs = S.sources[mode].slice();
  const start = (S.settings.startFolders || {})[mode];
  if (!srcs.length && start) srcs.push({ path: start, recursive: $('recursive').checked });
  if (!srcs.length && !rows().length) { toast('Nothing to refresh yet. Add a folder first.'); return; }
  busy(true, 'Refreshing…');
  try {
    let gone = [];
    if (rows().length) {
      gone = (await api('prune', { ids: rows().map((r) => r.id) })).gone || [];
      if (gone.length) S.rows[mode] = S.rows[mode].filter((r) => !gone.includes(r.id));
    }
    let added = 0;
    const missing = [];
    for (const rec of [true, false]) { // folders added with and without subfolders
      const paths = srcs.filter((x) => x.recursive === rec).map((x) => x.path);
      if (!paths.length) continue;
      const res = await api('add', { paths, recursive: rec, mode, skipMissing: true, exclude: S.dropped[mode] });
      missing.push(...(res.missing || []));
      const nr = newRows(res.items);
      added += nr.length;
      S.rows[mode] = S.rows[mode].concat(nr);
    }
    rememberSource(mode, srcs.map((x) => x.path).filter((p) => !missing.includes(p)), $('recursive').checked);
    const parts = [`${added} new file${added === 1 ? '' : 's'}`];
    if (gone.length) parts.push(`${gone.length} no longer there`);
    setStatus(`Refreshed: ${parts.join(', ')}`);
    if (missing.length) toast(`Couldn't find ${missing.join(', ')} (moved or renamed?)`, true);
    refreshPlan();
  } catch (e) {
    toast(e.message, true);
  } finally {
    busy(false);
    render();
  }
}
$('btnRefresh').onclick = refresh;

async function pick(kind) {
  try {
    const { paths } = await api('pick', { kind, mode: S.mode });
    await addPaths(paths || []);
  } catch (e) {
    toast(e.message, true);
    $('pathInput').focus();
  }
}
$('btnFolder').onclick = $('btnFolder2').onclick = () => pick('folder');
$('btnFiles').onclick = () => pick('files');
$('pathInput').addEventListener('keydown', (e) => {
  if (e.key === 'Enter' && e.target.value.trim()) {
    const v = e.target.value.trim();
    e.target.value = '';
    addPaths(v.split(/\r?\n/));
  }
});
$('pathInput').addEventListener('paste', (e) => {
  const text = (e.clipboardData || window.clipboardData).getData('text');
  if (text && text.includes('\n')) { e.preventDefault(); addPaths(text.split(/\r?\n/)); }
});

// ---------- look up ----------
function setRows(ids, patch) {
  for (const id of ids) { const r = rowById(id); if (r) Object.assign(r, patch); }
}

async function lookup() {
  const ids = rows().filter((r) => r.checked).map((r) => r.id);
  if (!ids.length) return;
  const srcs = chain();
  if (!srcs.length) {
    toast('No look-up sources are switched on for this tab. Turn some on in Settings > Look-up order.', true);
    return;
  }
  S.cancel = false;
  S.abort = new AbortController();
  busy(true, 'Grouping files…');
  let done = 0;
  const failed = new Map(); // source -> error, reported once at the end
  try {
    const groups = (await api('groups', { mode: S.mode, ids })).groups || [];
    for (const [i, g] of groups.entries()) {
      if (S.cancel) { setRows(g.items, { status: '', message: '' }); continue; }
      progress(`Looking up ${g.label || g.query} (${i + 1} of ${groups.length})`);
      if (g.problem) { setRows(g.items, { status: 'error', message: g.problem }); render(); continue; }
      let remaining = g.items.slice();
      const tried = [];
      let skipped = false;
      for (let k = 0; !g.singles && k < srcs.length && remaining.length && !S.cancel; k++) { // loose songs skip the album search
        const src = srcs[k];
        const name = SOURCE_NAMES[src] || src;
        tried.push(name);
        setRows(remaining, { status: 'busy', message: `Searching ${name}…` });
        render();
        let res;
        try {
          res = await api('search', { mode: S.mode, source: src, query: g.query, artist: g.artist || '', year: g.year || 0, trackCount: g.trackCount || 0 });
        } catch (e) {
          failed.set(name, e.message);
          if (srcs.length === 1) { setRows(remaining, { status: 'error', message: e.message }); remaining = []; }
          continue;
        }
        let hits = res.hits || [];
        // no sure match: try the other clue too (the file's own title tag, or its name if the
        // tag went first). A sure match there wins; otherwise both lists are offered.
        if (g.alt && (!hits.length || !(res.best >= 0))) {
          try {
            const alt = await api('search', { mode: S.mode, source: src, query: g.alt, artist: '', year: g.altYear || 0, trackCount: 0 });
            const ah = alt.hits || [];
            if (alt.best >= 0 || !hits.length) res = alt;
            else if (ah.length) {
              const seen = new Set(hits.map((h) => h.id));
              res = { hits: hits.concat(ah.filter((h) => !seen.has(h.id))), best: -1 };
            }
            hits = res.hits || [];
          } catch (e) { /* keep going */ }
        }
        if (!hits.length) continue;
        let hit = res.best >= 0 ? hits[res.best] : null;
        if (!hit) hit = await choose({ ...g, items: remaining }, hits, src, { next: srcs[k + 1], sourceName: name });
        if (hit === NEXT) continue;
        if (!hit) { skipped = true; break; }
        setRows(remaining, { status: 'busy', message: `Fetching details from ${name}…` });
        render();
        let m;
        try {
          m = await api('match', { mode: S.mode, source: src, hit, ids: remaining });
        } catch (e) {
          failed.set(name, e.message);
          continue;
        }
        const still = [];
        for (const res of m.results || []) {
          const r = rowById(res.id);
          if (!r) continue;
          // music songs the album doesn't list are looked up as single songs afterwards
          if (res.status === 'error' && (k < srcs.length - 1 || S.mode === 'music')) { still.push(res.id); r.lastMiss = res.message; continue; }
          r.status = res.status; r.message = res.message || '';
          r.source = src;
          if (res.season !== undefined) { r.season = res.season || 0; r.show = res.show || ''; r.showYear = res.showYear || 0; }
          keepQuery(r, res);
          if (res.newName) { r.newName = res.newName; r.nameEdited = false; }
          if (res.tags) { r.tags = { ...res.tags }; r.discs = res.discs || 1; r.looked = true; }
          if (k > 0 && res.status === 'ok' && !r.message) r.message = `Found on ${name}`;
          if (res.status !== 'error') done++;
        }
        remaining = still;
        render();
      }
      // music: songs the album look-up couldn't place are tried one by one, from their own tags
      if (S.mode === 'music' && remaining.length && !skipped && !S.cancel) {
        for (const src of srcs) {
          if (!remaining.length || S.cancel) break;
          const name = SOURCE_NAMES[src] || src;
          setRows(remaining, { status: 'busy', message: `Looking for single songs on ${name}…` });
          render();
          if (!tried.includes(name)) tried.push(name);
          // a few songs at a time: each is several requests, and some sources allow one every few seconds
          const results = [];
          let err = null;
          for (let b = 0; b < remaining.length && !S.cancel; b += 4) {
            const batch = remaining.slice(b, b + 4);
            progress(`Looking for single songs on ${name}… ${Math.min(b + 4, remaining.length)} of ${remaining.length}`);
            try { results.push(...((await api('songmatch', { source: src, ids: batch })).results || [])); } catch (e) { err = e; break; }
          }
          // songs already found keep their results, even when stopped part way
          if (err && !S.cancel) { failed.set(name, err.message); if (!results.length) continue; }
          const m = { results };
          const answered = new Set(results.map((x) => x.id));
          const still = remaining.filter((id) => !answered.has(id));
          for (const res of m.results || []) {
            const r = rowById(res.id);
            if (!r) continue;
            if (res.status === 'error') { still.push(res.id); r.lastMiss = res.message; continue; }
            r.status = res.status; r.message = res.message || ''; r.source = src;
            keepQuery(r, res);
            if (res.newName) { r.newName = res.newName; r.nameEdited = false; }
            if (res.tags) { r.tags = { ...res.tags }; r.discs = res.discs || 1; r.looked = true; }
            done++;
          }
          remaining = still;
          render();
        }
      }
      if (remaining.length) {
        if (S.cancel) setRows(remaining, { status: '', message: '' }); // stopped: left as they were
        else if (skipped) setRows(remaining, { status: 'skip', message: 'Skipped' });
        else {
          for (const id of remaining) {
            const r = rowById(id);
            if (!r) continue;
            r.status = 'error';
            r.message = S.mode === 'music' && r.lastMiss ? r.lastMiss : tried.length > 1 ? `Not found on ${tried.join(', ')}` : (r.lastMiss || `Not found on ${tried[0] || 'any source'}`);
          }
        }
      }
      render();
    }
    const minis = S.mode === 'movie' && !S.cancel ? await findMiniseries(ids) : 0;
    let msg = S.cancel ? 'Stopped' : `Looked up ${done} file${done === 1 ? '' : 's'}. Check the new names, then press Rename.`;
    if (minis) {
      const moved = `${minis} ${minis === 1 ? 'file was a TV miniseries and has' : 'files were TV miniseries and have'} moved to the TV Shows tab, matched there.`;
      msg = done - minis > 0 ? `Looked up ${done - minis} file${done - minis === 1 ? '' : 's'}. ${moved}` : moved;
    }
    if (S.cancel) failed.clear(); // "Stopped" isn't a source failing
    if (failed.size) {
      const list = [...failed].map(([n, e]) => `${n} (${e})`).join('; ');
      toast(`Some sources didn't respond, so the next one was used: ${list}. Settings > Test connections shows more.`, true);
    }
    setStatus(msg);
    refreshPlan();
    if (!S.cancel) await checkSubs(ids);
    await markDupes();
  } catch (e) {
    toast(e.message, true);
  } finally {
    busy(false);
    render();
  }
}
$('btnLookup').onclick = lookup;
$('btnCancel').onclick = () => {
  S.cancel = true;
  if (S.abort) S.abort.abort(); // drop the look-up in progress rather than wait for it
  if (S.job) api('jobcancel', { id: S.job }).catch(() => {});
  progress('Stopping…');
};

// ---------- match chooser ----------
function choose(group, hits, source, opts = {}) {
  return new Promise((resolve) => {
    let current = hits;
    let sel = -1;
    const scope = opts.scope || '';
    const recording = S.mode === 'music' && scope === 'recording';
    const kind = recording ? 'track' : { tv: 'show', movie: 'movie', music: 'album' }[S.mode];
    $('chTitle').textContent = `Which ${kind} is it?` + (opts.sourceName ? ` (${opts.sourceName})` : '');
    $('chNext').hidden = !opts.next;
    if (opts.next) $('chNext').textContent = `Try ${SOURCE_NAMES[opts.next] || opts.next} instead`;
    const files = group.items.length;
    if (opts.sub) $('chSub').innerHTML = opts.sub;
    else $('chSub').innerHTML = `For ${files} file${files === 1 ? '' : 's'} named like <b>${esc(group.label || group.query)}</b>. Pick the right one, or search again.`;
    $('chQuery').value = group.query || '';
    $('chArtist').value = group.artist || '';
    $('chYear').value = group.year || '';
    document.getElementById('chYear').style.display = recording ? 'none' : '';
    const draw = () => {
      if (!current.length) {
        $('chHits').innerHTML = '<div class="none">Nothing found. Try a shorter or different title.</div>';
      } else {
        $('chHits').innerHTML = current.map((h, i) => `<div class="hit${i === sel ? ' sel' : ''}" data-i="${i}">
          <div class="t">${esc(h.name)} <span class="y">${h.year ? '(' + h.year + ')' : ''}</span></div>
          ${h.extra ? `<div class="e">${esc(h.extra)}</div>` : ''}
          ${h.overview ? `<div class="o">${esc(h.overview)}</div>` : ''}</div>`).join('');
      }
      $('chUse').disabled = sel < 0;
    };
    const finish = (v) => {
      $('chooser').hidden = true;
      $('chHits').onclick = $('chHits').ondblclick = $('chUse').onclick = $('chSkip').onclick = $('chNext').onclick = $('chForm').onsubmit = null;
      document.removeEventListener('keydown', onKey);
      resolve(v);
    };
    const onKey = (e) => { if (e.key === 'Escape') finish(null); };
    $('chHits').onclick = (e) => { const h = e.target.closest('.hit'); if (h) { sel = +h.dataset.i; draw(); } };
    $('chHits').ondblclick = (e) => { const h = e.target.closest('.hit'); if (h) finish(current[+h.dataset.i]); };
    $('chUse').onclick = () => sel >= 0 && finish(current[sel]);
    $('chSkip').onclick = () => finish(null);
    $('chNext').onclick = () => finish(NEXT);
    $('chForm').onsubmit = async (e) => {
      e.preventDefault();
      $('chHits').innerHTML = '<div class="none"><span class="spinner"></span> Searching…</div>';
      try {
        const q = { mode: S.mode, source, query: $('chQuery').value.trim(), artist: $('chArtist').value.trim(), year: parseInt($('chYear').value, 10) || 0 };
        const res = scope ? await api('fixsearch', { ...q, scope }) : await api('search', { ...q, trackCount: group.trackCount || 0 });
        current = res.hits || []; sel = current.length === 1 ? 0 : -1;
      } catch (err) {
        current = []; toast(err.message, true);
      }
      draw();
    };
    document.addEventListener('keydown', onKey);
    sel = current.length === 1 ? 0 : -1;
    draw();
    $('chooser').hidden = false;
    $('chQuery').focus();
  });
}

// ---------- fix one file's match ----------
async function fixMatch(id) {
  const r = rowById(id);
  if (!r || S.busy || S.ordering) return;
  const srcs = chain();
  if (!srcs.length) { toast('No look-up sources are switched on for this tab. Turn some on in Settings > Look-up order.', true); return; }
  let k = Math.max(0, srcs.indexOf(r.source));
  const recording = S.mode === 'music';
  const scope = recording ? 'recording' : '';
  busy(true, 'Fixing match…');
  const before = { status: r.status, message: r.message };
  try {
    const { group } = await api('fixseed', { mode: S.mode, id });
    // for music, seed the track search from this file's own title/artist, not the album
    if (recording) {
      group.query = (r.tags && r.tags.title) || stem(r.name).replace(/^\s*\d+\s*[-._)]*\s*/, '');
      group.artist = (r.tags && r.tags.artist) || group.artist || '';
    }
    group.items = [id];
    const sub = `Pick the right ${recording ? 'track' : S.mode === 'tv' ? 'show' : 'movie'} for <b>${esc(r.name)}</b>${recording ? ', or edit the title/artist and search again.' : '.'}`;
    let hit = null, source = srcs[k];
    for (let tries = 0; tries < srcs.length * 3; tries++) { // can go round the list a few times
      source = srcs[k];
      let hits = [];
      try {
        hits = (await api('fixsearch', { mode: S.mode, source, scope, query: group.query, artist: group.artist || '', year: group.year || 0 })).hits || [];
      } catch (e) {
        toast(`${SOURCE_NAMES[source] || source}: ${e.message}`, true);
      }
      const next = srcs.length > 1 ? srcs[(k + 1) % srcs.length] : undefined;
      hit = await choose(group, hits, source, { scope, sub, next, sourceName: SOURCE_NAMES[source] });
      if (hit !== NEXT) break;
      k = (k + 1) % srcs.length;
    }
    if (!hit || hit === NEXT) { busy(false); return; }
    busy(true, 'Applying…');
    const { result } = await api('fixapply', { mode: S.mode, source, hit, id });
    r.status = result.status; r.message = result.message || '';
    r.source = source;
    r.season = result.season || 0; r.show = result.show || ''; r.showYear = result.showYear || 0;
    keepQuery(r, result); r.subs = null;
    r.setNote = ''; r.setWarn = false; // worked out for this one file only; the folder's note stays as it was
    if (result.newName) { r.newName = result.newName; r.nameEdited = false; }
    if (result.tags) { r.tags = { ...result.tags }; r.discs = result.discs || 1; r.looked = true; }
    toast('Match updated.');
    refreshPlan();
  } catch (e) {
    r.status = before.status; r.message = before.message;
    toast(e.message, true);
  } finally {
    busy(false);
    await markDupes();
    render();
  }
}

// ---------- possible duplicates: the same song, film or episode more than once ----------
async function markDupes() {
  const list = rows();
  for (const r of list) r.dup = null;
  try {
    const items = list.map((r) => ({ id: r.id, tags: r.tags ? cleanTags(r.tags) : null, newName: r.newName || '' }));
    const { marks } = await api('dupes', { mode: S.mode, items });
    for (const m of marks || []) { const r = rowById(m.id); if (r) r.dup = { role: m.role, of: m.of }; }
  } catch (e) { /* not worth stopping for */ }
  render();
}

async function moveDupes() {
  const list = rows().filter((r) => r.dup && r.dup.role === 'dupe');
  if (!list.length) return;
  const ok = await confirmBox('Move duplicates?',
    `<p>${list.length} file${list.length === 1 ? ' is' : 's are'} the same ${{ music: 'song', movie: 'film', tv: 'episode' }[S.mode]} as another file here. ${list.length === 1 ? 'It goes' : 'They go'} into a <b>Duplicates</b> folder in the folder you scanned, keeping ${list.length === 1 ? 'its' : 'their'} names${S.mode === 'music' ? '' : ' (with ' + (list.length === 1 ? 'its' : 'their') + ' subtitles)'}, and off this list. The largest copy of each stays here to be renamed.</p>` +
    '<ul>' + list.slice(0, 6).map((r) => `<li>${esc(r.name)} <span class="muted">(same as ${esc(r.dup.of)})</span></li>`).join('') + (list.length > 6 ? `<li>…and ${list.length - 6} more</li>` : '') + '</ul><p class="muted">Undo last rename puts them back.</p>',
    'Move', 'dupes');
  if (!ok) return;
  busy(true, 'Moving duplicates…');
  try {
    const roots = S.sources[S.mode].map((x) => x.path);
    if ((S.settings.startFolders || {})[S.mode]) roots.push(S.settings.startFolders[S.mode]);
    const res = await api('dupesmove', { ids: list.map((r) => r.id), roots });
    const moved = new Set(res.moved || []);
    S.rows[S.mode] = S.rows[S.mode].filter((r) => !moved.has(r.id));
    const bad = Object.entries(res.notes || {});
    for (const [id, note] of bad) { const r = rowById(+id); if (r) { r.status = 'error'; r.message = note; } }
    toast(`${moved.size} duplicate${moved.size === 1 ? '' : 's'} moved into a Duplicates folder${bad.length ? `, ${bad.length} not — see the Status column` : ''}.`, bad.length > 0);
    await markDupes();
  } catch (e) {
    toast(e.message, true);
  } finally {
    busy(false);
    render();
  }
}
$('btnDupes').onclick = moveDupes;

// ---------- rename / undo ----------
// what a press of Rename would send: files to rename, plus files already named right
// (their folder and subtitles may still need renaming)
function renameSet() {
  const writeTags = S.mode === 'music' && $('writeTags').checked;
  // a looked-up song's tags are always rewritten, so old comments and junk go even when
  // its title, artist and album were already right
  const todo = rows().filter((r) => r.checked && ((r.newName && r.newName !== stem(r.name)) || (writeTags && (tagsChanged(r) || (r.looked && r.canTag)))));
  // files already named right still go along, so their folder can be renamed or moved to the library
  const matched = rows().filter((r) => r.checked && !todo.includes(r) && (S.mode === 'music'
    ? (r.newName ? r.newName === stem(r.name) : !!(r.tags && r.tags.album))
    : r.newName && r.newName === stem(r.name) && (r.status === 'ok' || r.status === 'warn' || r.status === 'done')));
  const items = todo.concat(matched).map((r) => ({ id: r.id, newName: r.newName || '', season: r.season || 0, show: r.show || '', showYear: r.showYear || 0,
    tags: writeTags && r.canTag ? cleanTags(r.tags) : null }));
  return { writeTags, todo, items };
}

// pending folder and subtitle renames, shown in the counts and enabling Rename
S.plan = { tv: { folders: 0, subs: 0, organise: 0, junk: 0 }, movie: { folders: 0, subs: 0, organise: 0, junk: 0 }, music: { folders: 0, subs: 0, organise: 0, junk: 0 } };
const orgOpt = (mode = S.mode) => ((S.settings.organise || {})[mode] || {});
let planTimer;
function refreshPlan() {
  clearTimeout(planTimer);
  const mode = S.mode;
  planTimer = setTimeout(async () => {
    const { items } = renameSet();
    let folders = 0, subs = 0, organise = 0, junk = 0;
    if (items.length) {
      try {
        const res = await api('folderplan', { mode, items });
        folders = (res.folders || []).filter((f) => !f.note).length;
        subs = (res.subs || []).filter((f) => !f.note).length;
        organise = res.organise || 0;
        junk = (res.junk || []).length;
      } catch (e) { /* leave at zero */ }
    }
    S.plan[mode] = { folders, subs, organise, junk };
    if (S.mode === mode) updateCounts();
  }, 250);
}

async function rename() {
  const { writeTags, todo, items } = renameSet();
  const pending = S.plan[S.mode];
  if (!todo.length && !pending.folders && !pending.subs && !pending.organise && !pending.junk) return;
  const renames = todo.filter((r) => r.newName && r.newName !== stem(r.name));
  const tagged = writeTags ? todo.filter((r) => tagsChanged(r) || (r.looked && r.canTag)) : [];
  const errs = todo.filter((r) => r.status === 'error').length;
  let folders = [], subs = [], junk = [];
  try {
    const plan = await api('folderplan', { mode: S.mode, items });
    folders = plan.folders || [];
    subs = plan.subs || [];
    junk = plan.junk || [];
  } catch (e) { /* show none */ }
  const subsGo = subs.filter((f) => !f.note);
  const moving = folders.filter((f) => !f.note);
  const kept = folders.filter((f) => f.note);
  let body = '<ul class="cfList">';
  if (renames.length) body += `<li>Rename <b>${renames.length}</b> file${renames.length === 1 ? '' : 's'}</li>`;
  if (tagged.length) body += `<li>Write tags to <b>${tagged.length}</b> file${tagged.length === 1 ? '' : 's'}</li>`;
  if (subsGo.length) {
    body += `<li>Rename <b>${subsGo.length}</b> subtitle file${subsGo.length === 1 ? '' : 's'} to match ${subsGo.length === 1 ? 'its' : 'their'} movie:<ul class="cfFolders">`;
    body += subsGo.slice(0, 6).map((f) => `<li>${esc(base(f.from))} → <b>${esc(base(f.to))}</b></li>`).join('');
    if (subsGo.length > 6) body += `<li>…and ${subsGo.length - 6} more</li>`;
    body += '</ul></li>';
  }
  if (moving.length) {
    body += `<li>Rename <b>${moving.length}</b> folder${moving.length === 1 ? '' : 's'}:<ul class="cfFolders">`;
    body += moving.slice(0, 8).map((f) => `<li>${esc(base(f.from))} → <b>${esc(base(f.to))}</b></li>`).join('');
    if (moving.length > 8) body += `<li>…and ${moving.length - 8} more</li>`;
    body += '</ul></li>';
  }
  if (junk.length) {
    body += `<li>Send <b>${junk.length}</b> junk item${junk.length === 1 ? '' : 's'} to the Recycle Bin:<ul class="cfFolders">`;
    body += junk.slice(0, 8).map((f) => `<li>${esc(base(f.path).replace(/\r$/, ''))}${f.dir ? ' (folder)' : ''}</li>`).join('');
    if (junk.length > 8) body += `<li>…and ${junk.length - 8} more</li>`;
    body += '</ul></li>';
  }
  const org = orgOpt();
  if (org.action && org.path) {
    const what = { tv: ['the episodes', '“Show (Year)\\Season 01”'], movie: ['the movies', '“Movie (Year)”'],
      music: ['the tracks', `“${org.artistFolder ? 'Artist\\' : ''}${esc(fillAlbum(S.settings.albumFolder || '{artist} - {album}', { artist: 'Artist', album: 'Album', year: 'Year', genre: 'Genre' }))}”`] }[S.mode];
    body += `<li>Then <b>${org.action === 'copy' ? 'copy' : 'move'}</b> ${what[0]} into <b>${esc(org.path)}</b>, in ${what[1]} folders${S.mode === 'music' && org.singlesFolder ? ' (songs found as singles go loose into “Singles”)' : ''}${org.action === 'move' ? ', and take them off this list' : ''}</li>`;
    const dupN = todo.filter((r) => r.dup && r.dup.role === 'dupe').length;
    if (dupN) body += `<li class="warnline">${dupN} of them ${dupN === 1 ? 'is a possible duplicate' : 'are possible duplicates'} of another ${{ music: 'song', movie: 'film', tv: 'episode' }[S.mode]} here and may clash in the library. Cancel and press <b>Move duplicates</b> to set ${dupN === 1 ? 'it' : 'them'} aside first.</li>`;
  }
  body += '</ul>';
  const subsKept = subs.filter((f) => f.note);
  if (subsKept.length) {
    body += '<p class="cfKept">Subtitles left as they are:</p><ul class="cfList cfFolders">' +
      subsKept.slice(0, 4).map((f) => `<li>${esc(base(f.from))}: ${esc(f.note.replace(/^Not renamed: /, ''))}</li>`).join('') + '</ul>';
  }
  if (kept.length) {
    body += '<p class="cfKept">Folders left as they are:</p><ul class="cfList cfFolders">' +
      kept.slice(0, 5).map((f) => `<li>${esc(base(f.from))}: ${esc(f.note.replace(/^Not renamed: /, ''))}</li>`).join('') + '</ul>';
  }
  if (errs) body += `<p>${errs} of these have a problem shown in the Status column.</p>`;
  body += `<p>Renaming can be undone with <b>Undo last rename</b>. Tag changes can't be undone${junk.length ? '; junk files come back from the Recycle Bin, not Undo' : ''}.</p>`;
  if (!(await confirmBox('Go ahead?', body, 'Rename', 'rename'))) return;
  busy(true, 'Renaming…');
  try {
    const before = new Map(rows().map((r) => [r.id, r.path])); // where files were, for Undo
    S.movedOff = null;
    const roots = S.sources[S.mode].map((x) => x.path);
    if ((S.settings.startFolders || {})[S.mode]) roots.push(S.settings.startFolders[S.mode]);
    const res0 = await api('rename', { mode: S.mode, writeTags, items, roots });
    const results = res0.results;
    if (res0.organiseError) toast(res0.organiseError, true);
    const junkNote = res0.junk || '';
    for (const f of res0.folders || []) if (!f.note) remapPaths(f.from, f.to);
    let ok = 0, bad = 0;
    for (const res of results || []) {
      const r = rowById(res.id);
      if (!r) continue;
      if (res.status === 'error') { bad++; r.status = 'error'; r.message = res.detail; continue; }
      if (res.path) { r.path = res.path; r.name = base(res.path); r.dir = dirOf(res.path); }
      if (!todo.includes(r)) { // only sent so its folder and subtitles could be checked
        if (/subtitle/.test(res.detail || '')) { r.status = 'done'; r.message = cap(res.detail.replace(/^name already correct; /, '')); }
        continue;
      }
      ok++;
      r.newName = stem(r.name);
      r.status = 'done'; r.message = res.detail ? cap(res.detail) : 'Renamed';
      if (writeTags && r.canTag) r.orig = { ...r.tags };
    }
    // a file renamed here no longer belongs in another tab's list (it may have been picked up
    // there from a shared folder)
    const handled = new Set();
    for (const res of results || []) {
      if (res.status === 'error') continue;
      if (before.get(res.id)) handled.add(before.get(res.id));
      if (res.path) handled.add(res.path);
    }
    for (const m of Object.keys(S.rows)) {
      if (m === S.mode) continue;
      const drop = S.rows[m].filter((r) => handled.has(r.path)).map((r) => r.id);
      if (drop.length) {
        S.rows[m] = S.rows[m].filter((r) => !drop.includes(r.id));
        api('remove', { ids: drop }).catch(() => {});
      }
    }
    const fdone = (res0.folders || []).filter((f) => !f.note).length;
    let doneMsg = '';
    setStatus(`${ok} done${fdone ? `, ${fdone} folder${fdone === 1 ? '' : 's'} renamed` : ''}${junkNote ? ', ' + junkNote : ''}${bad ? `, ${bad} failed — see the Status column` : ''}`);
    if (/not removed/.test(junkNote)) toast(cap(junkNote), true);
    if (res0.job) {
      render();
      const org = await runJob(res0.job, before);
      if (org) {
        const moved = org.filter((r) => r.status === 'done').length;
        const fail = org.filter((r) => r.status === 'error').length;
        const copy = orgOpt().action === 'copy';
        setStatus(`${ok ? `${ok} renamed, ` : ''}${moved} ${copy ? 'copied' : 'moved'} to the library${S.jobMade ? ` (made the folder ${S.jobMade}, as it wasn't there)` : ''}${!copy && moved ? ' and taken off the list' : ''}${fail ? `, ${fail} not — see the Status column` : ''}`);
        if (fail) bad += fail;
        doneMsg = `Done: ${ok ? `${ok} renamed, ` : ''}${moved} ${copy ? 'copied' : 'moved'} to the library.`;
      }
    }
    if (bad) toast(`${bad} file${bad === 1 ? '' : 's'} couldn't be changed. Hover the red status to see why.`, true);
    else toast(doneMsg || `All ${ok} done.`);
    refreshPlan();
  } catch (e) {
    toast(e.message, true);
  } finally {
    busy(false);
    render();
  }
}
const cap = (s) => s.charAt(0).toUpperCase() + s.slice(1);
const dirOf = (p) => p.slice(0, Math.max(p.lastIndexOf('/'), p.lastIndexOf('\\')));

const fmtBytes = (n) => n >= 1 << 30 ? (n / (1 << 30)).toFixed(1) + ' GB' : n >= 1 << 20 ? Math.round(n / (1 << 20)) + ' MB' : Math.round(n / 1024) + ' KB';

// follow a move/copy into the library until it finishes, updating the list
async function runJob(id, before) {
  S.job = id;
  let st;
  for (;;) {
    try { st = await api('job?id=' + encodeURIComponent(id), null, 'GET'); } catch (e) { toast(e.message, true); break; }
    const verb = st.action === 'copy' ? 'Copying' : 'Moving';
    progress(`${verb} to the library: ${Math.min(st.file + 1, st.files)} of ${st.files}${st.current ? ' · ' + st.current : ''}${st.total ? ` · ${fmtBytes(st.bytes)} of ${fmtBytes(st.total)}` : ''}`);
    if (st.done) break;
    await new Promise((r) => setTimeout(r, 400));
  }
  S.job = null;
  if (!st) return null;
  S.jobMade = st.made || '';
  const copy = st.action === 'copy';
  const gone = [], oldDirs = new Set();
  for (const res of st.results || []) {
    const r = rowById(res.id);
    if (!r) continue;
    if (res.status === 'done' && !copy) {
      // moved out of the scanned folder into the library: it no longer belongs in this list
      gone.push(r.id);
      oldDirs.add(r.dir);
      if (/^(cd|disc|disk)\s*[-_.]?\s*\d{1,2}\b/i.test(base(r.dir))) oldDirs.add(dirOf(r.dir)); // CD1, CD2: the album folder above
      continue;
    }
    // a copy leaves the original where it was, so the row keeps pointing at it
    if (res.status === 'error') { r.status = 'error'; r.message = res.detail; }
    else if (res.status === 'done') { r.status = 'done'; r.message = res.detail; }
    else if (r.status !== 'error') { r.message = res.detail; }
  }
  if (gone.length) {
    const mode = S.mode;
    S.movedOff = { mode, paths: gone.map((id) => (before && before.get(id)) || rowById(id).path) };
    S.rows[mode] = S.rows[mode].filter((r) => !gone.includes(r.id));
    // a folder that was added and has now moved as a whole: stop scanning it
    S.sources[mode] = S.sources[mode].filter((x) => !oldDirs.has(x.path));
    api('remove', { ids: gone }).catch(() => {});
  }
  return st.results || [];
}

// keep listed paths in step after a file or folder moved (in any tab)
function remapPaths(from, to, reset) {
  for (const mode of Object.keys(S.sources)) {
    for (const x of S.sources[mode]) {
      if (x.path === from) x.path = to;
      else if (x.path.startsWith(from + '/') || x.path.startsWith(from + '\\')) x.path = to + x.path.slice(from.length);
    }
  }
  for (const mode of Object.keys(S.rows)) {
    for (const r of S.rows[mode]) {
      if (r.path === from) {
        r.path = to; r.name = base(to); r.dir = dirOf(to);
        if (reset) { r.newName = ''; r.status = ''; r.message = ''; }
      } else if (r.path.startsWith(from + '/') || r.path.startsWith(from + '\\')) {
        r.path = to + r.path.slice(from.length); r.dir = dirOf(r.path);
      }
    }
  }
}
function cleanTags(t) {
  t = t || {};
  // the editable fields, plus what the lookup found that isn't shown (album artist, disc, totals)
  return { artist: String(t.artist || '').trim(), album: String(t.album || '').trim(), title: String(t.title || '').trim(),
    genre: String(t.genre || '').trim(), track: parseInt(t.track, 10) || 0, year: parseInt(t.year, 10) || 0,
    albumArtist: String(t.albumArtist || '').trim(), disc: parseInt(t.disc, 10) || 0,
    trackTotal: parseInt(t.trackTotal, 10) || 0, discTotal: parseInt(t.discTotal, 10) || 0 };
}
$('btnRename').onclick = rename;

// ---------- clear metadata ----------
const CLEARABLE = ['.mp4', '.m4v', '.mov', '.m4a', '.m4b', '.3gp', '.mkv', '.mka', '.mk3d', '.webm', '.avi', '.mp3', '.aac', '.flac', '.ogg', '.oga', '.opus'];
async function stripMeta() {
  const todo = rows().filter((r) => r.checked);
  if (!todo.length) return;
  const ok = todo.filter((r) => CLEARABLE.includes((r.ext || '').toLowerCase()));
  const other = todo.length - ok.length;
  if (!ok.length) { toast('Metadata can only be cleared from MP4, MOV, MKV, WebM, AVI, MP3, FLAC, M4A, OGG and Opus files.', true); return; }
  const titled = ok.filter((r) => r.inside).length;
  let body = `<p>Remove titles, comments and tags stored inside <b>${ok.length}</b> file${ok.length === 1 ? '' : 's'}`;
  body += titled ? `, including ${titled} odd title${titled === 1 ? '' : 's'} shown under the file names.</p>` : '.</p>';
  if (S.mode === 'music') body += '<p>Music files lose all their tags. You can write fresh ones with <b>Look up</b> and <b>Rename</b> (with Write tags on).</p>';
  body += `<label class="check"><input type="checkbox" id="cfKeepArt" ${S.settings.keepCoverArt !== false ? 'checked' : ''}> Keep cover art</label>`;
  if (other) body += `<p>${other} file${other === 1 ? ' is' : 's are'} a type this can't change and will be left alone.</p>`;
  body += '<p>The audio and video aren\'t touched and file names don\'t change. <b>This can\'t be undone.</b></p>';
  if (!(await confirmBox('Clear metadata?', body, 'Clear metadata', 'clear'))) return;
  const keepArt = $('cfKeepArt').checked;
  if (keepArt !== (S.settings.keepCoverArt !== false)) { S.settings.keepCoverArt = keepArt; api('settings', S.settings).catch(() => {}); }
  busy(true, 'Clearing metadata…');
  try {
    const { results } = await api('clear', { ids: ok.map((r) => r.id), keepArt });
    let done = 0, bad = 0;
    for (const res of results || []) {
      const r = rowById(res.id);
      if (!r) continue;
      if (res.status === 'error') { bad++; r.status = 'error'; r.message = res.detail; continue; }
      done++;
      r.inside = '';
      r.status = 'done'; r.message = res.detail;
      if (res.tags) { r.tags = { ...res.tags }; r.orig = { ...res.tags }; }
    }
    setStatus(`Cleared metadata from ${done} file${done === 1 ? '' : 's'}${bad ? `, ${bad} failed` : ''}`);
    if (bad) toast(`${bad} file${bad === 1 ? '' : 's'} couldn't be changed. Hover the red status to see why.`, true);
    else toast('Metadata cleared.');
  } catch (e) {
    toast(e.message, true);
  } finally {
    busy(false);
    render();
  }
}
$('btnStrip').onclick = stripMeta;

$('btnUndo').onclick = async () => {
  if (!(await confirmBox('Undo the last rename?', '<p>The files renamed last time get their old names back. Tag changes stay as they are.</p>', 'Undo', 'undo'))) return;
  busy(true, 'Undoing…');
  try {
    const res = await api('undo', {});
    for (const m of res.moves || []) remapPaths(m.to, m.from, true);
    if (S.movedOff) { // files taken off the list when they moved to the library are back: list them again
      const { mode, paths } = S.movedOff;
      S.movedOff = null;
      try {
        const back = await api('add', { paths, recursive: false, mode, skipMissing: true });
        S.rows[mode] = S.rows[mode].concat(newRows(back.items));
      } catch (e) { /* Refresh will find them */ }
    }
    if (res.errors && res.errors.length) toast(`Put back ${res.restored}. Couldn't undo: ${res.errors.join('; ')}`, true);
    else toast(`Put back ${res.restored} name${res.restored === 1 ? '' : 's'}.`);
    setStatus('Undo finished');
    refreshPlan();
  } catch (e) {
    toast(e.message, true);
  } finally {
    busy(false);
    render();
  }
};

$('btnClear').onclick = () => {
  if (S.mode === 'tv' && S.ordering) closeOrder(false);
  const ids = rows().map((r) => r.id);
  S.rows[S.mode] = [];
  S.sources[S.mode] = []; S.dropped[S.mode] = []; // Refresh starts afresh (or from the start-up folder)
  api('remove', { ids }).catch(() => {});
  render();
  setStatus('List cleared. No files were changed.');
};

// ---------- modes and sources ----------
function fillSources() {
  const sel = $('source');
  const order = ((S.settings.sourceOrder || {})[S.mode] || []).filter((e) => e.on && hasKey(e.id)).map((e) => SOURCE_NAMES[e.id] || e.id);
  sel.innerHTML = `<option value="auto">Preferred order</option>` +
    SOURCES[S.mode].map(([v, t]) => `<option value="${v}">Only ${esc(t)}</option>`).join('');
  sel.title = order.length ? 'Preferred order: ' + order.join(' → ') : 'No sources are switched on in Settings > Look-up order';
  const want = S.mode === 'tv' ? S.settings.tvSource : S.mode === 'movie' ? S.settings.movieSource : S.settings.musicSource;
  sel.value = SOURCES[S.mode].some(([v]) => v === want) ? want : 'auto';
}
document.querySelectorAll('.modes button').forEach((b) => {
  b.onclick = () => {
    S.mode = b.dataset.mode;
    document.querySelectorAll('.modes button').forEach((x) => x.classList.toggle('on', x === b));
    fillSources();
    render();
    refreshPlan();
  };
});
$('source').onchange = async () => {
  if (S.mode === 'tv') S.settings.tvSource = $('source').value;
  if (S.mode === 'movie') S.settings.movieSource = $('source').value;
  if (S.mode === 'music') S.settings.musicSource = $('source').value;
  try { await api('settings', S.settings); } catch (e) { /* ignore */ }
};
$('recursive').onchange = () => { S.settings.recursive = $('recursive').checked; api('settings', S.settings).catch(() => {}); };
$('writeTags').onchange = () => { S.settings.writeTags = $('writeTags').checked; api('settings', S.settings).catch(() => {}); updateCounts(); };

// ---------- settings ----------
const FIELDS = ['tmdbKey', 'tvdbKey', 'tvdbPin', 'omdbKey', 'mbContact', 'language', 'tvTemplate', 'movieTemplate', 'musicTemplate', 'osKey', 'osUser', 'junkList', 'editionStyle'];
const CHECKS = ['articleLast', 'renameSidecars', 'alwaysAsk', 'renameSeasonFolders', 'renameMovieFolders', 'renameAlbumFolders', 'clearOnRename', 'renameMovieSubs', 'subsCheck', 'removeMusicArt', 'clearMusicOnRename'];
$('btnSettings').onclick = async () => {
  $('testResults').hidden = true;
  for (const f of FIELDS) $('s_' + f).value = S.settings[f] || '';
  for (const f of CHECKS) $('s_' + f).checked = !!S.settings[f];
  ORDER = JSON.parse(JSON.stringify(S.settings.sourceOrder || {}));
  $('s_osPass').value = '';
  $('s_osPass').placeholder = S.settings.osPassSet ? 'Saved (type to change)' : '';
  for (const m of ['tv', 'movie', 'music']) $(`junk_${m}`).checked = !!(S.settings.junk || {})[m];
  for (const m of ['tv', 'movie', 'music']) $(`start_${m}`).value = (S.settings.startFolders || {})[m] || '';
  drawLangs(S.settings.subLangs || []);
  $('s_removeEmpty').checked = !S.settings.keepEmptyDirs;
  pendingShowAgain = false;
  drawSkipped();
  for (const m of ['tv', 'movie', 'music']) {
    const o = orgOpt(m);
    $(`org_${m}_action`).value = o.action || '';
    $(`org_${m}_path`).value = o.path || '';
    updateOrgEg(m);
  }
  $('org_music_discs').checked = !!orgOpt('music').discFolders;
  $('org_music_singles').checked = !!orgOpt('music').singlesFolder;
  $('org_music_singles_nonum').checked = !!orgOpt('music').singlesNoNumber;
  $('org_music_singles_artist').checked = !!orgOpt('music').singlesArtistSong;
  singlesBoxes();
  setMusicLayout(S.settings.albumFolder || '{artist} - {album}', orgOpt('music').artistFolder);
  drawOrder();
  try {
    const bundled = await api('bundled', null, 'GET');
    BUNDLED = bundled;
    drawOrder();
    const note = (k, el) => {
      const field = $(el).closest('.field');
      let n = field.querySelector('.bundled-note');
      if (bundled[k]) {
        if (!n) { n = document.createElement('small'); n.className = 'bundled-note'; field.appendChild(n); }
        n.textContent = '✓ A key is already built into this copy. Leave blank to use it, or enter your own to override.';
      } else if (n) n.remove();
    };
    note('tmdb', 's_tmdbKey'); note('tvdb', 's_tvdbKey'); note('omdb', 's_omdbKey');
  } catch (e) { /* ignore */ }
  $('settings').hidden = false;
};
$('stCancel').onclick = () => ($('settings').hidden = true);

// ---------- after renaming ----------
function updateOrgEg(m) {
  const p = $(`org_${m}_path`).value.trim();
  const row = $(`org_${m}_path`).closest('.org-row');
  row.querySelector('.org-eg span').textContent = p || ({ tv: 'TV folder', movie: 'Movies folder', music: 'Music folder' })[m];
  row.querySelector('.org-eg').style.visibility = $(`org_${m}_action`).value ? 'visible' : 'hidden';
  if (m === 'music') { // the album folder names apply either way
    row.querySelector('.org-eg').style.visibility = 'visible';
    if (!$('org_music_action').value) row.querySelector('.org-eg span').textContent = 'e.g. Downloads';
    drawAlbumEg();
  }
}
// music folders: "Artist - Album" or "Artist\\Album", with or without the year
function musicLayout() { return { nested: $('ml_nested').checked, year: $('org_music_year').checked }; }
function albumTmpl() { const l = musicLayout(); return (l.nested ? '{album}' : '{artist} - {album}') + (l.year ? ' ({year})' : ''); }
function setMusicLayout(tmpl, artistFolder) {
  const nested = !!artistFolder || !/\{artist\}/.test(tmpl || '{artist}');
  $('ml_nested').checked = nested;
  $('ml_flat').checked = !nested;
  $('org_music_year').checked = /\{year\}/.test(tmpl || '');
  drawAlbumEg();
}
function fillAlbum(t, a) {
  return t.replace(/\{artist\}/g, a.artist).replace(/\{album\}/g, a.album).replace(/\{year\}/g, a.year).replace(/\{genre\}/g, a.genre)
    .replace(/[\\/]/g, ' ').replace(/\(\)|\[\]/g, '').replace(/\s+/g, ' ').replace(/^[\s\-_.]+|[\s\-_.]+$/g, '');
}
function drawAlbumEg() {
  const a = { artist: 'Fleetwood Mac', album: 'Rumours', year: '1979', genre: 'Rock' };
  const folder = (musicLayout().nested ? 'Fleetwood Mac\\' : '') + fillAlbum(albumTmpl(), a);
  $('musicEg').textContent = folder + '\\01 - Second Hand News.flac';
}
for (const id of ['ml_flat', 'ml_nested', 'org_music_year']) $(id).onchange = drawAlbumEg;
for (const m of ['tv', 'movie', 'music']) {
  $(`org_${m}_path`).addEventListener('input', () => updateOrgEg(m));
  $(`org_${m}_action`).addEventListener('change', () => updateOrgEg(m));
  $(`org_${m}_browse`).onclick = async () => {
    try {
      const { paths } = await api('pick', { kind: 'folder', mode: m });
      if (paths && paths[0]) { $(`org_${m}_path`).value = paths[0]; updateOrgEg(m); }
    } catch (e) { toast(e.message, true); $(`org_${m}_path`).focus(); }
  };
}

// ---------- look-up order editor ----------
let ORDER = {};
function formKeys() {
  const st = { ...S.settings };
  for (const f of FIELDS) st[f] = $('s_' + f).value.trim();
  return st;
}
function drawOrder() {
  const st = formKeys();
  for (const mode of ['tv', 'movie', 'music']) {
    const ol = $('ord_' + mode);
    ol.innerHTML = (ORDER[mode] || []).map((e, i) => {
      const need = !hasKey(e.id, st) ? `<small>needs a key</small>` : '';
      return `<li draggable="true" data-mode="${mode}" data-i="${i}" class="${e.on ? '' : 'off'}">
        <span class="grip" aria-hidden="true">⋮⋮</span>
        <input type="checkbox" data-on ${e.on ? 'checked' : ''} title="Use this source" aria-label="Use ${esc(SOURCE_NAMES[e.id])}">
        <span class="nm">${esc(SOURCE_NAMES[e.id] || e.id)}${need}</span>
        <button class="ghost" data-up ${i === 0 ? 'disabled' : ''} title="Move up" aria-label="Move up">↑</button>
        <button class="ghost" data-down ${i === ORDER[mode].length - 1 ? 'disabled' : ''} title="Move down" aria-label="Move down">↓</button></li>`;
    }).join('');
  }
}
function moveOrder(mode, from, to) {
  const list = ORDER[mode];
  if (to < 0 || to >= list.length || from === to) return;
  const [e] = list.splice(from, 1);
  list.splice(to, 0, e);
  drawOrder();
}
let dragFrom = null;
document.querySelector('.order-grid').addEventListener('click', (e) => {
  const li = e.target.closest('li');
  if (!li) return;
  const mode = li.dataset.mode, i = +li.dataset.i;
  if (e.target.closest('[data-up]')) moveOrder(mode, i, i - 1);
  else if (e.target.closest('[data-down]')) moveOrder(mode, i, i + 1);
});
document.querySelector('.order-grid').addEventListener('change', (e) => {
  const li = e.target.closest('li');
  if (li && e.target.matches('[data-on]')) { ORDER[li.dataset.mode][+li.dataset.i].on = e.target.checked; drawOrder(); }
});
document.querySelector('.order-grid').addEventListener('dragstart', (e) => {
  const li = e.target.closest('li');
  if (!li) return;
  dragFrom = { mode: li.dataset.mode, i: +li.dataset.i };
  li.classList.add('dragging');
  e.dataTransfer.effectAllowed = 'move';
  e.dataTransfer.setData('text/plain', li.dataset.i);
});
document.querySelector('.order-grid').addEventListener('dragover', (e) => {
  const li = e.target.closest('li');
  if (!li || !dragFrom || li.dataset.mode !== dragFrom.mode) return;
  e.preventDefault();
  document.querySelectorAll('.order li.over').forEach((x) => x.classList.remove('over'));
  li.classList.add('over');
});
document.querySelector('.order-grid').addEventListener('drop', (e) => {
  const li = e.target.closest('li');
  if (!li || !dragFrom || li.dataset.mode !== dragFrom.mode) return;
  e.preventDefault();
  moveOrder(dragFrom.mode, dragFrom.i, +li.dataset.i);
  dragFrom = null;
});
document.querySelector('.order-grid').addEventListener('dragend', () => {
  dragFrom = null;
  document.querySelectorAll('.order li').forEach((x) => x.classList.remove('dragging', 'over'));
});
// key boxes change which sources are usable
for (const f of ['tmdbKey', 'tvdbKey', 'omdbKey']) $('s_' + f).addEventListener('input', () => drawOrder());
$('stTest').onclick = async () => {
  const form = { ...S.settings };
  for (const f of FIELDS) form[f] = $('s_' + f).value.trim();
  const ul = $('testResults');
  ul.hidden = false;
  ul.innerHTML = '<li><span class="spinner"></span><span class="src">Testing…</span><span class="det">This can take up to 20 seconds.</span></li>';
  $('stTest').disabled = true;
  try {
    const { results } = await api('testsources', form);
    const icon = { ok: '✓', fail: '✗', skip: '–' };
    ul.innerHTML = (results || []).map((r) => `<li><span class="ic ${r.status}">${icon[r.status] || ''}</span><span class="src">${esc(r.source)}</span><span class="det">${esc(r.detail)}</span></li>`).join('');
  } catch (e) {
    ul.innerHTML = `<li><span class="ic fail">✗</span><span class="src">Test</span><span class="det">${esc(e.message)}</span></li>`;
  } finally {
    $('stTest').disabled = false;
  }
};
$('stSave').onclick = async () => {
  const next = { ...S.settings };
  for (const f of FIELDS) next[f] = $('s_' + f).value.trim();
  for (const f of CHECKS) next[f] = $('s_' + f).checked;
  next.sourceOrder = ORDER;
  next.skipConfirm = pendingShowAgain ? {} : (S.settings.skipConfirm || {});
  next.keepEmptyDirs = !$('s_removeEmpty').checked;
  pendingShowAgain = false;
  next.osPass = $('s_osPass').value; // empty keeps the saved password
  next.junk = { tv: $('junk_tv').checked, movie: $('junk_movie').checked, music: $('junk_music').checked };
  next.startFolders = { tv: $('start_tv').value.trim(), movie: $('start_movie').value.trim(), music: $('start_music').value.trim() };
  const ticked = [...document.querySelectorAll('#langGrid input')].filter((c) => c.checked).map((c) => c.value);
  if (!ticked.length) { toast('Tick at least one subtitle language.', true); return; }
  next.subLangs = ticked.length === SUB_LANGS.length ? [] : ticked; // all ticked = search every language
  if (!next.junkList.trim() && Object.values(next.junk).some(Boolean)) {
    toast('The junk list is empty. Add some file patterns or press Reset list.', true);
    return;
  }
  next.organise = {};
  for (const m of ['tv', 'movie', 'music']) {
    const path = $(`org_${m}_path`).value.trim().replace(/^["']+|["']+$/g, '').trim(); // "Copy as path" quotes
    $(`org_${m}_path`).value = path;
    next.organise[m] = { action: $(`org_${m}_action`).value, path };
    if (next.organise[m].action && !next.organise[m].path) {
      toast(`Choose a library folder for ${({ tv: 'TV Shows', movie: 'Movies', music: 'Music' })[m]}, or set it to leave files where they are.`, true);
      return;
    }
  }
  next.organise.music.artistFolder = musicLayout().nested;
  next.organise.music.discFolders = $('org_music_discs').checked;
  next.organise.music.singlesFolder = $('org_music_singles').checked;
  next.organise.music.singlesNoNumber = $('org_music_singles_nonum').checked;
  next.organise.music.singlesArtistSong = $('org_music_singles_artist').checked;
  next.albumFolder = albumTmpl();
  try {
    S.settings = await api('settings', next);
    $('settings').hidden = true;
    fillSources();
    refreshPlan();
    toast('Settings saved');
  } catch (e) {
    toast(e.message, true);
  }
};

// ---------- theme (follow Windows dark mode + accent colour) ----------
function applyAccent(hex) {
  if (!/^#[0-9a-f]{6}$/i.test(hex || '')) return;
  const r = parseInt(hex.slice(1, 3), 16), g = parseInt(hex.slice(3, 5), 16), b = parseInt(hex.slice(5, 7), 16);
  const lum = (0.299 * r + 0.587 * g + 0.114 * b) / 255;
  document.documentElement.style.setProperty('--accent', hex);
  document.documentElement.style.setProperty('--accent-ink', lum > 0.6 ? '#1a1a1a' : '#ffffff');
}
// re-apply if Windows switches between light and dark while the app is open
matchMedia('(prefers-color-scheme: dark)').addEventListener('change', () => applyTheme());
async function applyTheme() {
  let dark = matchMedia('(prefers-color-scheme: dark)').matches; // fallback if the OS read fails
  try {
    const t = await api('theme', null, 'GET');
    if (typeof t.dark === 'boolean') dark = t.dark;
    if (t.accent) applyAccent(t.accent);
    if (t.version) { const el = $('version'); if (el) el.textContent = 'v' + t.version; }
  } catch (e) { /* use the CSS fallback */ }
  document.documentElement.classList.toggle('dark', dark);
}

// ---------- clean shutdown so the app doesn't linger in the background ----------
function quitBeacon() {
  try { navigator.sendBeacon('/api/quit?t=' + encodeURIComponent(TOKEN)); } catch (e) { /* ignore */ }
}
addEventListener('pagehide', quitBeacon);
addEventListener('beforeunload', quitBeacon);

// ---------- subtitles (OpenSubtitles) ----------
const VIDEO_EXT = ['.mkv', '.mp4', '.avi', '.m4v', '.mov', '.wmv', '.ts', '.m2ts', '.webm', '.mpg', '.mpeg', '.flv', '.divx', '.ogm', '.vob', '.rmvb', '.3gp'];
const isVideo = (r) => VIDEO_EXT.includes((r.ext || '').toLowerCase());
let langNames = null;
try { langNames = new Intl.DisplayNames(['en'], { type: 'language' }); } catch (e) { /* codes only */ }
function langName(code) {
  if (!code) return 'Unknown language';
  try { const n = langNames && langNames.of(code); if (n && n.toLowerCase() !== code.toLowerCase()) return n; } catch (e) { /* not a code */ }
  return code;
}
const SHOW_IN = /Windows/.test(navigator.userAgent) ? 'Show in Explorer' : 'Show in folder';
function keepQuery(r, res) {
  r.setNote = res.setNote || ''; r.setWarn = !!res.setWarn;
  r.showId = res.showId || '';
  r.codes = res.codes || '';
  r.was = ''; r.orderNote = '';
  r.q = { query: res.query || r.show || '', year: res.qyear || res.showYear || 0, season: res.season || 0, episode: res.episode || 0 };
}
function subsQuery(r) {
  const q = r.q || { query: S.mode === 'tv' ? r.show || '' : '', year: 0, season: r.season || 0, episode: 0 };
  return { id: r.id, query: q.query, year: q.year, season: S.mode === 'tv' ? q.season : 0, episode: S.mode === 'tv' ? q.episode : 0,
    source: r.source || '', mediaId: r.showId || '' };
}
function subsLine(r) {
  if (S.mode === 'music' || !r.subs) return '';
  const s = r.subs;
  if (s.busy) return '<div class="subsline"><span class="spinner"></span>Checking subtitles…</div>';
  if (s.error) return `<div class="subsline" title="${esc(s.error)}">Subtitles: couldn't check (${esc(s.error.length > 60 ? s.error.slice(0, 60) + '…' : s.error)}) <button class="link" data-subs>Try again</button></div>`;
  let h = '<div class="subsline">';
  if (!s.matching) h += `<span>No matching subtitles${s.options.length ? ` (${s.options.length} for other releases)` : ''}</span>`;
  else {
    const langs = s.langs.slice(0, 4).join(', ') + (s.langs.length > 4 ? ` +${s.langs.length - 4}` : '');
    h += `<span>💬 ${s.matching} subtitle${s.matching === 1 ? '' : 's'} fit (${esc(langs)})</span>`;
  }
  if (s.fpoLangs.length) h += `<span class="fpo" title="Subtitles for just the foreign-language parts. The film may need these even in your own language.">Foreign-parts subtitle available (${esc(s.fpoLangs.map(langName).join(', '))}) — may be needed</span>`;
  if (s.saved) h += `<span class="saved">✓ ${s.saved} saved</span>`;
  if (s.options.length) h += '<button class="link" data-subs>Choose…</button>';
  return h + '</div>';
}
function osReady() { return !!(S.settings.osKey || '').trim(); }

// after a look-up: check each matched video, one at a time (OpenSubtitles limits the pace)
async function checkSubs(ids) {
  if (S.mode === 'music' || !S.settings.subsCheck || !osReady()) return;
  const list = ids.map(rowById).filter((r) => r && isVideo(r) && (r.status === 'ok' || r.status === 'warn') && r.q && r.q.query);
  for (const [i, r] of list.entries()) {
    if (S.cancel) break;
    progress(`Checking subtitles: ${i + 1} of ${list.length}`);
    const ok = await searchSubsFor(r);
    if (ok === 'stop') break;
  }
}
async function searchSubsFor(r) {
  r.subs = { busy: true };
  render();
  try {
    r.subs = await api('subs/search', subsQuery(r));
    return true;
  } catch (e) {
    if (e.message === 'Stopped') { r.subs = null; return 'stop'; }
    r.subs = { error: e.message };
    // a bad key or the daily limit affects every file: say it once and stop
    if (/key|limit|quota|401|403|429|sign/i.test(e.message)) { toast('OpenSubtitles: ' + e.message, true); return 'stop'; }
    return false;
  } finally {
    render();
  }
}

let SB = null; // the open subtitle picker
async function openSubs(id) {
  const r = rowById(id);
  if (!r || S.busy) return;
  if (!osReady()) { toast('Add an OpenSubtitles API key in Settings to find subtitles.', true); return; }
  if (!r.subs || r.subs.error) {
    busy(true, 'Checking subtitles…');
    try { await searchSubsFor(r); } finally { busy(false); }
    if (!r.subs || r.subs.error) return;
  }
  SB = { r, picked: new Set(), results: {} };
  $('sbOther').checked = !r.subs.matching;
  drawSubs();
  $('subsDlg').hidden = false;
}
function drawSubs() {
  const { r } = SB;
  const s = r.subs;
  const fps = s.fps ? `${(+s.fps).toFixed(3).replace(/\.?0+$/, '')} fps` : 'frame rate unknown';
  $('sbTitle').textContent = 'Subtitles for ' + (r.newName || stem(r.name));
  $('sbSub').innerHTML = `${esc(r.name)} · ${fps}${s.duration ? ' · ' + clockOf(s.duration) : ''}. Subtitles that fit this frame rate (or were made for this exact file) are listed first.`;
  const flag = $('sbFlag');
  flag.hidden = !s.fpoLangs.length;
  flag.innerHTML = s.fpoLangs.length ? `<b>Foreign-parts subtitles are available</b> (${esc(s.fpoLangs.map(langName).join(', '))}). These only cover dialogue in another language, like signs or a scene in Russian, and may be needed even if you watch without subtitles. They're saved as “.forced” so players can show them automatically.` : '';
  const showAll = $('sbOther').checked;
  const opts = s.options.filter((o) => showAll || ['exact', 'fps', 'unknown'].includes(o.fit));
  const groups = new Map();
  for (const o of opts) {
    const k = o.language || '';
    if (!groups.has(k)) groups.set(k, []);
    groups.get(k).push(o);
  }
  // languages with foreign-parts subtitles first, then the most common
  const keys = [...groups.keys()].sort((a, b) => (s.fpoLangs.includes(b) - s.fpoLangs.includes(a)) || groups.get(b).length - groups.get(a).length || a.localeCompare(b));
  let h = '';
  for (const k of keys) {
    h += `<h5>${esc(langName(k))} <span class="badge">${groups.get(k).length}</span></h5>`;
    for (const o of groups.get(k)) {
      const b = [];
      if (o.fit === 'exact') b.push('<span class="badge good" title="Made for this exact file">Exact match</span>');
      else if (o.fit === 'fps') b.push(`<span class="badge good">${(+o.fps).toFixed(3).replace(/\.?0+$/, '')} fps</span>`);
      else if (o.fit === 'unknown') b.push('<span class="badge" title="OpenSubtitles doesn\'t list a frame rate">fps not listed</span>');
      else if (o.fit === 'otherfps') b.push(`<span class="badge bad" title="Made for a different frame rate, so timings will drift">${(+o.fps).toFixed(3).replace(/\.?0+$/, '')} fps</span>`);
      else if (o.fit === 'multicd') b.push(`<span class="badge bad" title="Split for a ${o.cds}-file release">${o.cds} parts</span>`);
      if (o.fpo) b.push('<span class="badge fpo">Foreign parts only</span>');
      if (o.hi) b.push('<span class="badge" title="Hearing impaired: includes sound descriptions">HI / SDH</span>');
      if (o.mt) b.push('<span class="badge bad">Machine translated</span>');
      if (o.ai) b.push('<span class="badge bad">AI translated</span>');
      if (o.trusted) b.push('<span class="badge good">Trusted uploader</span>');
      const res = SB.results[o.fileId];
      const dim = !['exact', 'fps', 'unknown'].includes(o.fit);
      h += `<label class="sbopt${dim ? ' dim' : ''}">
        <input type="checkbox" data-fid="${o.fileId}" ${SB.picked.has(o.fileId) ? 'checked' : ''} ${res && res.status !== 'error' ? 'disabled' : ''}>
        <span class="rel" title="${esc(o.release || o.fileName || '')}">${esc(o.release || o.fileName || 'Untitled')}</span>
        <span class="dl">${(o.downloads || 0).toLocaleString()} downloads</span>
        <span class="badges">${b.join('')}</span>
        ${res ? `<span class="res ${res.status}">${esc(res.detail)}</span>` : ''}
      </label>`;
    }
  }
  if (!opts.length) h = `<p class="hint" style="padding:14px">${s.options.length ? 'None fit this file. Tick the box above to see the others.' : 'OpenSubtitles has nothing for this file.'}</p>`;
  $('sbList').innerHTML = h;
  $('sbGet').disabled = !SB.picked.size;
  $('sbGet').textContent = SB.picked.size > 1 ? `Download ${SB.picked.size}` : 'Download';
}
const clockOf = (t) => { t = Math.round(t); const h = Math.floor(t / 3600), m = Math.floor(t / 60) % 60, s = t % 60; return h ? `${h}:${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}` : `${m}:${String(s).padStart(2, '0')}`; };
$('sbList').addEventListener('change', (e) => {
  const cb = e.target.closest('[data-fid]');
  if (!cb) return;
  const id = +cb.dataset.fid;
  if (cb.checked) SB.picked.add(id); else SB.picked.delete(id);
  $('sbGet').disabled = !SB.picked.size;
  $('sbGet').textContent = SB.picked.size > 1 ? `Download ${SB.picked.size}` : 'Download';
});
$('sbOther').onchange = () => drawSubs();
$('sbClose').onclick = () => { $('subsDlg').hidden = true; SB = null; render(); };
$('sbGet').onclick = async () => {
  if (!SB || !SB.picked.size) return;
  const { r } = SB;
  const picks = r.subs.options.filter((o) => SB.picked.has(o.fileId)).map((o) => ({ fileId: o.fileId, language: o.language, fpo: !!o.fpo, hi: !!o.hi }));
  $('sbGet').disabled = true;
  $('sbGet').innerHTML = '<span class="spinner"></span>Downloading…';
  try {
    const { results, remaining } = await api('subs/download', { id: r.id, picks });
    for (const res of results || []) {
      SB.results[res.fileId] = res;
      if (res.status !== 'error') r.subs.saved = (r.subs.saved || 0) + 1;
    }
    SB.picked.clear();
    $('sbLeft').textContent = remaining >= 0 ? `${remaining} download${remaining === 1 ? '' : 's'} left today` : '';
    const bad = (results || []).filter((x) => x.status === 'error');
    if (bad.length) toast(bad[0].detail, true);
    refreshPlan();
  } catch (e) {
    toast(e.message, true);
  } finally {
    if (SB) drawSubs();
  }
};
// languages OpenSubtitles offers
const SUB_LANGS = ['af', 'ar', 'hy', 'az', 'eu', 'be', 'bn', 'bs', 'br', 'bg', 'my', 'ca', 'zh-CN', 'zh-TW', 'hr', 'cs', 'da', 'nl', 'en', 'eo',
  'et', 'fi', 'fr', 'gl', 'ka', 'de', 'el', 'he', 'hi', 'hu', 'is', 'id', 'ga', 'it', 'ja', 'kn', 'kk', 'km', 'ko', 'ku', 'lv', 'lt', 'lb', 'mk',
  'ms', 'ml', 'mr', 'mn', 'ne', 'no', 'oc', 'fa', 'pl', 'pt-PT', 'pt-BR', 'ro', 'ru', 'sr', 'si', 'sk', 'sl', 'so', 'es', 'sw', 'sv', 'tl', 'ta',
  'te', 'th', 'tr', 'uk', 'ur', 'uz', 'vi', 'cy'];
function langLabel(c) {
  if (c === 'pt-PT') return 'Portuguese (Portugal)';
  if (c === 'pt-BR') return 'Portuguese (Brazil)';
  if (c === 'zh-CN') return 'Chinese (simpl.)';
  if (c === 'zh-TW') return 'Chinese (trad.)';
  return langName(c);
}
function drawLangs(on) {
  const all = !on.length;
  const set = new Set(on.map((x) => x.toLowerCase()));
  const list = SUB_LANGS.slice().sort((a, b) => langLabel(a).localeCompare(langLabel(b)));
  $('langGrid').innerHTML = list.map((c) => `<label title="${esc(langLabel(c))} (${c})"><input type="checkbox" value="${c}" ${all || set.has(c.toLowerCase()) ? 'checked' : ''}> ${esc(langLabel(c))}</label>`).join('');
  $('langFilter').value = '';
  countLangs();
}
function countLangs() {
  const n = [...document.querySelectorAll('#langGrid input')].filter((c) => c.checked).length;
  $('langCount').textContent = n === SUB_LANGS.length ? 'All languages' : `${n} of ${SUB_LANGS.length} ticked`;
}
$('langGrid').addEventListener('change', countLangs);
$('langAll').onclick = () => { document.querySelectorAll('#langGrid label:not([hidden]) input').forEach((c) => (c.checked = true)); countLangs(); };
$('langNone').onclick = () => { document.querySelectorAll('#langGrid label:not([hidden]) input').forEach((c) => (c.checked = false)); countLangs(); };
$('langFilter').oninput = () => {
  const q = $('langFilter').value.trim().toLowerCase();
  document.querySelectorAll('#langGrid label').forEach((l) => (l.hidden = !!q && !l.textContent.toLowerCase().includes(q) && !l.title.toLowerCase().startsWith(q)));
};
document.querySelectorAll('[data-startbrowse]').forEach((b) => {
  b.onclick = async () => {
    const m = b.dataset.startbrowse;
    try {
      const { paths } = await api('pick', { kind: 'folder', mode: m });
      if (paths && paths[0]) $(`start_${m}`).value = paths[0];
    } catch (e) { toast(e.message, true); $(`start_${m}`).focus(); }
  };
});

$('junkReset').onclick = async () => {
  try { const d = await api('junkdefault', null, 'GET'); $('s_junkList').value = d.list; } catch (e) { toast(e.message, true); }
};

// ---------- episode order ----------
// shows in the TV list that have been looked up, with their rows
function orderShows() {
  const m = new Map();
  for (const r of S.rows.tv) {
    if (!r.showId || !r.source) continue;
    const k = r.source + '|' + r.showId;
    if (!m.has(k)) m.set(k, { key: k, source: r.source, show: r.showId, name: r.show || '', rows: [] });
    const g = m.get(k);
    g.rows.push(r);
    if (!g.name && r.show) g.name = r.show;
  }
  return [...m.values()];
}
const ORDER_KEEP = ['newName', 'status', 'message', 'season', 'codes', 'was', 'orderNote', 'nameEdited', 'show', 'showYear', 'q', 'subs'];
async function openOrder() {
  if (S.ordering || S.busy) return;
  const shows = orderShows();
  if (!shows.length) return;
  S.ordering = { shows, saved: new Map(), sel: S.orderSel || (S.orderSel = {}), selBefore: JSON.stringify(S.orderSel || {}) };
  for (const r of S.rows.tv) S.ordering.saved.set(r.id, Object.fromEntries(ORDER_KEEP.map((k) => [k, r[k]])));
  $('orderBar').hidden = false;
  $('obNote').textContent = '';
  $('obShows').innerHTML = shows.map((g, i) => `<div class="ob-show" data-i="${i}">
      <span class="ob-name" title="${esc(g.name)}">${esc(g.name || 'Show')}<small>${esc(SOURCE_NAMES[g.source] || g.source)} · ${g.rows.length} file${g.rows.length === 1 ? '' : 's'}</small></span>
      <label class="lbl" for="obFrom${i}">Files are numbered in</label><select id="obFrom${i}" disabled><option>Loading…</option></select>
      <label class="lbl" for="obTo${i}">Name them in</label><select id="obTo${i}" disabled><option>Loading…</option></select>
      <label class="check" title="When a file name has the episode's title, use it to find the episode (whatever the numbers say)"><input type="checkbox" id="obTitle${i}"> Use titles in file names</label>
      <div class="ob-msg" id="obMsg${i}"><span class="spinner"></span>Finding the orders ${esc(SOURCE_NAMES[g.source] || g.source)} has…</div>
    </div>`).join('');
  updateCounts();
  for (const [i, g] of shows.entries()) {
    let list = [{ id: '', name: 'Aired order' }], problem = '';
    try {
      const res = await api('orders', { source: g.source, show: g.show });
      list = res.orders && res.orders.length ? res.orders : list;
      problem = res.problem || '';
    } catch (e) { problem = e.message; }
    if (!S.ordering) return;
    g.orders = list;
    const opts = list.map((o) => `<option value="${esc(o.id)}">${esc(o.name)}</option>`).join('');
    const sel = S.ordering.sel[g.key] || { from: '', to: '', byTitle: false };
    for (const [id, v] of [['obFrom' + i, sel.from], ['obTo' + i, sel.to]]) {
      $(id).innerHTML = opts;
      $(id).value = list.some((o) => o.id === v) ? v : '';
      $(id).disabled = list.length < 2;
    }
    $('obTitle' + i).checked = !!sel.byTitle;
    const msg = $('obMsg' + i);
    if (list.length < 2) {
      msg.className = 'ob-msg warn';
      msg.textContent = problem ? `Couldn't get other orders: ${problem}` : `${SOURCE_NAMES[g.source] || g.source} lists only the aired order for this show. Other sources may have more: use Fix match to look it up on TheTVDB or TheMovieDB. “Use titles in file names” still works.`;
    } else {
      msg.className = 'ob-msg';
      msg.textContent = `${list.length} orders available. Choose, then check the names below.`;
    }
  }
}
async function applyOrder(i) {
  const g = S.ordering && S.ordering.shows[i];
  if (!g) return;
  const sel = { from: $('obFrom' + i).disabled ? '' : $('obFrom' + i).value, to: $('obTo' + i).disabled ? '' : $('obTo' + i).value, byTitle: $('obTitle' + i).checked };
  S.ordering.sel[g.key] = sel;
  const msg = $('obMsg' + i);
  msg.className = 'ob-msg';
  msg.innerHTML = '<span class="spinner"></span>Working out the names…';
  const name = (id) => ((g.orders || []).find((o) => o.id === id) || { name: 'Aired order' }).name.replace(/\s*\(\d+ episodes\)$/, '');
  try {
    const { results } = await api('reorder', { source: g.source, show: g.show, showName: g.name, ids: g.rows.map((r) => r.id), ...sel });
    if (!S.ordering) return;
    let changed = 0, bad = 0;
    for (const res of results || []) {
      const r = rowById(res.id);
      if (!r) continue;
      const before = r.newName;
      r.status = res.status; r.message = res.message || '';
      r.newName = res.newName || ''; r.nameEdited = false;
      if (res.season !== undefined) { r.season = res.season || 0; r.show = res.show || r.show; r.showYear = res.showYear || r.showYear; }
      keepQuery(r, res);
      r.subs = null;
      r.was = res.was || '';
      if (r.was) r.orderNote = `${name(sel.from)} ${r.was} → ${name(sel.to)} ${r.codes}`;
      if (r.newName !== before) changed++;
      if (res.status === 'error') bad++;
    }
    const same = sel.from === sel.to && !sel.byTitle;
    msg.textContent = same && !changed ? 'Using the same order for both: names as from Look up.' :
      `${changed} name${changed === 1 ? '' : 's'} changed${bad ? `, ${bad} couldn't be placed (see Status)` : ''}. Check them below, then Keep these names.`;
    if (bad) msg.className = 'ob-msg warn';
  } catch (e) {
    msg.className = 'ob-msg warn';
    msg.textContent = e.message;
  } finally {
    render();
  }
}
function closeOrder(keep) {
  if (!S.ordering) return;
  if (!keep) {
    S.orderSel = JSON.parse(S.ordering.selBefore);
    for (const r of S.rows.tv) {
      const s = S.ordering.saved.get(r.id);
      if (s) Object.assign(r, s);
    }
  } else {
    for (const r of S.rows.tv) r.orderNote = r.was ? r.orderNote : '';
  }
  const n = S.rows.tv.filter((r) => r.orderNote).length;
  S.ordering = null;
  $('orderBar').hidden = true;
  render();
  refreshPlan();
  setStatus(keep ? `Episode order kept${n ? ` (${n} file${n === 1 ? '' : 's'} renumbered)` : ''}. Press Rename when ready.` : 'Episode order unchanged.');
}
$('btnOrder').onclick = () => (S.ordering ? closeOrder(false) : openOrder());
$('obShows').addEventListener('change', (e) => {
  const row = e.target.closest('.ob-show');
  if (row) applyOrder(+row.dataset.i);
});
$('obKeep').onclick = () => closeOrder(true);
$('obCancel').onclick = () => closeOrder(false);

function drawSkipped() {
  const off = Object.keys(S.settings.skipConfirm || {}).filter((k) => S.settings.skipConfirm[k]);
  $('cfSkipped').textContent = off.length ? `Not asking before: ${off.map((k) => CONFIRM_NAMES[k] || k).join(', ')}` : 'All are shown';
  $('cfShowAgain').disabled = !off.length;
}
let pendingShowAgain = false; // applied when Settings is saved
$('cfShowAgain').onclick = () => { pendingShowAgain = true; $('cfSkipped').textContent = 'All will be shown (press Save)'; $('cfShowAgain').disabled = true; };

// ---------- start-up folders ----------
async function scanStartFolders() {
  const sf = S.settings.startFolders || {};
  const modes = ['tv', 'movie', 'music'].filter((m) => (sf[m] || '').trim());
  if (!modes.length) return;
  busy(true, 'Scanning start-up folders…');
  const counts = {}, problems = [];
  try {
    for (const m of modes) {
      try { counts[m] = await addQuiet([sf[m].trim()], m); } catch (e) { problems.push(`${TAB_NAMES[m]}: ${e.message}`); }
    }
  } finally {
    busy(false);
  }
  // open on a tab that has files if this one has none
  if (!rows().length) {
    const m = modes.find((x) => counts[x]);
    if (m) document.querySelector(`.modes button[data-mode="${m}"]`).click();
  }
  render();
  const found = modes.filter((m) => counts[m] !== undefined).map((m) => `${counts[m]} in ${TAB_NAMES[m]}`);
  if (found.length) setStatus('Start-up folders scanned: ' + found.join(', '));
  if (problems.length) toast('Start-up folder not found. ' + problems.join('; ') + '. Check Settings > Start-up folders.', true);
  refreshPlan();
}
const TAB_NAMES = { tv: 'TV Shows', movie: 'Movies', music: 'Music' };

// ---------- start ----------
(async function start() {
  await applyTheme();
  try { BUNDLED = await api('bundled', null, 'GET'); } catch (e) { /* none built in */ }
  try {
    S.settings = await api('settings', null, 'GET');
  } catch (e) {
    toast(e.message, true);
  }
  $('recursive').checked = S.settings.recursive !== false;
  $('writeTags').checked = S.settings.writeTags !== false;
  fillSources();
  render();
  await scanStartFolders();
  const ping = () => api('ping', {}).catch(() => {});
  ping();
  setInterval(ping, 6000); // frequent pings let the app notice quickly when the window is gone
})();

// the singles' naming boxes only mean something with the Singles folder ticked;
// "Artist - Song" has no track number anyway
function singlesBoxes() {
  const on = $('org_music_singles').checked;
  const artist = $('org_music_singles_artist').checked;
  $('org_music_singles_artist').disabled = !on;
  $('org_music_singles_nonum').disabled = !on || artist;
  if (artist) $('org_music_singles_nonum').checked = true;
  for (const id of ['org_music_singles_nonum', 'org_music_singles_artist']) $(id).closest('label').classList.toggle('dim', $(id).disabled);
}
for (const id of ['org_music_singles', 'org_music_singles_artist']) $(id).addEventListener('change', singlesBoxes);

// ---------- a TV miniseries in one file, found on the Movies tab ----------
// No film found, but the name has a year: it may be a whole miniseries ("Stephen King's
// IT (1990)", two parts in one file). If a TV source lists one, the file moves to the TV
// Shows tab, matched there as all of its episodes.
async function findMiniseries(ids) {
  let moved = 0;
  for (const id of ids) {
    if (S.cancel) break;
    const r = S.rows.movie.find((x) => x.id === id);
    if (!r || r.status === 'skip' || (r.newName && r.status !== 'error')) continue;
    if (!/(?:19|20)\d\d/.test(r.name)) continue;
    progress(`Checking whether ${r.name} is a TV miniseries…`);
    let found;
    try { found = await api('minicheck', { id }); } catch (e) { continue; }
    if (!found || !found.found) continue;
    S.rows.movie = S.rows.movie.filter((x) => x.id !== id);
    if (!S.rows.tv.some((x) => x.id === id)) S.rows.tv.push(r);
    const label = `${found.hit.name}${found.hit.year ? ` (${found.hit.year})` : ''}`;
    try {
      const m = await api('match', { mode: 'tv', source: found.source, hit: found.hit, ids: [id] });
      const res = (m.results || [])[0];
      if (res) {
        r.status = res.status === 'error' ? 'error' : 'warn';
        r.message = res.status === 'error' ? res.message : `The TV miniseries ${label}, ${found.episodes} part${found.episodes === 1 ? '' : 's'}: moved here from Movies${res.message ? '; ' + res.message : ''}`;
        r.source = found.source;
        if (res.season !== undefined) { r.season = res.season || 0; r.show = res.show || ''; r.showYear = res.showYear || 0; }
        if (res.newName) { r.newName = res.newName; r.nameEdited = false; }
      }
    } catch (e) {
      r.status = 'error'; r.message = e.message;
    }
    moved++;
    toast(`${r.name} is the TV miniseries ${label}: it's on the TV Shows tab now.`);
  }
  if (moved) render();
  return moved;
}
