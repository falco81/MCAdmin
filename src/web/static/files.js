'use strict';
/* All files of an instance: configuration of the game and its mods, scripts, logs. */

const FL = {of: '', path: '', list: null, open: null, find: '', inside: false, hits: null};
const pathParts = (p) => p.split('/').filter(Boolean), joinPath = (...l) => l.filter(Boolean).join('/');
async function loadFiles() {
  if (FL.of !== S.at) Object.assign(FL, {of: S.at, path: '', list: null, open: null, find: '', hits: null});
  const d = await sapi('files?path=' + encodeURIComponent(FL.path)); FL.list = d.files;
}
const unsaved = () => FL.open && FL.open.text !== FL.open.was;
const leaveFile = async () => !unsaved() || !!await sure(t('file_unsaved'), t('file_unsaved_help', FL.open.path), t('file_throw'));
async function openFolder(p) { if (!await leaveFile()) return; Object.assign(FL, {path: p, open: null, hits: null}); S.shown.files = 0; await loadFiles(); drawView(); }
async function openFile(p) {
  if (S.view === 'files' && !await leaveFile()) return; if (FL.of !== S.at) Object.assign(FL, {of: S.at, list: null, hits: null});
  const d = await sapi('files?path=' + encodeURIComponent(p)); FL.path = pathParts(p).slice(0, -1).join('/'); FL.open = {path: p, text: d.text, was: d.text, time: d.time}; if (S.view !== 'files') go('files'); else { await loadFiles(); drawView(); }
}
/** Files whose names have something in common with a mod. */
async function findFiles(q) { if (FL.of !== S.at) Object.assign(FL, {of: S.at, list: null}); Object.assign(FL, {path: 'config', open: null, find: q, inside: false}); await searchFiles(); if (S.view !== 'files') go('files'); else drawView(); }
async function searchFiles() { FL.hits = FL.find.trim() ? await sapi('files?' + new URLSearchParams({path: FL.path, find: FL.find.trim(), inside: FL.inside ? '1' : ''})).catch(async (e) => { if (FL.path !== 'config') throw e; FL.path = ''; return sapi('files?' + new URLSearchParams({path: '', find: FL.find.trim(), inside: FL.inside ? '1' : ''})); }) : null; }
const fileSize = (n) => (n < 1024 ? n + ' B' : n < 1048576 ? Math.round(n / 1024) + ' kB' : bytes(n));
async function saveFile() {
  const o = FL.open; if (!o) return;
  try { const r = await sapi('files', {action: 'write', path: o.path, text: o.text, time: o.time}); o.time = r.time; o.was = o.text; } catch (e) {
    if (e.code !== 'file_changed') throw e; if (!await sure(t('file_changed'), t('file_changed_help'), t('file_overwrite'))) return; const now = await sapi('files?path=' + encodeURIComponent(o.path)); const r = await sapi('files', {action: 'write', path: o.path, text: o.text, time: now.time}); o.time = r.time; o.was = o.text;
  }
  toast(t(srv().status === 'stopped' ? 'saved' : 'saved_restart')); drawView();
}
function fileItems(f, full) {
  const link = () => h('a', {href: f.dir ? `api/server/${S.at}/files/zip?path=${encodeURIComponent(full)}` : `api/server/${S.at}/files?download=1&path=${encodeURIComponent(full)}`, download: f.name + (f.dir ? '.zip' : '')}).click();
  return [f.name, f.dir ? [t('open'), () => openFolder(full)] : f.text ? [t('edit'), () => openFile(full)] : f.data ? [t('nbt_open'), () => openDataFile(full)] : false, [t(f.dir ? 'download_zip' : 'download'), link], [t('rename') + '…', async () => { const r = await askUntil({title: t('rename'), ok: t('rename'), fields: h('label', {class: 'field'}, t('file_path'), h('input', {name: 'to', required: true, value: full, spellcheck: 'false', maxlength: '400'}))}, (d) => sapi('files', {action: 'rename', path: full, to: d.to.trim()})); if (r) { if (FL.open && FL.open.path === full) FL.open = null; await loadFiles(); drawView(); } }], [t('copy_path'), () => copyText(full)], null,
    [t('delete'), async () => { if (!await sure(t('delete_ask', f.name), t(f.dir ? 'folder_delete_help' : 'delete_help'), t('delete'))) return; await sapi('files', {action: 'delete', path: full}); if (FL.open && (FL.open.path === full || FL.open.path.startsWith(full + '/'))) FL.open = null; toast(t('deleted')); await loadFiles(); drawView(); }, 'bad']];
}
async function uploadFiles(files) {
  for (const f of files) { const p = joinPath(FL.path, f.name), put = (force) => sendFile(`server/${S.at}/files?path=${encodeURIComponent(p)}${force ? '&force=1' : ''}`, f, () => {}); try { await put(false); } catch (e) { if (e.code !== 'file_exists') throw e; if (!await sure(t('file_exists_ask', f.name), t('file_exists_help'), t('file_overwrite'))) continue; await put(true); } toast(t('uploaded')); }
  await loadFiles(); drawView();
}
function fileEditor() {
  const o = FL.open, area = h('textarea', {class: 'editor', spellcheck: 'false', autocapitalize: 'none', wrap: 'off', 'aria-label': o.path, 'data-focus': 'editor', oninput: () => { o.text = area.value; state(); }, onkeydown: (e) => { if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') { e.preventDefault(); act(saveFile)(); } else if (e.key === 'Tab' && !e.shiftKey && !e.altKey) { e.preventDefault(); area.setRangeText('  ', area.selectionStart, area.selectionEnd, 'end'); area.dispatchEvent(new Event('input')); } }, onscroll: () => { lines.scrollTop = area.scrollTop; }}); area.value = o.text;
  const lines = h('div', {class: 'line-numbers', 'aria-hidden': 'true'}), save = button(t('save') + ' (Ctrl+S)', act(saveFile), 'go'), mark = h('span', {class: 'soft hint'}), wrong = h('div', {class: 'note bad', hidden: true}); let count = 0;
  const state = () => { const n = o.text.split('\n').length; if (n !== count) { count = n; lines.textContent = Array.from({length: n}, (_, i) => i + 1).join('\n') + '\n\n'; } const d = unsaved(); save.disabled = !d; mark.textContent = d ? t('file_dirty') : ''; let bad = ''; if (/\.json$/.test(o.path)) { try { JSON.parse(o.text); } catch (e) { bad = 'JSON: ' + e.message; } } wrong.textContent = bad; wrong.hidden = !bad; };
  state(); return h('section', {class: 'sheet file-edit'}, h('div', {class: 'title'}, h('h2', {class: 'grow path'}, o.path), mark, button(t('file_revert'), () => { o.text = o.was; drawView(); }, 'small'), save, h('button', {type: 'button', class: 'icon', title: t('close'), 'aria-label': t('close'), onclick: act(async () => { if (await leaveFile()) { FL.open = null; drawView(); } })}, icon('close'))), wrong, h('div', {class: 'edit-box'}, lines, area));
}
PAGES.files = () => {
  const s = srv(), file = h('input', {type: 'file', multiple: true, class: 'sr', tabindex: '-1', onchange: act(async () => { const l = [...file.files]; file.value = ''; if (l.length) await uploadFiles(l); })});
  const make = (dir) => act(async () => { const r = await askUntil({title: t(dir ? 'folder_new' : 'file_new'), ok: t('create'), fields: h('label', {class: 'field'}, t('name'), h('input', {name: 'name', required: true, maxlength: '200', autocomplete: 'off', spellcheck: 'false'}))}, (d) => sapi('files', dir ? {action: 'mkdir', path: joinPath(FL.path, d.name.trim())} : {action: 'write', path: joinPath(FL.path, d.name.trim()), text: ''}).then(() => d.name.trim())); if (!r) return; if (dir) { await loadFiles(); drawView(); } else await openFile(joinPath(FL.path, r[0])); });
  const head = header(t('files'), button(t('file_new'), make(false), ''), button(t('folder_new'), make(true), ''), button(t('files_upload'), () => file.click(), 'go', {'data-focus': 'fileup'}), file);
  if (!FL.list || FL.of !== S.at) return [head, h('div', {class: 'empty'}, t('loading'))];
  const parts = pathParts(FL.path), crumbs = h('div', {class: 'crumbs row tight grow'}, h('button', {type: 'button', class: 'link', onclick: act(() => openFolder(''))}, s.name), parts.map((p, i) => [' / ', h('button', {type: 'button', class: 'link', onclick: act(() => openFolder(parts.slice(0, i + 1).join('/')))}, p)]));
  const find = h('form', {class: 'row', onsubmit: act(async () => { await searchFiles(); drawView(); })}, h('input', {type: 'search', placeholder: t('files_find'), 'aria-label': t('files_find'), value: FL.find, 'data-focus': 'filefind', oninput: (e) => { FL.find = e.target.value; if (!FL.find && FL.hits) { FL.hits = null; drawView(); } }}), h('label', {class: 'row nowrap'}, h('input', {type: 'checkbox', checked: FL.inside, onchange: (e) => { FL.inside = e.target.checked; }}), t('files_inside')), h('button', {class: 'btn small'}, t('search')));
  const rows = FL.hits ? FL.hits.files.map((f) => [f, f.path]) : FL.list.map((f) => [f, joinPath(FL.path, f.name)]), limit = S.shown.files || 300;
  const row = ([f, full]) => h('li', {oncontextmenu: contextMenu(() => fileItems(f, full)), class: FL.open && FL.open.path === full ? 'on' : null}, h('button', {type: 'button', class: 'file-row', onclick: act(() => (f.dir ? openFolder(full) : f.text ? openFile(full) : f.data ? openDataFile(full) : fileItems(f, full)[2][1]()))}, icon(f.dir ? 'folder' : 'files'), h('span', {class: 'grow'}, FL.hits ? full : f.name), h('span', {class: 'soft hint'}, f.dir ? '' : fileSize(f.size)), h('span', {class: 'soft hint when'}, when(f.time))), more(() => fileItems(f, full), 'f' + full));
  const places = [['config', 'config'], ['defaultconfigs', 'defaultconfigs'], ['kubejs', 'kubejs'], [s.world || 'world', (s.world || 'world') + '/serverconfig'], ['logs', 'logs']].filter(([, p]) => p && !p.includes('undefined'));
  return [head, h('div', {class: 'files' + (FL.open ? ' open' : ''), ondragover: (e) => { if ([...e.dataTransfer.types].includes('Files')) e.preventDefault(); }, ondrop: (e) => { const l = [...e.dataTransfer.files]; if (l.length) { e.preventDefault(); act(() => uploadFiles(l))(); } }}, h('section', {class: 'sheet file-list'}, h('div', {class: 'pad row'}, crumbs), h('div', {class: 'pad'}, find), parts.length || FL.hits ? null : h('div', {class: 'pad chips'}, places.map(([, p]) => h('button', {type: 'button', class: 'chip', onclick: act(() => openFolder(p).catch(() => { throw new ApiError(t('no_folder', p)); }))}, p)), h('button', {type: 'button', class: 'chip', onclick: act(() => openFile('server.properties'))}, 'server.properties')),
    FL.hits && !FL.hits.all ? h('div', {class: 'pad soft hint'}, t('files_more')) : null, h('ul', {class: 'file-rows'}, parts.length && !FL.hits ? h('li', {}, h('button', {type: 'button', class: 'file-row', onclick: act(() => openFolder(parts.slice(0, -1).join('/')))}, icon('up'), h('span', {class: 'grow'}, '..'))) : null, rows.slice(0, limit).map(row)), rows.length ? null : h('div', {class: 'empty'}, t(FL.hits ? 'none_found' : 'folder_empty')), rows.length > limit ? h('div', {class: 'empty'}, button(t('show_all', num(rows.length)), () => { S.shown.files = 1e9; drawView(); }, 'small')) : null), FL.open ? fileEditor() : null)];
};
addEventListener('beforeunload', (e) => { if (unsaved()) e.preventDefault(); });
