'use strict';
/* Worlds: copies, saving, loading, new worlds. A copy is a zip with the whole world. */

async function loadWorlds() { of().worlds = await sapi('worlds'); }
const worldsDo = async (body, done) => { const r = await sapi('worlds', body); if (done) toast(t(done)); await loadWorlds(); drawView(); return r; };
async function makeWorld() {
  await loadWorlds();
  const s = srv(), r = await askUntil({title: t('new_world'), help: t('new_world_help'), ok: t('create'), bad: true, wide: true, fields: h('div', {class: 'stack', style: {gap: '16px'}}, worldFields(of().worlds.next))}, (d) => sapi('worlds', {action: 'new', new: worldOf(d)}));
  if (r) { toast(t('new_world_made', s.name)); await loadWorlds(); drawView(); }
}
PAGES.worlds = () => {
  const d = of().worlds, s = srv(), g = game();
  const file = h('input', {type: 'file', accept: '.zip', class: 'sr', tabindex: '-1', onchange: act(async () => {
    const f = file.files[0]; if (!f) return;
    toast(t('uploading')); await sapi('worlds/file?file=' + encodeURIComponent(f.name), undefined, {method: 'PUT', body: f}); toast(t('uploaded')); await loadWorlds(); drawView();
  })});
  const head = header(t('worlds'), g ? button(t('save_now'), act(() => worldsDo({action: 'save'}, 'world_saved')), '', {'data-focus': 'wsave'}) : null, button(t('upload'), () => file.click(), '', {'data-focus': 'wup'}), file, button(t('new_world'), act(makeWorld), 'bad', {'data-focus': 'wnew'}));
  if (!d) return [head, h('div', {class: 'empty'}, t('loading'))];
  const plain = (w) => w.file.replace(/\.zip$/, '');
  const load = async (w) => { if (await ask({title: t('load_ask', plain(w)), help: t('load_help') + (g && g.players.length ? ' ' + t('players_here', g.players.length) : ''), ok: t('load')})) { await worldsDo({action: 'load', file: w.file, auto: w.auto, saved: w.saved}, 'world_loaded'); } };
  const drop = async (w) => { if (await sure(t('delete_ask', plain(w)), t('delete_help'), t('delete'))) await worldsDo({action: 'delete', file: w.file, auto: w.auto, saved: w.saved}, 'deleted'); };
  const url = (w) => `api/server/${s.id}/worlds/file?file=${encodeURIComponent(w.file)}${w.auto ? '&auto=1' : ''}${w.saved ? '&saved=1' : ''}`;
  // the state of now, or a file that is there already, under a name
  const named = async (w) => {
    const now = w.current, r = await askUntil({title: t(now ? 'copy_title' : w.saved ? 'rename' : 'name_it'), help: t(now ? 'copy_help' : 'name_it_help'), ok: t(w.saved ? 'rename' : 'save'),
      fields: h('label', {class: 'field'}, t('name'), h('input', {name: 'name', required: true, maxlength: '60', value: now ? plain(w) + ' ' + new Date().toISOString().slice(0, 10) : plain(w)}))}, (x) => sapi('worlds', {action: now ? 'copy' : 'rename', file: w.file, auto: w.auto, saved: w.saved, name: x.name.trim()}));
    if (r) { toast(t('copied_world')); await loadWorlds(); drawView(); }
  };
  const naming = (w) => t(w.current ? 'make_copy' : w.saved ? 'rename' : 'name_it');
  const items = (w) => [plain(w), w.current ? null : [t('load'), () => load(w)], [naming(w), () => named(w)], [t('download'), () => { h('a', {href: url(w), download: w.file}).click(); }], w.current ? false : null, w.current ? false : [t('delete'), () => drop(w), 'bad']];
  const row = (w) => h('tr', {oncontextmenu: contextMenu(() => items(w)), class: w.current ? 'on' : null}, h('td', {}, h('b', {class: 'file-name'}, plain(w)), ' ', w.current ? h('span', {class: 'tag good'}, t('current')) : null, w.head && w.head.name ? h('div', {class: 'soft hint'}, [w.head.name, w.head.version, t('mode_' + w.head.mode) + (w.head.hard ? ' · hardcore' : ''), t('days_n', num(w.head.days)), w.head.seed ? t('seed') + ': ' + w.head.seed : null].filter(Boolean).join(' · ')) : null),
    h('td', {class: 'nowrap'}, when(w.time)), h('td', {class: 'num'}, size(w.size)), h('td', {}, h('div', {class: 'row end'},
      w.current ? null : button(t('load'), act(() => load(w)), 'small'), button(naming(w), act(() => named(w)), 'small'), h('a', {class: 'btn small plain-link', href: url(w), download: w.file}, t('download')), w.current ? null : button(t('delete'), act(() => drop(w)), 'small bad'))));
  const table = (list, none) => (list.length ? h('div', {class: 'table'}, h('table', {}, h('thead', {}, h('tr', {}, h('th', {}, t('file')), h('th', {}, t('time')), h('th', {class: 'num'}, t('size')), h('th', {}, h('span', {class: 'sr'}, t('action'))))), h('tbody', {}, list.map(row)))) : h('div', {class: 'empty'}, t(none)));
  const now = d.worlds.find((w) => w.current);
  const plan = (more) => act(() => worldsDo({action: 'plan', every: d.every, keep: d.keep, ...more}, 'saved'))();
  return [head, h('div', {class: 'stack'},
    s.status === 'stopped' ? h('div', {class: 'note'}, t('worlds_stopped')) : null,
    panel([t('my_worlds')], table(d.worlds.filter((w) => !w.auto && !w.saved), 'no_worlds')),
    panel([t('named_saves'), now ? button(t('make_copy'), act(() => named(now)), 'small go', {'data-focus': 'wnamed'}) : null], h('div', {class: 'pad soft hint'}, t('named_saves_help')), table(d.worlds.filter((w) => w.saved), 'no_saves')),
    panel([t('auto_copies')], h('div', {class: 'pad row plan'}, h('label', {class: 'row'}, t('copy_every'), choose(d.every, [...new Set([0, 1, 2, 3, 6, 12, 24, 48, 168, d.every])].sort((a, b) => a - b).map((n) => [n, n ? (n < 24 ? spell(n, 'hour') : spell(n / 24, 'day')) : t('plan_off')]), (v) => plan({every: +v}), {'data-focus': 'every'})),
      h('label', {class: 'row'}, t('copy_keep'), choose(d.keep, [...new Set([1, 3, 5, 7, 10, 14, 30, 60, d.keep])].sort((a, b) => a - b).map((n) => [n, n]), (v) => plan({keep: +v}), {'data-focus': 'keep'})), h('span', {class: 'soft hint'}, t('auto_copies_help'))),
    table(d.worlds.filter((w) => w.auto), 'no_copies')))];
};
