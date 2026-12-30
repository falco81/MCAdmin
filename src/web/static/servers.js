'use strict';
/* All instances: starting, making them from modpacks, copying and removing. Any number of them may be installed, but
 * only one runs, they all share one port. */

const MODES = [0, 1, 2, 3], LOADERS = ['neoforge', 'forge', 'fabric', 'quilt', 'vanilla'], LOADER_NAMES = {vanilla: 'Vanilla', neoforge: 'NeoForge', forge: 'Forge', fabric: 'Fabric', quilt: 'Quilt'};
const SOURCES = {ftb: 'Feed The Beast', curseforge: 'CurseForge', modrinth: 'Modrinth', file: 'ZIP'};
const check = (name, on, label, help) => h('label', {class: 'check-line'}, h('input', {type: 'checkbox', name, checked: on}), h('span', {}, h('b', {}, label), help ? h('span', {class: 'soft hint block'}, help) : null));
/** Rules of the game that a new world can begin with, and their values. */
const START = {keepInventory: ['true', 'false'], mobGriefing: ['true', 'false'], doDaylightCycle: ['true', 'false'], doWeatherCycle: ['true', 'false'], doMobSpawning: ['true', 'false'], doInsomnia: ['true', 'false'], playersSleepingPercentage: ['1', '25', '50', '100'], randomTickSpeed: ['0', '3', '6', '10', '20']};
const propText = (k, v) => (v === 'true' ? t('yes') : v === 'false' ? t('no') : k.includes('ercentage') ? v + ' %' : v);
/** Fields of a new world. The names of the inputs begin with w_. */
function worldFields(v) {
  const type = v.type || 'minecraft:normal', types = S.types.includes(type) ? S.types : [...S.types, type], pick = (name, label, list, value, help) => h('label', {class: 'field'}, h('b', {}, t(label)), choose(value, list, () => {}, {name: 'w_' + name}), help ? h('span', {class: 'soft hint'}, help) : null), more_ = [...types.map((x) => [x, worldTypeName(x)]), ['', t('wtype_other')]], own = h('input', {name: 'w_owntype', maxlength: '80', placeholder: 'terralith:overworld', hidden: true, autocomplete: 'off', spellcheck: 'false', 'aria-label': t('wtype_other')});
  return [h('div', {class: 'pair'}, h('label', {class: 'field'}, h('b', {}, t('world_name')), h('input', {name: 'w_name', maxlength: '60', required: true, value: v.name || 'world', autocomplete: 'off'})), h('label', {class: 'field'}, h('b', {}, t('world_type')), choose(type, more_, (x) => { own.hidden = !!x; own.required = !x; }, {name: 'w_type'}), own)),
    h('div', {class: 'pair'}, pick('mode', 'difficulty', MODES.map((x) => [x, t('mode_' + x)]), v.mode ?? 2), pick('gamemode', 'game_mode', [0, 1, 2].map((x) => [x, t('gm_' + x)]), v.gamemode || 0)),
    h('label', {class: 'field'}, h('b', {}, t('seed')), h('input', {name: 'w_seed', maxlength: '100', value: v.seed || '', placeholder: t('seed_random'), autocomplete: 'off', spellcheck: 'false'})),
    h('div', {class: 'stack tight'}, check('w_hard', !!v.hard, 'Hardcore', t('hardcore_help')), check('w_bare', !!v.bare, t('world_bare'), t('world_bare_help'))),
    h('details', {class: 'more-fields', open: !!Object.keys(v.start || {}).length}, h('summary', {}, t('start_with')), h('p', {class: 'soft hint'}, t('start_with_help')), h('div', {class: 'stack', style: {gap: '12px'}}, Object.entries(START).map(([k, list]) => h('label', {class: 'field'}, h('b', {}, ruleLabel(k)), choose((v.start || {})[ruleNow(k)] ?? '', [['', t('start_as_is')], ...list.map((n) => [n, propText(k, n)])], () => {}, {name: 'b_' + k})))))];
}
const worldTypeName = (x) => (TEXT['wtype_' + x.replace('minecraft:', '')] ? t('wtype_' + x.replace('minecraft:', '')) : x);
const worldOf = (d) => ({name: d.w_name.trim(), type: d.w_type || (d.w_owntype || '').trim(), mode: +d.w_mode, gamemode: +d.w_gamemode, seed: d.w_seed.trim(), hard: !!d.w_hard, bare: !!d.w_bare, start: Object.fromEntries(Object.keys(START).filter((k) => d['b_' + k]).map((k) => [ruleNow(k), d['b_' + k]]))});
/** What is special about a world, as small labels. */
function worldTags(w) { return [worldTypeName(w.type || 'minecraft:normal'), t('mode_' + w.mode), w.gamemode ? t('gm_' + w.gamemode) : null, w.hard ? 'Hardcore' : null, w.bare ? t('world_bare') : null, t('seed') + ': ' + (w.seed || t('seed_random')), ...Object.entries(w.start || {}).map(([k, n]) => ruleLabel(k) + ': ' + propText(k, n))].filter(Boolean); }

/* ---- works that take a while ---- */
const jobRuns = (j) => !['done', 'failed'].includes(j.step);
/** Somebody made an instance or something else has ended. */
function takeJobs(was) {
  for (const j of S.jobs) { const o = (was || []).find((x) => x.id === j.id); if (o && jobRuns(o) && !jobRuns(j)) { if (j.step === 'failed') toast(j.name + ': ' + errorText(j), true); else toast(t('job_done', j.name)); loadServers().catch(() => {}); if (S.view === 'updates') loadView().catch(() => {}); } }
  refreshTop(); if (S.view === 'updates' && S.jobs.some((j) => j.kind === 'java')) refreshView(); if (S.view === 'servers') { const b = $('jobs'); if (b) b.replaceChildren(...jobCards()); else refreshView(); }
}
function jobCards() {
  return S.jobs.map((j) => {
    const on = jobRuns(j), part = j.whole ? Math.min(100, j.done / j.whole * 100) : j.of ? j.files / j.of * 100 : 0;
    return h('section', {class: 'sheet job ' + j.step}, h('div', {class: 'row nowrap'}, packIcon(j.icon, 44), h('div', {class: 'grow'}, h('b', {}, j.name), h('div', {class: 'soft hint'}, t('jobk_' + j.kind), ' · ', on ? t('job_' + j.step) + (j.text ? ' ' + j.text : '') : when(j.time), j.by ? ' · ' + j.by : '')), on ? button(t('cancel'), act(() => api('jobs', {action: 'stop', id: j.id})), 'small') : j.server && serverById(j.server) ? button(t('open'), () => go('overview', j.server), 'small go') : null),
      on ? h('div', {class: 'stack tight', role: 'status'}, h('div', {class: 'busy-bar'}, h('i', {style: {width: Math.max(3, part) + '%'}})), h('span', {class: 'soft hint'}, [j.whole ? `${bytes(j.done)} / ${bytes(j.whole)}` : j.done ? bytes(j.done) : '', j.of ? t('job_files_n', num(j.files), num(j.of)) : ''].filter(Boolean).join(' · '))) : null,
      j.step === 'failed' ? h('div', {class: 'note bad'}, errorText(j)) : null,
      (j.missing || []).length ? h('div', {class: 'note'}, h('b', {}, t('missing_title', j.missing.length)), h('p', {}, t('missing_help')), h('ul', {class: 'plain-list'}, j.missing.map((m) => h('li', {}, m.url ? h('a', {href: m.url, target: '_blank', rel: 'noopener noreferrer'}, m.name) : m.name)))) : null);
  });
}
const jobsPanel = () => (S.jobs.length ? h('div', {class: 'stack space'}, h('div', {class: 'jobs', id: 'jobs'}, jobCards()), S.jobs.some((j) => !jobRuns(j)) ? h('div', {}, button(t('jobs_clear'), act(async () => { await api('jobs', {action: 'clear'}); S.jobs = S.jobs.filter(jobRuns); drawView(); }), 'small')) : null) : null);

/* ---- catalogues of modpacks ---- */
/** Pictures of projects go through this server, so the browser asks no foreign ones. */
const iconAddress = (p) => (p.icon ? `api/projects/icon/${p.source}/${encodeURIComponent(p.id)}?u=${encodeURIComponent(p.icon)}` : '');
function packIcon(src, size = 64) {
  const box = h('span', {class: 'pack-icon', style: {width: size + 'px', height: size + 'px'}}, icon('mods')); if (!src || !/^api\/(projects|server)\//.test(src)) return box;
  const i = h('img', {src, alt: '', loading: 'lazy', width: String(size), height: String(size)}); i.onload = () => { i.className = ''; box.replaceChildren(i); }; i.onerror = () => i.remove(); i.className = 'coming'; box.append(i); return box;
}
const shortNumber = (n) => new Intl.NumberFormat(locale(), {notation: 'compact', maximumFractionDigits: 1}).format(n);
const PK = {source: 'ftb', q: '', mc: '', loader: '', by: '', items: null, total: 0, error: '', busy: false, turn: 0};
/** Versions of Minecraft for lists. */
let gameVersions = null;
const loadVersions = async () => gameVersions || (gameVersions = await api('choices'));
/** A page over the others: catalogues, an archive, an empty instance. */
async function createServer(from) {
  if (from) { await copyServer(from); return; }
  S.newTab = S.newTab || 'packs'; const body = h('div', {class: 'stack', style: {gap: '16px'}}); let shown = null;
  const tabs = h('div', {}), draw = () => { tabs.replaceChildren(segment(S.newTab, [['packs', t('new_packs')], ['zip', t('new_zip')], ['vanilla', t('new_vanilla')], ['empty', t('new_empty')]], (v) => { S.newTab = v; draw(); })); shown = {packs: packBrowser, zip: zipForm, vanilla: vanillaForm, empty: emptyForm}[S.newTab](() => { const d = body.closest('dialog'); if (d) d.close(); }); body.replaceChildren(tabs, shown); };
  draw(); await ask({title: t('sv_create'), ok: t('close'), only: true, wide: true, huge: true, first: 'input[type=search],input', fields: body});
}
function packBrowser(close) {
  const list = h('div', {class: 'packs', role: 'list'}), sum = h('div', {class: 'soft hint', role: 'status'}), next = h('div', {}); let timer = 0;
  const load = async (more_) => {
    const turn = ++PK.turn; PK.busy = true; if (!more_) { PK.items = null; PK.error = ''; draw(); }
    try { const d = await api('packs?' + new URLSearchParams({source: PK.source, q: PK.q.trim(), mc: PK.mc, loader: PK.loader, by: PK.by, from: String(more_ ? PK.items.length : 0)})); if (turn !== PK.turn) return; PK.items = more_ ? [...PK.items, ...d.items] : d.items; PK.total = d.total; } catch (e) { if (turn === PK.turn) { PK.error = e.message; PK.code = e.code; if (!more_) PK.items = []; } } finally { if (turn === PK.turn) { PK.busy = false; draw(); } }
  };
  const row = (p) => h('button', {type: 'button', class: 'pack', role: 'listitem', onclick: act(async () => { if (await installPack(p)) close(); })}, packIcon(iconAddress(p), 72), h('span', {class: 'who'}, h('b', {}, p.name), h('span', {class: 'soft two-lines'}, p.text), h('span', {class: 'chips tags'}, p.versions.slice(0, 3).map((v) => h('span', {class: 'tag'}, v)), p.loaders.slice(0, 3).map((v) => h('span', {class: 'tag'}, LOADER_NAMES[v] || v)), p.downloads ? h('span', {class: 'soft hint'}, '↓ ' + shortNumber(p.downloads)) : null, p.author ? h('span', {class: 'soft hint'}, p.author) : null)));
  const draw = () => {
    list.replaceChildren(...(PK.error ? [h('div', {class: 'note bad'}, PK.error, PK.code === 'curse_key' ? [' ', button(t('curse_key_set'), () => { close(); go('updates'); }, 'small')] : null)] : PK.items ? PK.items.length ? PK.items.map(row) : [h('div', {class: 'empty'}, t('none_found'))] : [h('div', {class: 'empty'}, t('loading'))]));
    sum.textContent = PK.items && PK.total ? t('packs_found', num(PK.total)) : ''; next.replaceChildren(...(PK.items && PK.items.length && PK.items.length < PK.total ? [button(t('older'), act(() => load(true)), '')] : []));
  };
  const soon = () => { clearTimeout(timer); timer = setTimeout(load, 350); }, mc = h('select', {'aria-label': t('mc_version'), onchange: (e) => { PK.mc = e.target.value; load(); }}, h('option', {value: ''}, t('mc_any')));
  loadVersions().then((l) => { mc.append(...l.map((v) => h('option', {value: v}, v))); mc.value = PK.mc; }).catch(() => {});
  const node = h('div', {class: 'stack', style: {gap: '12px'}}, h('div', {class: 'row'}, segment(PK.source, ['ftb', 'curseforge', 'modrinth'].map((s) => [s, SOURCES[s]]), (v) => { PK.source = v; const n = packBrowser(close); node.replaceWith(n); }), h('input', {type: 'search', class: 'grow', placeholder: t('pack_find'), 'aria-label': t('pack_find'), value: PK.q, autocomplete: 'off', oninput: (e) => { PK.q = e.target.value; soon(); }, onkeydown: (e) => { if (e.key === 'Enter') { e.preventDefault(); load(); } }}), mc,
    choose(PK.loader, [['', t('loader_any')], ...LOADERS.slice(0, 4).map((l) => [l, LOADER_NAMES[l]])], (v) => { PK.loader = v; load(); }, {'aria-label': t('loader')}), choose(PK.by, [['', t('by_popular')], ['updated', t('by_updated')], ['name', t('by_name_')]], (v) => { PK.by = v; load(); }, {'aria-label': t('sorting')})), sum, list, next, h('p', {class: 'soft hint'}, t('packs_help')));
  load(); return node;
}
/** Memory for an instance: suggested by the author of the pack, limited by this server. */
function memoryField(value) {
  const whole = S.memory || 0, i = h('input', {type: 'number', name: 'memory', required: true, min: '512', max: '1048576', step: '256', value: String(value), oninput: () => look()}), say = h('span', {class: 'soft hint'}), look = () => { const v = +i.value, over = whole && v > whole * 0.85; say.textContent = gigs(v || 0) + (whole ? ' · ' + t('memory_whole', gigs(whole)) : '') + (over ? ' ' + t('memory_over') : ''); say.classList.toggle('bad-text', !!over); };
  look(); return h('label', {class: 'field'}, h('b', {}, t('memory_mb')), h('div', {class: 'row nowrap'}, i, [4096, 6144, 8192, 12288].map((n) => button(gigs(n), () => { i.value = String(n); look(); }, 'small'))), say);
}
const eulaField = () => h('label', {class: 'check-line'}, h('input', {type: 'checkbox', name: 'eula', required: true}), h('span', {}, h('b', {}, t('eula')), h('span', {class: 'soft hint block'}, t('eula_help'), ' ', h('a', {href: 'https://aka.ms/MinecraftEULA', target: '_blank', rel: 'noopener noreferrer'}, 'aka.ms/MinecraftEULA'))));
const usualMemory = () => (S.memory ? Math.max(4096, Math.min(8192, Math.floor(S.memory * 0.5 / 1024) * 1024)) : 6144);
/** The last step before a modpack is downloaded: its version, memory and the licence. */
async function installPack(p) {
  const list = await api('projects/releases?' + new URLSearchParams({source: p.source, id: p.id})); if (!list.length) throw new ApiError(t('no_releases'));
  const about = h('div', {class: 'notes', tabindex: '0'}, p.text), first = list.find((r) => r.type === 'release') || list[0], info = h('div', {class: 'soft hint'}), memory = h('div'), show = (id) => { const r = list.find((x) => x.id === id) || first; info.textContent = [when(r.date), r.versions.join(', '), r.loaders.map((l) => LOADER_NAMES[l] || l).join(', '), r.size ? bytes(r.size) : ''].filter(Boolean).join(' · '); memory.replaceChildren(memoryField(r.memory || usualMemory())); };
  api('projects/text?' + new URLSearchParams({source: p.source, id: p.id})).then((d) => { if (d.text) about.textContent = d.text; }).catch(() => {});
  show(first.id);
  const r = await askUntil({title: p.name, ok: t('pack_install'), wide: true, first: 'select', fields: h('div', {class: 'stack', style: {gap: '16px'}}, h('div', {class: 'row nowrap', style: {alignItems: 'start'}}, packIcon(iconAddress(p), 96), about), p.url ? h('a', {href: p.url, target: '_blank', rel: 'noopener noreferrer'}, t('pack_page', SOURCES[p.source])) : null,
    h('div', {class: 'pair'}, h('label', {class: 'field'}, h('b', {}, t('sv_name')), h('input', {name: 'name', required: true, maxlength: '60', value: p.name.slice(0, 60), autocomplete: 'off'})), h('label', {class: 'field'}, h('b', {}, t('pack_version')), choose(first.id, list.slice(0, 300).map((x) => [x.id, x.name + (x.type === 'release' ? '' : ` (${x.type})`)]), show, {name: 'version'}), info)), memory,
    h('div', {class: 'stack tight'}, eulaField(), check('start', false, t('start_when_done'), t('start_when_done_help')))) },
  (d) => api('servers', {action: 'create', new: {Name: d.name.trim(), Source: p.source, ID: p.id, Version: d.version, PackName: p.name, Icon: iconAddress(p), Memory: +d.memory, EULA: !!d.eula, Start: !!d.start}}));
  if (!r) return false; toast(t('job_started')); S.jobs = await api('jobs'); go('servers'); return true;
}
/** Version of the game and a loader with its version. */
function loaderFields(v, optional) {
  const mc = h('select', {name: 'mc', 'aria-label': t('mc_version')}), kind = choose(v.loader || 'neoforge', LOADERS.map((l) => [l, LOADER_NAMES[l]]), () => load(), {name: 'loader'}), which = h('select', {name: 'loaderv'}), lab = field(t('loader_version'), which); let turn = 0;
  const load = async () => { const n = ++turn; lab.hidden = kind.value === 'vanilla' || !mc.value; which.required = !lab.hidden; if (lab.hidden) { which.replaceChildren(); return; } which.replaceChildren(h('option', {value: ''}, t('loading'))); try { const l = await api('choices?' + new URLSearchParams({mc: mc.value, loader: kind.value})); if (n !== turn) return; which.replaceChildren(...(l.length ? l.map((x) => h('option', {value: x}, x)) : [h('option', {value: ''}, t('loader_none'))])); if (v.loaderv && l.includes(v.loaderv)) which.value = v.loaderv; } catch (e) { if (n === turn) which.replaceChildren(h('option', {value: ''}, e.message)); } };
  mc.onchange = load; loadVersions().then((l) => { mc.replaceChildren(...(optional ? [h('option', {value: ''}, t('mc_detect'))] : []), ...l.map((x) => h('option', {value: x}, x))); if (v.mc && l.includes(v.mc)) mc.value = v.mc; load(); }).catch((e) => { mc.replaceChildren(h('option', {value: ''}, optional ? t('mc_detect') : e.message)); load(); });
  return h('div', {class: 'triple'}, field(t('mc_version'), mc), field(t('loader'), kind), lab);
}
/** An own form inside the dialog, sent without closing it before it succeeds. */
function insideForm(fields, ok, send, close) {
  const wrong = h('div', {class: 'note bad', role: 'alert', hidden: true}), go_ = button(ok, async () => { const d = Object.fromEntries([...box.querySelectorAll('[name]')].filter((e) => e.type !== 'checkbox' || e.checked).map((e) => [e.name, e.value])), bad = [...box.querySelectorAll('[name]')].find((e) => !e.closest('[hidden]') && !e.checkValidity()); if (bad) { bad.reportValidity(); return; } go_.disabled = true; wrong.hidden = true; try { await send(d); close(); S.jobs = await api('jobs'); go('servers'); toast(t('job_started')); } catch (e) { if (!(e instanceof ApiError)) console.error(e); wrong.textContent = e.message; wrong.hidden = false; } finally { go_.disabled = false; } }, 'go');
  const box = h('div', {class: 'stack', style: {gap: '16px'}}, wrong, fields, h('div', {}, go_)); return box;
}
function zipForm(close) {
  const file = h('input', {type: 'file', accept: '.zip,.mrpack', required: true, name: 'file', onchange: () => { const n = name.querySelector('input'); if (file.files[0] && !n.value) n.value = file.files[0].name.replace(/\.(zip|mrpack)$/i, '').replaceAll('_', ' ').slice(0, 60); }}), name = field(t('sv_name'), h('input', {name: 'name', required: true, maxlength: '60', autocomplete: 'off'})), bar = h('div', {class: 'busy-bar', hidden: true}, h('i')), sent = h('div', {class: 'soft hint', role: 'status'});
  return insideForm([h('p', {class: 'soft'}, t('zip_help')), field(t('zip_file'), file), name, h('details', {class: 'more-fields'}, h('summary', {}, t('zip_own')), h('p', {class: 'soft hint'}, t('zip_own_help')), loaderFields({}, true)), memoryField(usualMemory()), h('div', {class: 'stack tight'}, eulaField(), check('start', false, t('start_when_done'))), bar, sent], t('zip_send'), async (d) => {
    const f = file.files[0], q = {file: f.name, name: d.name.trim(), memory: d.memory, eula: d.eula ? '1' : '', start: d.start ? '1' : ''}; if (d.mc) Object.assign(q, {mc: d.mc, loader: d.loader, version: d.loaderv || ''}); bar.hidden = false;
    try { await sendFile('packs?' + new URLSearchParams(q), f, (a, b) => { bar.firstChild.style.width = a / b * 100 + '%'; sent.textContent = `${bytes(a)} / ${bytes(b)}`; }); } finally { bar.hidden = true; sent.textContent = ''; }
  }, close);
}
/** Sends a large file and tells how much is done. */
const sendFile = (path, f, tell) => new Promise((ok, no) => {
  const x = new XMLHttpRequest(); x.open('PUT', 'api/' + path); x.upload.onprogress = (e) => { if (e.lengthComputable) tell(e.loaded, e.total); }; x.onerror = () => no(new ApiError(t('e_network')));
  x.onload = () => { let d = {error: 'network'}; try { d = JSON.parse(x.responseText); } catch (e) { /* an answer of the proxy */ } if (x.status < 300) ok(d); else { const e = new ApiError(errorText(d)); e.code = d.error; no(e); } }; x.send(f);
});
function emptyForm(close) {
  return insideForm([h('p', {class: 'soft'}, t('empty_help')), field(t('sv_name'), h('input', {name: 'name', required: true, maxlength: '60', autocomplete: 'off'})), loaderFields({}), memoryField(4096), h('h3', {class: 'line'}, t('new_world')), worldFields({}), h('div', {class: 'stack tight'}, eulaField(), check('start', false, t('start_when_done')))], t('create'),
    (d) => api('servers', {action: 'create', new: {Name: d.name.trim(), MC: d.mc, Loader: d.loader, LoaderV: d.loaderv || '', Memory: +d.memory, EULA: !!d.eula, Start: !!d.start, World: worldOf(d)}}), close);
}
/** All versions of the game itself, also its previews. */
let allGames = null;
const loadGames = async () => allGames || (allGames = await api('choices?all=1'));
const gameKind = (g) => (g.kind === 'release' ? 'release' : /pre|rc/i.test(g.id) && !/snapshot/.test(g.id) ? 'pre' : 'snapshot');
/** A list of versions with a search and kinds. The chosen one is in a hidden field `mc`. */
function gamePicker(now) {
  let kind = 'release', chosen = now || ''; const hidden = h('input', {type: 'hidden', name: 'mc', value: chosen}), list = h('div', {class: 'games', role: 'listbox'}), chips = h('div', {class: 'chips'}), find = h('input', {type: 'search', placeholder: t('game_find'), 'aria-label': t('game_find'), autocomplete: 'off', oninput: () => draw()}); let all = null;
  const draw = () => {
    if (!all) return; const q = find.value.trim().toLowerCase(), l = all.filter((g) => (!kind || gameKind(g) === kind) && g.id.toLowerCase().includes(q)); chips.replaceChildren(...['release', 'snapshot', 'pre', ''].map((k) => h('button', {type: 'button', class: 'chip', 'aria-pressed': String(kind === k), onclick: () => { kind = k; draw(); }}, t('game_' + (k || 'all')), h('span', {class: 'soft'}, num(all.filter((g) => !k || gameKind(g) === k).length)))));
    list.replaceChildren(...l.slice(0, 400).map((g) => h('button', {type: 'button', role: 'option', 'aria-selected': String(g.id === chosen), onclick: () => { chosen = hidden.value = g.id; draw(); }}, h('b', {}, g.id), g === all.find((x) => x.kind === 'release') ? h('span', {class: 'tag good'}, t('game_latest')) : null, g === all[0] && g.kind !== 'release' ? h('span', {class: 'tag'}, t('game_newest')) : null, g.id === now ? h('span', {class: 'tag'}, t('version_now')) : null, h('span', {class: 'grow'}), h('span', {class: 'soft hint'}, new Date(g.time).toLocaleDateString(locale())), h('span', {class: 'soft hint'}, 'Java ' + usualJava(g.id)))), ...(l.length ? [] : [h('div', {class: 'empty'}, t('none_found'))]));
  };
  list.append(h('div', {class: 'empty'}, t('loading'))); loadGames().then((l) => { all = l; if (!chosen) { const r = l.find((g) => g.kind === 'release'); chosen = hidden.value = r ? r.id : ''; } else { const g = l.find((x) => x.id === chosen); if (g) kind = gameKind(g); } draw(); }).catch((e) => { list.replaceChildren(h('div', {class: 'note bad'}, e.message)); });
  return h('div', {class: 'stack tight'}, hidden, h('div', {class: 'row nowrap'}, find), chips, list);
}
function vanillaForm(close) {
  return insideForm([h('p', {class: 'soft'}, t('vanilla_help')), field(t('sv_name'), h('input', {name: 'name', required: true, maxlength: '60', autocomplete: 'off', value: 'Vanilla'})), h('div', {class: 'field'}, h('b', {}, t('mc_version')), gamePicker(), h('span', {class: 'soft hint'}, t('preview_help'))), memoryField(4096), h('h3', {class: 'line'}, t('new_world')), worldFields({}), h('div', {class: 'stack tight'}, eulaField(), check('start', false, t('start_when_done')))], t('create'),
    (d) => api('servers', {action: 'create', new: {Name: d.name.trim(), MC: d.mc, Loader: 'vanilla', LoaderV: '', Memory: +d.memory, EULA: !!d.eula, Start: !!d.start, World: worldOf(d)}}), close);
}
async function changeGame(s) {
  const r = await askUntil({title: t('version_change', s.name), help: t('game_change_help'), ok: t('change'), bad: true, wide: true, check: (d) => (d.mc === s.mc ? t('version_same') : ''), fields: gamePicker(s.mc)}, (d) => api('servers', {action: 'upgrade', id: s.id, mc: d.mc})); if (!r) return; toast(t('job_started')); S.jobs = await api('jobs'); go('servers');
}
async function copyServer(s) {
  const r = await askUntil({title: t('clone_title', s.name), help: t('clone_help'), ok: t('create'), fields: h('div', {class: 'stack', style: {gap: '16px'}}, h('label', {class: 'field'}, h('b', {}, t('sv_name')), h('input', {name: 'name', required: true, maxlength: '60', value: t('copy_of', s.name), autocomplete: 'off'})), memoryField(s.memory))}, (d) => api('servers', {action: 'create', new: {Name: d.name.trim(), From: s.id, Memory: +d.memory}}));
  if (!r) return; toast(t('job_started')); S.jobs = await api('jobs'); go('servers');
}

/* ---- an instance ---- */
/** What stands in the way of a start: the licence and Java. */
async function readyToStart(s) {
  if (!s.eula) { if (!await ask({title: t('eula'), help: t('eula_ask'), ok: t('eula_accept'), fields: h('p', {}, h('a', {href: 'https://aka.ms/MinecraftEULA', target: '_blank', rel: 'noopener noreferrer'}, 'aka.ms/MinecraftEULA'))})) return false; await api('servers', {action: 'eula', id: s.id}); }
  return true;
}
/** Notes about what is missing for a start. */
function startNotes(s) {
  if (s.status === 'stopped' && s.fell) return h('div', {class: 'note bad row space'}, h('span', {class: 'grow'}, t('fell_note', when(s.fell * 1000))), s.report ? button(t('fell_report'), act(() => { S.at = s.id; return openFile(s.report); }), 'small go') : null, button(t('console'), () => go('console', s.id), 'small'), button(t('fell_log'), act(() => { S.at = s.id; return openFile('logs/latest.log'); }), 'small'));
  const j = S.jobs.find((x) => x.kind === 'java' && jobRuns(x)); return s.status === 'stopped' && j ? h('div', {class: 'note space'}, t('java_comes', s.java || s.javaWant)) : null;
}
async function editServer(s) {
  const r = await askUntil({title: t('sv_edit'), ok: t('save'), wide: true, fields: h('div', {class: 'stack', style: {gap: '16px'}},
    h('label', {class: 'field'}, h('b', {}, t('sv_name')), h('input', {name: 'name', required: true, maxlength: '60', value: s.name, autocomplete: 'off'})), memoryField(s.memory),
    h('div', {class: 'pair'}, field('Java', choose(s.java || 0, [...new Set([0, 8, 11, 16, 17, 21, 25, s.java || 0])].sort((a, b) => a - b).map((n) => [n, n ? 'Java ' + n : t('java_auto', s.java ? usualJava(s.mc) : s.javaWant)]), () => {}, {name: 'java'}), t('java_help')), h('label', {class: 'field'}, h('b', {}, t('java_args')), h('input', {name: 'args', maxlength: '2000', value: s.args || '', spellcheck: 'false', autocomplete: 'off', placeholder: '-XX:+UseG1GC'}), h('span', {class: 'soft hint'}, t('java_args_help')))),
    check('auto', s.auto, t('autostart'), t('autostart_help')), check('meter', !s.unmeter, t('meter'), t('meter_help')), check('plain', s.plain, t('plain'), t('plain_about')))},
  (d) => api('servers', {action: 'change', id: s.id, name: d.name.trim(), memory: +d.memory, java: +d.java, args: d.args.trim(), auto: !!d.auto, plain: !!d.plain, unmeter: !d.meter}));
  if (!r) return;
  toast(t(s.status === 'stopped' ? 'saved' : 'saved_restart')); await loadServers(); if (S.view === 'updates' || S.update) await loadUpdate(); drawView();
}
/** The version of Java that Minecraft wants by itself. */
const usualJava = (mc) => (cmpVersion(mc, '26.1') >= 0 ? 25 : cmpVersion(mc, '1.20.5') >= 0 ? 21 : cmpVersion(mc, '1.18') >= 0 ? 17 : cmpVersion(mc, '1.17') >= 0 ? 16 : 8);
/** Another version of the modpack, or only of its loader. The world and own mods stay. */
async function changeVersion(s) {
  if (s.loader === 'vanilla' && !s.pack) return changeGame(s);
  const pack = s.pack && s.pack.source !== 'file' ? s.pack : null; let list = [], fail_ = '';
  try { list = pack ? await api('projects/releases?' + new URLSearchParams({source: pack.source, id: pack.id})) : s.loader === 'vanilla' ? [] : await api('choices?' + new URLSearchParams({mc: s.mc, loader: s.loader})); } catch (e) { fail_ = e.message; }
  let loaders = []; if (pack && s.loader !== 'vanilla') loaders = await api('choices?' + new URLSearchParams({mc: s.mc, loader: s.loader})).catch(() => []);
  const info = h('span', {class: 'soft hint'}), packs = pack ? choose(pack.file, [...(list.some((r) => r.id === pack.file) ? [] : [[pack.file, pack.version || pack.file]]), ...list.map((r) => [r.id, r.name + (r.id === pack.file ? ' – ' + t('version_now') : '') + (r.type === 'release' ? '' : ` (${r.type})`)])], (v) => { const r = list.find((x) => x.id === v); info.textContent = r ? [when(r.date), r.versions.join(', ')].join(' · ') : ''; }, {name: 'release'}) : null, all = pack ? loaders : list, loader = all.length ? choose(s.loaderVersion || all[0], all.map((v) => [v, v]), () => {}, {name: 'loaderv'}) : null;
  if (!packs && !loader) { toast(fail_ || t('version_none'), true); return; }
  const r = await askUntil({title: t('version_change', s.name), help: t('version_change_help'), ok: t('change'), bad: true, wide: true, check: (d) => ((!packs || d.release === pack.file) && (!loader || d.loaderv === s.loaderVersion) ? t('version_same') : ''), fields: [fail_ ? h('div', {class: 'note bad'}, fail_) : null, packs ? h('label', {class: 'field'}, h('b', {}, pack.name || t('modpack')), packs, info) : null, loader ? field(LOADER_NAMES[s.loader], loader, pack ? t('loader_only_help') : null) : null]},
    (d) => api('servers', {action: 'upgrade', id: s.id, ...(packs && d.release !== pack.file ? {release: d.release} : {loaderv: d.loaderv})}));
  if (!r) return; toast(t('job_started')); S.jobs = await api('jobs'); go('servers');
}
async function versionBack(s) { if (await sure(t('version_back'), t('version_back_help'), t('version_back'))) { await api('servers', {action: 'back', id: s.id}); toast(t('done')); await loadServers(); } }
/** Copies settings between servers: from another one to this one, or from this one to more of them. */
const COPY_PARTS = ['rules', 'messages', 'game', 'gamerules', 'copies'];
async function copySettings(parts, s = srv()) {
  const others = S.servers.filter((x) => x.id !== s.id), m = {way: 'from', from: others[0].id, to: new Set(others.length === 1 ? [others[0].id] : []), parts: new Set(parts)};
  const box = h('div', {class: 'stack', style: {gap: '18px'}});
  const tick = (set, v, label, help) => h('label', {class: 'check-line'}, h('input', {type: 'checkbox', checked: set.has(v), onchange: (e) => { if (e.target.checked) set.add(v); else set.delete(v); }}), h('span', {}, label, help ? h('span', {class: 'soft hint block'}, help) : null));
  const draw = () => box.replaceChildren(h('div', {class: 'field'}, h('b', {}, t('cs_way')), segment(m.way, [['from', t('cs_from', s.name)], ['to', t('cs_to', s.name)]], (v) => { m.way = v; draw(); })),
    m.way === 'from' ? field(t('cs_source'), choose(m.from, others.map((x) => [x.id, x.name]), (v) => { m.from = v; })) : h('div', {class: 'field'}, h('b', {}, t('cs_targets')), h('div', {class: 'stack tight'}, others.map((x) => tick(m.to, x.id, x.name)))),
    h('div', {class: 'field'}, h('b', {}, t('cs_parts')), h('div', {class: 'stack tight'}, COPY_PARTS.map((k) => tick(m.parts, k, t('cs_' + k), t('cs_' + k + '_help'))))), h('div', {class: 'note'}, t('cs_never')));
  draw();
  const r = await askUntil({title: t('cs_title'), help: t('cs_help'), ok: t('cs_do'), wide: true, fields: box}, () => {
    const to = m.way === 'from' ? [s.id] : [...m.to];
    if (!to.length || !m.parts.size) throw new ApiError(t(to.length ? 'cs_no_part' : 'cs_no_target'));
    return api('copy', {from: m.way === 'from' ? m.from : s.id, to, parts: COPY_PARTS.filter((k) => m.parts.has(k))});
  });
  if (!r) return;
  const later = r[0].later.map(serverById).filter(Boolean).map((x) => x.name).join(', '); toast(later ? t('cs_later', later) : t('cs_done')); await loadServers(); await loadView(); drawView();
  const again = r[0].restart.map(serverById).filter(Boolean);
  if (again.length && await sure(t('cs_restart'), t('cs_restart_help', again.map((x) => x.name + (x.state && x.state.players.length ? ` (${t('cs_players', num(x.state.players.length))})` : '')).join(', ')), t('restart'))) for (const x of again) await api('server/' + x.id + '/service', {action: 'restart'});
}
/** The button for a page, only when there is another server. */
const copySetButton = (...parts) => (S.servers.length > 1 ? button([icon('copy'), h('span', {}, t('cs_button'))], act(() => copySettings(parts)), 'with-icon', {'data-focus': 'copyset'}) : null);
async function deleteServer(s) {
  const r = await askUntil({title: t('sv_delete_title', s.name), help: t('sv_delete_help'), ok: t('delete'), bad: true, check: (d) => (d.name.trim() === s.name ? '' : t('e_name_differs')), fields: [
    h('label', {class: 'field'}, t('type_name', s.name), h('input', {name: 'name', autocomplete: 'off'})), check('files', false, t('delete_files'), t('delete_files_help'))]},
  (d) => api('servers', {action: 'delete', id: s.id, name: s.name, files: !!d.files}));
  if (!r) return;
  toast(t('sv_deleted')); await loadServers(); if (S.view !== 'servers') go('servers'); else drawView();
}
const serverItems = (s) => [s.name, ...OWN.slice(0, 1).concat(['live', 'map', 'mods', 'files', 'worlds', 'settings', 'access', 'console']).map((v) => [t(v), () => go(v, s.id)]), null, [t('sv_edit'), () => editServer(s)], [t('version_do') + '…', () => changeVersion(s)], [t('version_back') + '…', () => versionBack(s)], [t('clone'), () => copyServer(s)], S.servers.length > 1 ? [t('cs_title') + '…', () => copySettings(['rules', 'messages'], s)] : false, [t('copy_address'), () => copyText(joinAddress(s))], null, [t('delete'), () => deleteServer(s), 'bad']];
function serverCard(s) {
  const g = s.status === 'running' ? s.state : null, open = () => go('overview', s.id);
  const fact = (label, value) => h('div', {}, h('dt', {}, t(label)), h('dd', {}, value));
  return h('section', {class: 'sheet server-card ' + (lampOf(s) || 'on'), oncontextmenu: contextMenu(() => serverItems(s))},
    h('div', {class: 'title'}, packIcon(s.pack && s.pack.icon, 40), h('h2', {class: 'grow'}, h('button', {type: 'button', class: 'link', 'data-focus': 'open' + s.id, onclick: open}, s.name)), s.auto ? h('span', {class: 'tag good', title: t('autostart_help')}, t('autostart_tag')) : null, lamp(s), more(() => serverItems(s), 'sm' + s.id)),
    h('div', {class: 'pad stack', style: {gap: '14px'}},
      s.trouble ? h('div', {class: 'note bad'}, t('bridge_trouble') + ' ' + s.trouble) : null, startNotes(s),
      h('dl', {class: 'hero-facts'}, s.pack && s.pack.name ? fact('modpack', s.pack.name + (s.pack.version ? ' ' + s.pack.version : '')) : null, fact('version', s.version), fact('players', g ? `${g.players.length} / ${g.max}` : '–'), fact('world', g ? `${g.name} · ${t('mode_' + g.mode)}` : s.world || '–'), fact('memory', gigs(s.memory) + ' · Java ' + (s.java || s.javaWant)), fact('uptime', s.status !== 'stopped' && s.since ? duration(Date.now() / 1000 - s.since) : '–')),
      s.status === 'starting' && s.progress ? h('div', {class: 'stack tight', role: 'status'}, h('span', {class: 'soft hint'}, s.progress), h('div', {class: 'busy-bar'}, h('i', {style: {width: Math.max(4, parseFloat((s.progress.match(/[\d.,]+(?=\s*%)/) || ['4'])[0].replace(',', '.'))) + '%'}}))) : null,
      g && g.players.length ? h('div', {class: 'chips'}, g.players.slice(0, 12).map((p) => h('span', {class: 'tag'}, p.name)), g.players.length > 12 ? h('span', {class: 'soft hint'}, '+' + (g.players.length - 12)) : null) : null,
      h('div', {class: 'row'}, serviceButtons(s), button(t('manage'), open, '', {'data-focus': 'manage' + s.id}))));
}
/** One action for more servers at once. */
const MASS = {
  restart: {of: (s) => s.status === 'running', run: (s) => api(`server/${s.id}/service`, {action: 'restart'}), players: true},
  stop: {of: (s) => s.status === 'running' || s.status === 'starting', run: (s) => api(`server/${s.id}/service`, {action: 'stop'}), players: true, bad: true},
  save: {of: (s) => s.status === 'running', run: (s) => api(`server/${s.id}/worlds`, {action: 'save'})},
  copy: {of: (s) => s.status === 'running', run: (s) => api(`server/${s.id}/worlds`, {action: 'copy'})},
  say: {of: (s) => s.status === 'running', run: (s, d) => api(`server/${s.id}/chat`, {text: d.text.trim()})}
};
async function massAction(kind) {
  const m = MASS[kind], list = S.servers.filter((s) => m.of(s) && !s.busy); if (!list.length) { toast(t('mass_none'), true); return; }
  const line = (s) => { const n = s.state ? s.state.players.length : 0; return check('s-' + s.id, true, s.name, n && m.players ? t('players_here', n) : ''); };
  const d = await ask({title: t('mass_' + kind), help: t('mass_' + kind + '_help'), ok: t('mass_' + kind + '_do'), bad: !!m.bad, check: (x) => (list.some((s) => x['s-' + s.id]) ? '' : t('cs_no_target')), fields: h('div', {class: 'stack'}, kind === 'say' ? h('label', {class: 'field'}, t('message'), h('input', {name: 'text', required: true, maxlength: '400', autocomplete: 'off'})) : null, h('div', {class: 'stack tight'}, list.map(line)))});
  if (!d) return; const chosen = list.filter((s) => d['s-' + s.id]), wrong = [];
  await Promise.all(chosen.map((s) => m.run(s, d).catch((e) => wrong.push(s.name + ': ' + e.message))));
  if (wrong.length) toast(wrong.join('\n'), true); else toast(t('mass_done', chosen.length)); await loadServers();
}
const massButtons = () => {
  if (S.servers.length < 2 || !S.servers.some((s) => s.status !== 'stopped')) return null; const n = (k) => S.servers.filter((s) => MASS[k].of(s) && !s.busy).length;
  const b = (k, cls) => button(t('mass_' + k), act(() => massAction(k)), cls, {disabled: !n(k), 'data-focus': 'mass' + k});
  return [b('restart', ''), b('stop', 'bad'), more(() => [t('all_servers'), ...['save', 'copy', 'say'].map((k) => [t('mass_' + k) + '…', () => massAction(k)])], 'mass')];
};
PAGES.servers = () => {
  const order = [...S.servers].sort((a, b) => (b.status !== 'stopped') - (a.status !== 'stopped') || a.name.localeCompare(b.name, locale()));
  return [header(t('servers'), massButtons(), button(t('sv_create'), act(() => createServer()), 'go', {'data-focus': 'create'})),
    S.online ? null : h('div', {class: 'note space'}, t('reconnecting')), S.servers.length ? h('p', {class: 'soft space'}, t('one_runs', location.hostname + ':' + S.port)) : null, jobsPanel(),
    S.servers.length ? h('div', {class: 'server-cards'}, order.map(serverCard)) : S.jobs.length ? null : h('section', {class: 'sheet'}, h('div', {class: 'empty'}, h('p', {}, t('no_servers')), button(t('sv_create'), act(() => createServer()), 'go')))];
};
