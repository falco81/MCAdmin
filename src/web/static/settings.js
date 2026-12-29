'use strict';
/* Settings of the game: the file server.properties and what can be changed while it runs. */

async function loadSettings() { if (S.at) [of().settings, of().rules] = await Promise.all([sapi('settings'), sapi('rules')]); }
/** The world of now and the ones that come next. Its seed and type are given when it is made. */
function worldSettings(s) {
  const g = game(), more = (v) => () => { go('world'); S.worldTab = v; drawView(); loadView().catch(report); };
  return [panel([t('ws_now'), button(t('new_world'), act(makeWorld), 'small bad', {'data-focus': 'wsnew'})], g ? h('div', {class: 'pad'}, worldFacts(g)) : h('p', {class: 'pad soft'}, t('ws_offline')),
    g ? h('div', {class: 'opts'}, h('div', {class: 'opt'}, h('div', {class: 'what'}, t('difficulty'), h('div', {class: 'help'}, t('mode_help'))), h('div', {class: 'ctl'}, modeSelect(g))), h('div', {class: 'opt'}, h('div', {class: 'what'}, t('ws_rest'), h('div', {class: 'help'}, t('ws_rest_help'))), h('div', {class: 'ctl'}, button(t('wt_all'), more('all'), 'small')))) : null,
    h('p', {class: 'pad soft hint'}, t('ws_help'))), of().rules ? [plannedPanel(of().rules), panel([t('ws_when')], of().rules.rules.filter((r) => ['new_world', 'restart'].includes(r.key)).map((r) => ruleRow(r)))] : null];
}
const settingGroups = ['world', 'server', 'play', 'speed'];
const choiceText = (x, v) => (x.key === 'difficulty' ? t('mode_' + ['peaceful', 'easy', 'normal', 'hard'].indexOf(v)) : x.key === 'gamemode' ? t('gm_' + ['survival', 'creative', 'adventure', 'spectator'].indexOf(v)) : v);
const settingName = (x) => t('set_' + x.key.replaceAll('-', '_'));
const settingHelp = (x) => { const k = 'seth_' + x.key.replaceAll('-', '_'); return TEXT[k] ? t(k) : ''; };
async function putSetting(x, value) {
  try { const r = await sapi('settings', {key: x.key, value}); toast(t(r.restart ? 'saved_restart' : 'saved')); if (r.restart) of().waits = (of().waits || new Set()).add(x.key); } finally { await loadSettings().catch(report); drawView(); }
}
function settingControl(x, value) {
  const label = settingName(x), shown = value === undefined ? x.default : value;
  if (x.type === 'bool') return toggle(shown === 'true', label, (v) => act(() => putSetting(x, v ? 'true' : 'false'))(), 'set' + x.key);
  if (x.type === 'choice') return choose(shown, x.choices.map((v) => [v, choiceText(x, v)]), (v) => act(() => putSetting(x, v))(), {'aria-label': label, 'data-focus': 'set' + x.key});
  const b = h('button', {class: 'btn go small', hidden: true}, t('save'));
  const i = h('input', {type: x.type === 'int' ? 'number' : 'text', value: shown, min: x.type === 'int' ? String(x.min || 0) : null, max: x.type === 'int' ? String(x.max) : null, maxlength: x.type === 'int' ? null : String(x.max), 'aria-label': label, 'data-focus': 'set' + x.key, oninput: () => { b.hidden = i.value === shown; }});
  return h('form', {class: 'row', onsubmit: act(() => putSetting(x, i.value.trim()))}, b, i);
}
function settingRow(x, values) {
  const info = [x.type === 'int' ? t('range', num(x.min || 0), num(x.max)) : null, x.default !== '' && x.type !== 'bool' ? t('default_value', x.type === 'choice' ? choiceText(x, x.default) : x.default) : x.type === 'bool' ? t('default_value', t(x.default === 'true' ? 'on' : 'off')) : null].filter(Boolean).join('; ');
  return h('div', {class: 'opt'}, h('div', {class: 'what'}, h('div', {}, settingName(x), ' ', x.live ? null : h('span', {class: 'tag', title: t('after_restart_help')}, t('after_restart'))),
    settingHelp(x) ? h('div', {class: 'help'}, settingHelp(x)) : null, h('div', {class: 'help'}, h('code', {}, x.key), info ? ' ' + info : '')), h('div', {class: 'ctl'}, settingControl(x, values[x.key])));
}
PAGES.settings = () => {
  const d = of().settings, s = srv(), waits = s.status === 'running' && of().waits && of().waits.size;
  const head = header(t('settings'), copySetButton('game'), button([icon('settings'), h('span', {}, t('sv_edit'))], act(() => editServer(s)), 'with-icon', {'data-focus': 'edit'}));
  if (!d) return [head, h('div', {class: 'empty'}, t('loading'))];
  const q = plainText(S.find.trim()), list = q ? d.settings.filter((x) => plainText([x.key, settingName(x), settingHelp(x)].join(' ')).includes(q)) : d.settings.filter((x) => x.group === S.cat);
  const search = h('input', {type: 'search', id: 'find', placeholder: t('search'), 'aria-label': t('search'), value: S.find, oninput: (e) => { S.find = e.target.value; const p = e.target.selectionStart; drawView(); $('find').focus(); $('find').setSelectionRange(p, p); }});
  return [head, waits ? h('div', {class: 'note row space'}, h('span', {class: 'grow'}, t('restart_needed')), button(t('restart'), act(async () => { await service(s, 'restart'); delete of().waits; }), 'go')) : null, h('div', {class: 'set'},
    h('div', {class: 'stack side', style: {gap: '12px'}}, search, h('div', {class: 'cats'}, settingGroups.map((g) => h('button', {type: 'button', 'aria-pressed': String(!q && g === S.cat), onclick: () => { S.cat = g; S.find = ''; drawView(); }}, t('setg_' + g))))),
    h('div', {class: 'stack'}, !q && S.cat === 'world' ? worldSettings(s) : list.length ? panel([q ? t('all_found') : t('setg_' + S.cat)], h('div', {class: 'opts'}, list.map((x) => settingRow(x, d.values)))) : h('div', {class: 'empty'}, t('none_found')),
      !q && S.cat === 'server' && d.others.length ? panel([t('set_others')], h('div', {class: 'pad stack tight'}, h('p', {class: 'soft hint'}, t('set_others_help')), h('div', {}, button(t('open_file'), () => openFile('server.properties'), 'small')), h('pre', {class: 'guide'}, d.others.join('\n')))) : null))];
};
