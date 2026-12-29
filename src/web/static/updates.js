'use strict';
/* ---- updates of MCAdmin, Java, the catalogue of mods and pictures ---- */
const UPDATE_STEPS = [['start', 'upd_start'], ['download', 'upd_download'], ['verify', 'upd_verify'], ['install', 'upd_install_step'], ['restart', 'upd_restart']];
const appJob = () => S.update && S.update.job;
const updateRunning = () => !!appJob() && UPDATE_STEPS.some(([s]) => s === appJob().state);
const picturesRunning = () => !!(S.update && S.update.pictures.job.running), syncRunning = () => !!(S.update && S.update.mods.job.running);
// Snapshots named by a week belong to these versions, newer ones have the version in the name.
const WEEKLY = [['25w41', '1.21.11'], ['25w31', '1.21.9'], ['25w15', '1.21.6'], ['25w02', '1.21.5'], ['24w44', '1.21.4'], ['24w33', '1.21.2'], ['24w18', '1.21'], ['23w51', '1.20.5'], ['23w40', '1.20.3'], ['23w31', '1.20.2'], ['23w12', '1.20'], ['23w03', '1.19.4'], ['22w42', '1.19.3'], ['22w11', '1.19'], ['22w03', '1.18.2'], ['21w37', '1.18'], ['20w45', '1.17'], ['20w06', '1.16'], ['19w34', '1.15'], ['18w43', '1.14'], ['17w43', '1.13'], ['13w01', '1.7']];
const versionParts = (v) => { if (/^\d\dw\d\d/.test(v)) v = (WEEKLY.find((w) => v.slice(0, 5) >= w[0]) || ['', v])[1]; return (String(v).match(/\d+/g) || []).map(Number); };
function cmpVersion(a, b) { const x = versionParts(a), y = versionParts(b); for (let i = 0; i < Math.max(x.length, y.length); i++) if ((x[i] || 0) !== (y[i] || 0)) return (x[i] || 0) - (y[i] || 0); return 0; }
const foundIn = (p) => (p.found && (p.found.releases || p.found.games)) || [];
/** What the last look for newer things has found: java:21:NAME or pack:SERVER:ID:NAME. */
const newThings = () => foundIn(S.update.game).map((x) => { const [kind, id, ...rest] = x.split(':'); return kind === 'pack' ? {kind, server: id, id: rest[0], name: rest.slice(1).join(':')} : {kind, id, name: rest.join(':')}; }).filter((x) => (x.kind === 'java' ? S.update.game.javas.some((j) => String(j.major) === x.id && j.name !== x.name) : serverById(x.server) && (serverById(x.server).pack || {}).file !== x.id));
const updatesFound = () => (S.update ? foundIn(S.update).length + newThings().length : 0);
let updateTimer = null;
async function loadUpdate() {
  S.update = await api('update');
  if (S.drafts.updateUrl === undefined) S.drafts.updateUrl = S.update.url;
  refreshTop(); watchUpdate();
}
/** Follows a running update. The web service restarts during its own one, so missing answers are expected. */
function watchUpdate() {
  clearTimeout(updateTimer);
  if (!updateRunning() && !syncRunning() && !picturesRunning()) return;
  updateTimer = setTimeout(async () => {
    const state = () => (appJob() || {}).state + JSON.stringify([S.update.pictures.job, S.update.mods.job]), before = state(), taking = picturesRunning();
    try { S.update = await api('update'); } catch (e) { if (appJob() && appJob().state === 'install') S.update.job.state = 'restart'; }
    if (!S.me) return;
    if (S.update.version !== S.me.version) { location.reload(); return; }
    if (taking && !picturesRunning()) for (const k of Object.keys(libraries)) delete libraries[k];
    if (state() !== before) { refreshTop(); if (S.view === 'updates') refreshView(); }
    watchUpdate();
  }, 1500);
}
async function saveUpdateUrl(url) {
  await api('update', {action: 'url', url});
  delete S.drafts.updateUrl;
  toast(t('upd_url_saved')); await loadView();
}
const checkNow = (kind) => act(async () => { try { await api('update', {action: 'check', kind}); } finally { await loadUpdate(); drawView(); } });
async function installUpdate(kind, version) {
  if (!await ask({title: t('upd_ask', version), help: t('upd_ask_help'), ok: t('upd_install', version)})) return;
  await api('update', {action: 'install', kind, version});
  await loadUpdate(); drawView();
}
/** The stages of a running update: finished ones are ticked, the current one turns. */
function updateSteps(j) {
  const steps = UPDATE_STEPS, at = steps.findIndex(([s]) => s === j.state);
  return h('div', {class: 'pad progress'},
    h('div', {class: 'row', role: 'status'}, h('b', {class: 'grow'}, t('upd_running', j.version)), h('span', {class: 'soft'}, t('upd_step', at + 1, steps.length, t(steps[at][1])))),
    h('ol', {class: 'steps'}, steps.map(([, label], i) => h('li', {class: i < at ? 'done' : i === at ? 'now' : null, 'aria-current': i === at ? 'step' : null}, h('span', {class: 'dot', 'aria-hidden': 'true'}, i < at ? icon('check') : String(i + 1)), h('span', {}, t(label))))),
    h('div', {class: 'soft hint'}, t('upd_wait')));
}
function updateJob(j) {
  if (!j) return null;
  if (updateRunning()) return updateSteps(j);
  if (j.state === 'done') return h('div', {class: 'pad soft'}, `${t('upd_done', j.version)} · ${when(j.time)}`);
  const log = j.error === 'update_install', tail = h('pre', {class: 'log-tail', tabindex: '0'}, j.detail);
  setTimeout(() => { tail.scrollTop = tail.scrollHeight; });
  return h('div', {class: 'pad'}, h('div', {class: 'note bad'}, h('b', {}, `${t('upd_failed', j.version)} · ${when(j.time)}`), h('div', {}, errorText({error: j.error, detail: log ? '' : j.detail})), log && j.detail ? tail : null));
}
const lastCheck = (f, some) => h('div', {class: 'pad stack', style: {gap: '6px'}}, f && f.error ? h('div', {class: 'note bad'}, errorText(f)) : some ? null : h('div', {}, t(f ? 'upd_none' : 'upd_unknown')), f ? h('div', {class: 'soft hint'}, t(f.auto ? 'upd_checked_auto' : 'upd_checked', when(f.time))) : null);
/** How far a work is. Without a known end the bar only shows that something goes on. */
const workBar = (title, done, whole, text) => h('div', {class: 'pad stack tight', role: 'status'}, h('b', {}, title),
  h('div', {class: 'busy-bar', role: 'progressbar', 'aria-label': title, 'aria-valuenow': whole ? String(Math.min(100, Math.round(done / whole * 100))) : null}, h('i', {style: {width: (whole ? Math.max(2, Math.min(100, done / whole * 100)) : 100) + '%'}})), h('span', {class: 'soft hint'}, text));
const bytesOf = (j) => (j.whole ? `${bytes(j.done)} / ${bytes(j.whole)}` : j.done ? bytes(j.done) : '');
/** The application: its version, the last check, a running update and the versions on offer. */
function appPanel() {
  const p = S.update, busy = updateRunning(), list = foundIn(p);
  return panel(['MCAdmin', h('span', {class: 'soft'}, t('upd_installed')), h('b', {}, p.version || '–'), button(t('upd_check'), checkNow('app'), list.length ? '' : 'go', {disabled: busy, 'data-focus': 'check-app'})],
    updateJob(p.job), updateRunning() ? null : [lastCheck(p.found, list.length), list.map((r, i) => h('div', {class: 'pad stack line-top', style: {gap: '10px'}},
      h('div', {class: 'row'}, h('b', {}, r.version), h('span', {class: 'soft grow'}, `${new Date(r.date).toLocaleDateString(locale(), {dateStyle: 'medium'})} · ${bytes(r.size)}`), button(t('upd_install', r.version), act(() => installUpdate('app', r.version)), i ? '' : 'go', {disabled: busy, 'data-focus': 'install-app-' + i})),
      r.notes ? h('div', {class: 'notes', lang: 'en', tabindex: '0'}, r.notes) : null))],
    h('div', {class: 'pad soft hint line-top'}, t('upd_about')));
}
/** Versions of Java. Every instance takes the one that its game wants. */
function gamePanel() {
  const g = S.update.game, news = newThings(), busy = S.jobs.some((j) => j.kind === 'java' && jobRuns(j)), packs = news.filter((x) => x.kind === 'pack'), missing = [...new Set(S.servers.filter((s) => !g.javas.some((j) => j.major === (s.java || s.javaWant))).map((s) => s.java || s.javaWant))].sort((a, b) => b - a);
  const install = (n) => act(async () => { await api('update', {action: 'java', kind: 'game', version: String(n)}); S.jobs = await api('jobs'); toast(t('job_started')); drawView(); });
  const remove = (n) => act(async () => { if (await sure(t('java_remove_ask', n), t('java_remove_help'), t('remove'))) { await api('update', {action: 'remove', kind: 'game', version: String(n)}); await loadUpdate(); drawView(); } });
  return panel([t('java_title'), button(t('java_add') + '…', act(async () => { const d = await ask({title: t('java_add'), help: t('java_add_help'), ok: t('upd_install', 'Java'), fields: field('Java', choose(21, [25, 21, 17, 16, 11, 8].map((n) => [n, 'Java ' + n]), () => {}, {name: 'n'}))}); if (d) await install(+d.n)(); }), '', {disabled: busy, 'data-focus': 'javaadd'}), button(t('upd_check'), checkNow('game'), news.length ? '' : 'go', {'data-focus': 'check-game'})],
    S.jobs.filter((j) => j.kind === 'java' && jobRuns(j)).map((j) => workBar(j.name + ' · ' + t('job_' + j.step), j.done, j.whole, bytesOf(j))),
    missing.map((n) => h('div', {class: 'pad row line-top'}, h('span', {class: 'grow'}, t('java_missing', n)), button(t('upd_install', 'Java ' + n), install(n), 'go small', {disabled: busy}))),
    g.javas.length ? h('div', {class: 'opts'}, g.javas.map((j) => { const x = news.find((y) => y.kind === 'java' && y.id === String(j.major)); return h('div', {class: 'opt'}, h('div', {class: 'what'}, h('b', {}, 'Java ' + j.major), h('div', {class: 'help'}, [j.name, j.used.length ? t('used_by', j.used.join(', ')) : t('not_used')].filter(Boolean).join(' · '))), h('div', {class: 'ctl'}, x ? button(t('upd_install', x.name), install(j.major), 'small go', {disabled: busy, 'data-focus': 'java' + j.major}) : null, button(t('remove'), remove(j.major), 'small bad', {disabled: busy || j.used.length > 0, 'data-focus': 'rmj' + j.major}))); })) : h('div', {class: 'pad soft'}, t('java_none')),
    h('div', {class: 'line-top'}, lastCheck(g.found, news.length)),
    packs.map((x) => h('div', {class: 'pad row line-top'}, h('span', {class: 'grow'}, h('b', {}, serverName(x.server)), ' ', t('pack_newer', x.name)), button(t('version_do'), act(() => changeVersion(serverById(x.server))), 'small go'))),
    h('div', {class: 'pad soft hint line-top'}, t('java_about')));
}
/** The database of mods from both catalogues, for versions of all instances. */
function modsPanel() {
  const m = S.update.mods, j = m.job, f = m.found, sync = (body, done) => act(async () => { try { await api('sync', body); if (done) toast(t(done)); } finally { await loadUpdate(); drawView(); } }); // also after a refusal, something may run already
  const total_ = Object.values(m.counts).reduce((a, b) => a + b, 0);
  return panel([t('sync_title'), j.running ? button(t('stop'), sync({action: 'stop'}), 'small bad') : button(t(total_ ? 'sync_again' : 'sync_now'), sync({action: 'start', icons: true}, 'sync_started'), total_ ? '' : 'go', {'data-focus': 'sync', disabled: !m.targets.length})],
    j.running ? workBar(j.now === 'icons' ? t('sync_icons') : t('sync_runs', j.now || '…'), j.done, j.whole, j.now === 'icons' ? `${num(j.done)} / ${num(j.whole)}` : j.whole ? t('sync_state', num(j.done), num(j.whole), num(j.found)) : '') : j.error ? h('div', {class: 'pad'}, h('div', {class: 'note bad'}, errorText(j))) : null,
    h('div', {class: 'opts line-top'}, h('div', {class: 'opt'}, h('div', {class: 'what'}, h('b', {}, t('sync_have', num(total_))), h('div', {class: 'help'}, Object.entries(m.counts).map(([k, n]) => `${SOURCES[k] || k}: ${num(n)}`).join(' · ') || t('sync_none'))), h('div', {class: 'ctl'}, f ? h('span', {class: 'soft hint'}, when(f.time)) : null)),
      h('div', {class: 'opt'}, h('div', {class: 'what'}, h('b', {}, t('sync_targets')), h('div', {class: 'help'}, m.targets.length ? m.targets.map((x) => `${x[0]} ${LOADER_NAMES[x[1]] || x[1]}`).join(' · ') : t('sync_no_targets')))),
      h('div', {class: 'opt'}, h('div', {class: 'what'}, h('b', {}, t('curse_key')), h('div', {class: 'help'}, t(m.key ? 'curse_key_has' : 'curse_key_help'), ' ', h('a', {href: 'https://console.curseforge.com/', target: '_blank', rel: 'noopener noreferrer'}, 'console.curseforge.com'))), h('div', {class: 'ctl'}, m.key ? button(t('remove'), act(async () => { if (await sure(t('curse_key_remove'), t('curse_key_remove_help'), t('remove'))) await sync({action: 'key', key: ''}, 'saved')(); }), 'small bad') : null, button(t(m.key ? 'change' : 'curse_key_set'), act(async () => { const r = await askUntil({title: t('curse_key'), help: t('curse_key_help'), ok: t('save'), fields: passwordField('key', 'curse_key', {required: true, maxlength: '200', 'data-1p-ignore': '', 'data-lpignore': 'true', 'data-bwignore': ''})}, (d) => api('sync', {action: 'key', key: d.key.trim()})); if (r) { toast(t('curse_key_ok')); await loadUpdate(); drawView(); } }), 'small ' + (m.key ? '' : 'go'), {'data-focus': 'cursekey'})))),
    h('div', {class: 'pad soft hint line-top'}, t('sync_about')));
}
/** Pictures and names of the game itself, for the map, the live view and the catalogue. */
function picturesPanel() {
  const p = S.update.pictures, j = p.job, f = p.found, start = act(async () => { try { await api('update', {action: 'check', kind: 'pictures'}); } finally { await loadUpdate(); drawView(); } });
  return panel([t('pics_title'), j.need.length || j.running ? button(t('pics_load'), start, 'go', {disabled: j.running, 'data-focus': 'pics'}) : null],
    j.running ? workBar(t('pics_running', j.version || '…'), j.done, j.whole, bytesOf(j)) : f && f.error && j.need.length ? h('div', {class: 'pad'}, h('div', {class: 'note bad'}, h('b', {}, `${t('pics_failed')} · ${when(f.time)}`), h('div', {}, errorText(f)))) : null,
    h('div', {class: 'opts'}, h('div', {class: 'opt'}, h('div', {class: 'what'}, h('b', {}, t('pics_have')), h('div', {class: 'help'}, j.have.length ? j.have.join(', ') : t('pics_none'))), h('div', {class: 'ctl'}, j.need.length ? h('span', {class: 'tag bad'}, t('pics_need', j.need.join(', '))) : j.have.length ? h('span', {class: 'tag good'}, t('done')) : null))),
    h('div', {class: 'pad soft hint line-top'}, t('pics_about')));
}
/** When to look for new versions. Every change is saved at once. */
function planRow(kind) {
  const plan = (kind === 'app' ? S.update : S.update[kind]).plan;
  const save = (p) => act(async () => { await api('update', {action: 'plan', kind, plan: {every: p.every, day: p.day, time: p.time}}); await loadUpdate(); drawView(); }, 'saved')();
  return [h('b', {}, {app: 'MCAdmin', game: t('plan_game'), mods: t('plan_mods')}[kind]), planFields(plan, save, 'plan-' + kind)];
}
PAGES.updates = () => {
  const u = S.update;
  if (!u) return [header(t('updates')), h('div', {class: 'empty'}, t('loading'))];
  const busy = updateRunning();
  const form = h('form', {class: 'pad stack', style: {gap: '12px'}, onsubmit: act(() => saveUpdateUrl(S.drafts.updateUrl))},
    h('label', {class: 'field'}, t('upd_url'), draft('updateUrl', {type: 'url', required: true, pattern: 'https://.+', maxlength: '500', spellcheck: 'false', autocomplete: 'off', 'data-focus': 'updateUrl'})),
    h('div', {class: 'soft'}, t('upd_url_help')),
    h('div', {class: 'row'}, h('button', {class: 'btn go', disabled: busy}, t('save')), u.url === u.default ? null : button(t('upd_default'), act(() => saveUpdateUrl(u.default)), '', {disabled: busy})));
  return [header(t('updates')), h('div', {class: 'stack'}, appPanel(), gamePanel(), modsPanel(), picturesPanel(),
    panel([t('plan_title')], h('div', {class: 'pad stack', style: {gap: '12px'}}, h('div', {class: 'soft'}, t('plan_help')), h('div', {class: 'plans'}, ['app', 'game', 'mods'].map(planRow)), h('div', {class: 'soft hint'}, t('plan_zone', u.now, u.zone)))),
    panel([t('upd_source')], form))];
};
