'use strict';
/* Mods of an instance: what is installed, updates, and the catalogue with everything that fits its version. */

const MD = {tab: 'have', find: '', only: '', q: '', kind: '', by: '', source: '', of: '', data: null, busy: false, turn: 0, error: ''};
async function loadMods() { const o = of(); if (MD.of !== S.at) Object.assign(MD, {of: S.at, data: null, find: '', only: '', kind: '', tab: 'have'}); o.mods = await sapi('mods'); if (MD.tab === 'catalogue' && !MD.data) await loadModCatalogue(); refreshTop(); }
/** Numbers of newer mods for the menu. */
const newerMods = (id) => { const o = S.of[id]; return o && o.mods ? o.mods.newer.length : 0; };
async function loadModCatalogue(more_) {
  const turn = ++MD.turn; MD.error = '';
  try { const d = await sapi('mods/catalogue?' + new URLSearchParams({q: MD.q.trim(), kind: MD.kind, by: MD.by, source: MD.source, from: String(more_ ? MD.data.items.length : 0)})); if (turn !== MD.turn) return; if (more_) d.items = [...MD.data.items, ...d.items]; MD.data = d; } catch (e) { if (turn === MD.turn) MD.error = e.message; throw e; }
}
const modsDo = async (body, done) => { const r = await sapi('mods', body); if (done) toast(t(r.restart ? 'mods_done_restart' : done)); await loadMods(); if (S.view === 'mods') drawView(); return r; };
const fileOf = (f) => f.replace(/\.disabled$/, '');
const modTitle = (m) => m.name || fileOf(m.file).replace(/\.jar$/, '');
const modWarnings = (m) => [m.broken ? t('mod_broken') : null, m.unfit ? errorText({error: m.unfit, detail: m.why}) : null, (m.missing || []).length ? t('mod_missing', m.missing.join(', ')) : null, m.twice ? t('mod_twice') : null].filter(Boolean);
const modLogo = (m, size) => packIcon(m.logo ? `api/server/${S.at}/mods/logo?file=${encodeURIComponent(m.file)}` : m.origin && m.origin.project ? `api/projects/icon/${m.origin.source}/${encodeURIComponent(m.origin.project)}` : '', size);

async function removeMods(list) {
  if (!await sure(t('mods_remove', list.length === 1 ? modTitle(list[0]) : num(list.length)), t(list.some((m) => m.origin && m.origin.pack) ? 'mods_remove_pack' : 'mods_remove_help'), t('remove'))) return;
  await modsDo({action: 'remove', files: list.map((m) => m.file)}, 'deleted');
}
function modItems(m) {
  const newer = of().mods.newer.find((x) => x.file === m.file), o = m.origin;
  return [modTitle(m), [t(m.on ? 'turn_off' : 'turn_on'), () => modsDo({action: m.on ? 'off' : 'on', files: [m.file]}, 'done')], newer ? [t('mod_update_to', newer.new), () => modsDo({action: 'update', files: [m.file]}, 'mods_updated')] : false, o && o.project ? [t('mod_other_version') + '…', () => modDetail({source: o.source, id: o.project, name: modTitle(m)})] : false, [t('mod_config'), () => findFiles(m.id && !/^(minecraft|forge)$/.test(m.id) ? m.id : modTitle(m))], [t('download'), () => { h('a', {href: `api/server/${S.at}/files?download=1&path=${encodeURIComponent('mods/' + m.file)}`, download: fileOf(m.file)}).click(); }], m.url && /^https?:/.test(m.url) ? [t('mod_page'), () => window.open(m.url, '_blank', 'noopener')] : false, null, [t('remove'), () => removeMods([m]), 'bad']];
}
/** Sends mods from this computer. One that does not fit is asked about. */
async function uploadMods(files) {
  for (const f of files) {
    const put = (force) => sendFile(`server/${S.at}/mods/file?file=${encodeURIComponent(f.name)}${force ? '&force=1' : ''}`, f, () => {});
    try { await put(false); toast(t('mod_added', f.name)); } catch (e) {
      if (!['mod_unfit', 'mod_loader', 'mod_game', 'mod_vanilla'].includes(e.code)) { report(e); continue; }
      if (await sure(t('mod_force', f.name), e.message + ' ' + t('mod_force_help'), t('mod_force_do'))) try { await put(true); toast(t('mod_added', f.name)); } catch (x) { report(x); }
    }
  }
  await loadMods(); if (S.view === 'mods') drawView();
}
function haveTab(d) {
  const s = srv(), q = plainText(MD.find.trim()), bad = d.mods.filter((m) => modWarnings(m).length), only = {'': () => true, bad: (m) => modWarnings(m).length, off: (m) => !m.on, own: (m) => !(m.origin && m.origin.pack), new: (m) => d.newer.some((x) => x.file === m.file)}[MD.only], list = d.mods.filter((m) => only(m) && (!q || plainText([m.name, m.id, m.file, m.text].join(' ')).includes(q))), limit = S.shown.mods || 120;
  const find = h('input', {type: 'search', id: 'mods-find', class: 'grow', placeholder: t('mods_find'), 'aria-label': t('mods_find'), value: MD.find, oninput: (e) => { MD.find = e.target.value; const p = e.target.selectionStart; drawView(); $('mods-find').focus(); $('mods-find').setSelectionRange(p, p); }});
  const chip = (k, n) => h('button', {type: 'button', class: 'chip', 'aria-pressed': String(MD.only === k), 'data-focus': 'mo' + k, onclick: () => { MD.only = k; drawView(); }}, t('mods_' + (k || 'all')), h('span', {class: 'soft'}, num(n)));
  const row = (m) => { const w = modWarnings(m), newer = d.newer.find((x) => x.file === m.file); return h('div', {class: 'opt mod' + (m.on ? '' : ' off'), oncontextmenu: contextMenu(() => modItems(m))}, modLogo(m, 44), h('div', {class: 'what'}, h('div', {class: 'row tight'}, h('b', {}, modTitle(m)), h('span', {class: 'soft hint'}, m.version), m.origin && m.origin.pack ? h('span', {class: 'tag'}, t('mod_of_pack')) : null, m.client ? h('span', {class: 'tag'}, t('mod_client')) : null, newer ? h('span', {class: 'tag good'}, '→ ' + newer.new) : null), m.text ? h('div', {class: 'help two-lines'}, m.text) : null, w.map((x) => h('div', {class: 'bad-text hint'}, x)), h('div', {class: 'soft hint'}, [m.file, fileSize(m.size), m.origin && m.origin.project && SOURCES[m.origin.source]].filter(Boolean).join(' · '))),
    h('div', {class: 'ctl'}, newer ? button(t('update_it'), act(() => modsDo({action: 'update', files: [m.file]}, 'mods_updated')), 'small go') : null, toggle(m.on, modTitle(m), (v) => act(() => modsDo({action: v ? 'on' : 'off', files: [m.file]}, 'done'))(), 'mod' + m.file), more(() => modItems(m), 'mm' + m.file))); };
  return h('div', {class: 'stack', ondragover: (e) => { if ([...e.dataTransfer.types].includes('Files')) e.preventDefault(); }, ondrop: (e) => { const l = [...e.dataTransfer.files].filter((f) => /\.jar$/i.test(f.name)); if (l.length) { e.preventDefault(); act(() => uploadMods(l))(); } }},
    s.loader === 'vanilla' ? h('div', {class: 'note'}, t('mods_vanilla')) : null, d.newer.length ? h('div', {class: 'note row'}, h('span', {class: 'grow'}, t('mods_newer', num(d.newer.length))), button(t('mods_update_all'), act(async () => { if (await ask({title: t('mods_update_all'), help: t('mods_update_help'), ok: t('mods_update_all')})) await modsDo({action: 'update'}, 'mods_updated'); }), 'go small')) : null,
    h('div', {class: 'row'}, find, chip('', d.mods.length), bad.length ? chip('bad', bad.length) : null, d.newer.length ? chip('new', d.newer.length) : null, chip('own', d.mods.filter((m) => !(m.origin && m.origin.pack)).length), d.mods.some((m) => !m.on) ? chip('off', d.mods.filter((m) => !m.on).length) : null),
    h('section', {class: 'sheet opts'}, list.length ? list.slice(0, limit).map(row) : h('div', {class: 'empty'}, t(d.mods.length ? 'none_found' : 'mods_none')), list.length > limit ? h('div', {class: 'empty'}, button(t('show_all', num(list.length)), () => { S.shown.mods = 1e9; drawView(); }, 'small')) : null));
}
const MOD_KINDS = ['tech', 'magic', 'adventure', 'world', 'mobs', 'food', 'equipment', 'storage', 'decoration', 'redstone', 'transport', 'utility', 'speed', 'social', 'library', 'other'];
let modTimer = 0;
function catalogueTab() {
  const s = srv(), d = MD.data, again = () => loadModCatalogue().then(redraw).catch(report);
  if (MD.error) return h('div', {class: 'note bad'}, MD.error); if (!d) return h('div', {class: 'empty'}, t('loading'));
  const list = h('div', {class: 'packs mods', id: 'mod-list'}), kinds = h('div', {class: 'chips', id: 'mod-kinds'});
  const card = (p) => h('button', {type: 'button', class: 'pack', onclick: act(() => modDetail(p))}, packIcon(iconAddress(p) || `api/projects/icon/${p.source}/${encodeURIComponent(p.id)}`, 64), h('span', {class: 'who'}, h('span', {class: 'row tight'}, h('b', {}, p.name), p.have ? h('span', {class: 'tag good'}, t('mod_have')) : null), h('span', {class: 'soft two-lines'}, p.text), h('span', {class: 'chips tags'}, h('span', {class: 'tag'}, SOURCES[p.source]), p.kinds.slice(0, 3).map((k) => h('span', {class: 'tag'}, TEXT['mk_' + k] ? t('mk_' + k) : k)), h('span', {class: 'soft hint'}, '↓ ' + shortNumber(p.downloads)), p.author ? h('span', {class: 'soft hint'}, p.author) : null)));
  const redraw = () => { const l = $('mod-list') || list, c = $('mod-kinds') || kinds, x = MD.data; if (!x) return; const chip = (k) => h('button', {type: 'button', class: 'chip', 'aria-pressed': String(MD.kind === k), onclick: () => { MD.kind = k; again(); }}, t(k ? 'mk_' + k : 'mods_all'), h('span', {class: 'soft'}, num(x.kinds[k || 'all'] || 0))); c.replaceChildren(...['', ...MOD_KINDS.filter((k) => x.kinds[k])].map(chip)); l.replaceChildren(...x.items.map(card), ...(x.items.length ? [] : [h('div', {class: 'empty'}, t('none_found'))]), ...(x.items.length < x.total ? [h('div', {class: 'empty'}, button(t('older'), act(async () => { await loadModCatalogue(true); redraw(); }), ''))] : [])); };
  redraw(); setTimeout(redraw);
  const find = h('input', {type: 'search', class: 'grow', placeholder: t('mods_search'), 'aria-label': t('mods_search'), value: MD.q, 'data-focus': 'modq', oninput: (e) => { MD.q = e.target.value; clearTimeout(modTimer); modTimer = setTimeout(again, 300); }});
  return h('div', {class: 'stack'}, h('p', {class: 'soft'}, t('catalogue_for', d.mc, LOADER_NAMES[d.loader])), !d.all || !d.kinds.all && !MD.q ? h('div', {class: 'note row'}, h('span', {class: 'grow'}, t(d.sync.running ? 'catalogue_comes' : 'catalogue_empty')), button(t('sync_now'), act(async () => { await api('sync', {action: 'start', icons: true}); toast(t('sync_started')); await loadUpdate(); MD.data = null; await loadMods(); drawView(); }), 'go small', {disabled: d.sync.running})) : null,
    h('div', {class: 'row'}, find, choose(MD.source, [['', t('all_sources')], ['modrinth', 'Modrinth'], ['curseforge', 'CurseForge']], (v) => { MD.source = v; again(); }, {'aria-label': t('source')}), choose(MD.by, [['', t('by_popular')], ['updated', t('by_updated')], ['name', t('by_name_')]], (v) => { MD.by = v; again(); }, {'aria-label': t('sorting')})), kinds, list);
}
/** A mod with its description, versions that fit and what it needs. */
async function modDetail(p) {
  const s = srv(), all = {show: false}, about = h('div', {class: 'notes tall', tabindex: '0'}, p.text || t('loading')), plan = h('div', {class: 'stack tight'}), pickBox = h('div'); let chosen = '', turn = 0, ready = false, unfit = false;
  const showPlan = async () => {
    const n = ++turn; ready = false; plan.replaceChildren(h('span', {class: 'soft hint'}, t('mod_planning')));
    try { const l = await sapi('mods', {action: 'plan', source: p.source, project: p.id, release: chosen}); if (n !== turn) return; ready = true; unfit = l.some((x) => !x.needed && x.error === 'mod_unfit');
      plan.replaceChildren(...l.map((x) => h('div', {class: 'row tight'}, x.error ? h('span', {class: 'tag bad'}, t('problem')) : h('span', {class: 'tag good'}, t(x.have ? 'mod_replaces' : 'mod_adds')), h('span', {}, x.release ? x.release.file || x.release.name : x.project), x.release && x.release.size ? h('span', {class: 'soft hint'}, fileSize(x.release.size)) : null, x.needed ? h('span', {class: 'tag'}, t('mod_needed')) : null, x.have ? h('span', {class: 'soft hint'}, x.have) : null, x.error ? h('span', {class: 'bad-text hint'}, errorText({error: x.error})) : null)));
    } catch (e) { if (n === turn) plan.replaceChildren(h('span', {class: 'bad-text'}, e.message)); }
  };
  const showReleases = async () => {
    pickBox.replaceChildren(h('span', {class: 'soft hint'}, t('loading'))); const l = await api('projects/releases?' + new URLSearchParams({source: p.source, id: p.id, ...(all.show ? {} : {mc: s.mc, loader: s.loader})}));
    if (!l.length) { pickBox.replaceChildren(h('div', {class: 'note'}, t('mod_no_release', s.version)), button(t('mod_all_versions'), act(async () => { all.show = true; await showReleases(); }), 'small')); plan.replaceChildren(); ready = false; return; }
    const first = l.find((r) => r.type === 'release') || l[0]; chosen = first.id; pickBox.replaceChildren(choose(chosen, l.slice(0, 200).map((r) => [r.id, `${r.name} · ${r.versions.slice(0, 3).join(', ')} · ${new Date(r.date).toLocaleDateString(locale())}${r.type === 'release' ? '' : ' · ' + r.type}`]), (v) => { chosen = v; showPlan(); }, {'aria-label': t('version')}), all.show ? h('div', {class: 'soft hint'}, t('mod_all_warn')) : button(t('mod_all_versions'), act(async () => { all.show = true; await showReleases(); }), 'small')); await showPlan();
  };
  api('projects/text?' + new URLSearchParams({source: p.source, id: p.id})).then((d) => { about.textContent = d.text || p.text || ''; }).catch((e) => { if (!p.text) about.textContent = e.message; });
  showReleases().catch((e) => { pickBox.replaceChildren(h('div', {class: 'note bad'}, e.message)); });
  const r = await askUntil({title: p.name, ok: t(p.have ? 'mod_change' : 'mod_install'), wide: true, check: () => (ready ? '' : t('mod_not_ready')), fields: h('div', {class: 'stack', style: {gap: '16px'}}, h('div', {class: 'row nowrap', style: {alignItems: 'start'}}, packIcon(iconAddress(p) || `api/projects/icon/${p.source}/${encodeURIComponent(p.id)}`, 96), h('div', {class: 'grow stack tight'}, h('div', {class: 'soft'}, [SOURCES[p.source], p.author, p.downloads ? '↓ ' + num(p.downloads) : ''].filter(Boolean).join(' · ')), p.url ? h('a', {href: p.url, target: '_blank', rel: 'noopener noreferrer'}, t('pack_page', SOURCES[p.source])) : null, about)), field(t('version'), pickBox), h('div', {class: 'field'}, h('b', {}, t('mod_plan')), plan))},
    async () => { if (unfit && !await sure(t('mod_force', p.name), t('mod_force_help'), t('mod_force_do'))) throw new ApiError(t('e_mod_unfit')); return sapi('mods', {action: 'install', source: p.source, project: p.id, release: chosen, force: unfit}); });
  if (!r) return; toast(t(r[0].restart ? 'mods_done_restart' : 'mod_installed', p.name)); MD.data = null; await loadMods(); if (S.view === 'mods') drawView();
}
PAGES.mods = () => {
  const d = of().mods, s = srv(), file = h('input', {type: 'file', accept: '.jar', multiple: true, class: 'sr', tabindex: '-1', onchange: act(async () => { const l = [...file.files]; file.value = ''; if (l.length) await uploadMods(l); })});
  const head = [header(t('mods'), segment(MD.tab, [['have', t('mods_have')], ['catalogue', t('mods_catalogue')]], (v) => { MD.tab = v; drawView(); loadView().catch(report); }), button(t('mods_check'), act(async () => { await modsDo({action: 'check'}); toast(t(of().mods.newer.length ? 'mods_newer' : 'mods_all_new', num(of().mods.newer.length))); }), '', {'data-focus': 'modcheck'}), button(t('mods_upload'), () => file.click(), 'go', {'data-focus': 'modup'}), file), h('p', {class: 'soft space'}, s.version + (s.pack && s.pack.name ? ' · ' + s.pack.name : '')), s.waits ? h('div', {class: 'note row space'}, h('span', {class: 'grow'}, t('mods_wait')), button(t('restart'), act(() => service(s, 'restart')), 'small')) : null];
  return d ? [...head, MD.tab === 'have' ? haveTab(d) : catalogueTab()] : [...head, h('div', {class: 'empty'}, t('loading'))];
};
