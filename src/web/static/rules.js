'use strict';
/* Rules of a server: words for players and rules that the server keeps by itself. */

async function loadRules() { of().rules = await sapi('rules'); }
async function rulesDo(body) {
  try { await sapi('rules', body); } finally { await loadRules().catch(report); drawView(); }
}
const withValue = (fn) => (v) => act(() => fn(v))();
const FORGET = [5, 15, 30, 60, 180, 720, 1440, 10080, 43200, -1], BAN_WITHIN = [1, 7, 14, 30, 90, 180, 365], BAN_LENGTH = [1, 3, 7, 14, 30, 60, 90, 180, 365, -1];
const OFFENCES = ['bad_words', 'flood', 'repeat', 'caps', 'links', 'real_name', 'decent_names', 'team_names', 'name_changes'];
const RULE_GROUPS = ['players', 'chat', 'votes', 'events', 'words'];
const theRule = (k) => of().rules.rules.find((r) => r.key === k), isOn = (k) => theRule(k).on;
const leadsToBan = (r) => r.on && isOn('auto_ban') && theRule('auto_ban').counts.includes(r.key);
const ruleLang = () => { const l = of().rules.lang; return l === 'both' ? (LANG === 'cs' ? 'cs' : 'en') : l; };
const ruleBody = (r, more) => ({action: 'rule', key: r.key, rule: {on: r.on, number: r.number || 0, words: r.words || '', text: r.text || '', forget: r.forget || 0, within: r.within || 0, length: r.length || 0, counts: r.counts || [], options: r.options || {}, ...more}});
const weekdayName = (d, form = 'long') => new Date(Date.UTC(2023, 0, 1 + d)).toLocaleDateString(locale(), {weekday: form, timeZone: 'UTC'});
/** A list with the present value in it, whatever it is. */
const withNow = (list, v) => (list.includes(v) ? list : [...list, v].sort((a, b) => (a < 0 ? 1e9 : a) - (b < 0 ? 1e9 : b)));

/** When to look for new versions and when other things happen: never, every day or every week. */
function planFields(plan, set, focus) {
  return h('div', {class: 'row plan'}, choose(plan.every, [['off', t('plan_off')], ['day', t('plan_day')], ['week', t('plan_week')]], (v) => set({...plan, every: v}), {'aria-label': t('plan_every'), 'data-focus': focus}),
    plan.every === 'week' ? choose(plan.day, [1, 2, 3, 4, 5, 6, 0].map((d) => [d, weekdayName(d)]), (v) => set({...plan, day: +v}), {'aria-label': t('plan_weekday'), 'data-focus': focus + 'd'}) : null,
    plan.every === 'off' ? null : h('input', {type: 'time', required: true, value: plan.time, 'aria-label': t('time'), 'data-focus': focus + 't', onchange: (e) => { if (e.target.value) set({...plan, time: e.target.value.slice(0, 5)}); }}));
}

async function switchRule(r, on) {
  if (on && (r.key === 'new_world' || r.key === 'restart' && r.options.with === 1) && !await sure(t('gr_on_title', t('grn_' + r.key)), t('gr_on_world', r.sentence[ruleLang()]), t('gr_on_ok'))) { drawView(); return; }
  if (on && r.key === 'invited' && !r.words.trim()) { await changeRule({...r, on: true}); drawView(); return; }
  await rulesDo(ruleBody(r, {on}));
}
/** The other numbers of a rule. The definition of an option has its limits, the rule its values. */
function optionFields(r, v) {
  const o = v.options, box = h('div', {class: 'stack', style: {gap: '18px'}});
  const pick = (d, items, more) => h('select', {onchange: (e) => { o[d.key] = +e.target.value; if (more) draw(); }}, items.map(([n, l]) => h('option', {value: n, selected: n === o[d.key]}, l)));
  const label = (d) => t(TEXT[`gro_${r.key}_${d.key}`] ? `gro_${r.key}_${d.key}` : 'gro_' + d.key), help = (d) => (TEXT[`grh_${r.key}_${d.key}`] ? t(`grh_${r.key}_${d.key}`) : null);
  const draw = () => { if (v.changed) v.changed(); box.replaceChildren(...r.optionDefs.filter((d) => d.kind !== 'weekday' || o.every === 1).map((d) => field(label(d),
    d.kind === 'choice' ? pick(d, d.choices.map((c, i) => [i, t('grc_' + c)]), true)
      : d.kind === 'weekday' ? pick(d, [1, 2, 3, 4, 5, 6, 0].map((n) => [n, weekdayName(n)]))
        : d.kind === 'clock' ? h('input', {type: 'time', required: true, value: `${String(Math.floor(o[d.key] / 60)).padStart(2, '0')}:${String(o[d.key] % 60).padStart(2, '0')}`, oninput: (e) => { const [a, b] = e.target.value.split(':'); if (b) o[d.key] = +a * 60 + +b.slice(0, 2); }})
          : h('input', {type: 'number', required: true, min: String(d.limits[1]), max: String(d.limits[2]), value: String(o[d.key]), oninput: (e) => { o[d.key] = +e.target.value; }}), help(d)))); };
  draw();
  return box;
}
/** Items for new players with their names instead of numbers. */
function giftFields(v) {
  const list = v.words.split(',').map((x) => { const [id, n] = x.trim().split('='); return [id, +n || 1]; }).filter((x) => x[0]), box = h('div', {class: 'stack tight'}), name = (id) => itemTitle(id);
  const put = () => { v.words = list.map((x) => x.join('=')).join(', '); };
  const draw = () => box.replaceChildren(...list.map((x, i) => h('div', {class: 'row gift'}, library() ? itemPicture(x[0], 28) : null, h('span', {class: 'grow'}, name(x[0])), h('input', {type: 'number', class: 'short', min: '1', max: '6400', required: true, value: String(x[1]), 'aria-label': t('amount'), oninput: (e) => { x[1] = +e.target.value; put(); }}),
    h('button', {class: 'icon', type: 'button', title: t('remove'), 'aria-label': t('remove'), onclick: () => { list.splice(i, 1); put(); draw(); }}, icon('close')))), library() ? h('div', {}, button(t('gift_add'), act(async () => {
    const d = await pickItem({title: t('gift_add'), ok: t('add')});
    if (d) { list.push([d.id, d.n]); put(); draw(); }
  }), 'small')) : h('div', {class: 'note'}, t('gift_offline')));
  draw();
  return h('div', {class: 'field'}, h('b', {}, t('gr_gifts')), box, h('span', {class: 'soft hint'}, t('gr_gifts_help')));
}
async function changeRule(r) {
  const v = {on: r.on, number: r.number, words: r.words || '', text: r.text || '', forget: r.forget || 0, within: r.within || 0, length: r.length || 0, counts: r.counts || [], options: {...r.options}};
  const days = (list, key) => h('select', {onchange: (e) => { v[key] = +e.target.value; }}, withNow(list, v[key]).map((n) => h('option', {value: n, selected: n === v[key]}, n < 0 ? t('gr_forever') : spell(n, 'day'))));
  if (r.takes === 'items') await loadLibrary().catch(() => {});
  // what the new world will be like belongs to the rule that makes it
  const R = of().rules, one = R.worlds.length === 1, hasWorld = () => r.key === 'new_world' || r.key === 'restart' && v.options.with === 1;
  const anew = ['new_world', 'restart'].includes(r.key) ? h('div', {class: 'stack', style: {gap: '16px'}}) : null;
  if (anew) {
    const inside = [h('h3', {class: 'line'}, t('pw_in_rule')), ...(one ? worldFields({...R.worlds[0], name: R.worlds[0].name || currentWorldName()}) : [h('p', {class: 'soft hint'}, t('pw_more_in_rule', R.worlds.length)), h('ol', {class: 'stack tight'}, R.worlds.map((w) => h('li', {}, h('span', {class: 'chips tags'}, worldTags(w).map((x) => h('span', {class: 'tag'}, x))))))])];
    v.changed = () => anew.replaceChildren(...(hasWorld() ? inside : []));
  }
  const parts = [TEXT['grx_' + r.key] ? h('p', {class: 'soft'}, t('grx_' + r.key)) : null,
    r.unit ? field(t(TEXT['grl_' + r.key] ? 'grl_' + r.key : 'gr_unit_' + r.unit), h('input', {type: 'number', required: true, min: String(r.limits[1]), max: String(r.limits[2]), value: String(v.number), oninput: (e) => { v.number = +e.target.value; }})) : null,
    r.optionDefs ? optionFields(r, v) : null, anew,
    r.bans ? h('fieldset', {class: 'field offences'}, h('legend', {}, h('b', {}, t('gr_counts'))), h('div', {class: 'offence-list'}, OFFENCES.map((k) => h('label', {}, h('span', {class: 'grow'}, t('grn_' + k)), isOn(k) ? null : h('span', {class: 'tag'}, t('gr_rule_off')),
      h('span', {class: 'switch'}, h('input', {type: 'checkbox', checked: v.counts.includes(k), onchange: (e) => { v.counts = OFFENCES.filter((x) => (x === k ? e.target.checked : v.counts.includes(x))); }}), h('span')))))) : null,
    r.bans ? field(t('gr_within'), days(BAN_WITHIN, 'within'), t('gr_within_help')) : null, r.bans ? field(t('gr_length'), days(BAN_LENGTH, 'length'), t('gr_length_help')) : null,
    r.warns ? field(t('gr_forget'), h('select', {onchange: (e) => { v.forget = +e.target.value; }}, withNow(FORGET, v.forget).map((n) => h('option', {value: n, selected: n === v.forget}, n < 0 ? t('gr_forget_never') : minutes(n)))), t('gr_forget_help')) : null,
    r.takes === 'items' ? giftFields(v) : r.takes ? field(t(TEXT['grw_' + r.key] ? 'grw_' + r.key : 'gr_words'), h('textarea', {rows: '7', maxlength: '19000', oninput: (e) => { v.words = e.target.value; }}, v.words), t(TEXT['grwh_' + r.key] ? 'grwh_' + r.key : 'gr_words_help')) : null,
    r.quiet ? null : field(t('gr_text'), h('textarea', {rows: '3', maxlength: '200', placeholder: r.standard[ruleLang()], oninput: (e) => { v.text = e.target.value; }}, v.text), t('gr_text_help'))].filter(Boolean);
  if (await askUntil({title: t('grn_' + r.key), ok: t('save'), wide: true, fields: h('div', {class: 'stack', style: {gap: '18px'}}, parts)}, async (d) => { if (anew && one && hasWorld()) await sapi('rules', {action: 'worlds', worlds: [worldOf(d)]}); await sapi('rules', ruleBody(r, v)); return true; })) { toast(t('saved')); await loadRules(); drawView(); }
}

const saveOwn = (own) => rulesDo({action: 'own', own});
async function changeOwn(i) {
  const own = of().rules.own, old = own[i], area = h('textarea', {name: 'text', rows: '3', maxlength: '200', required: true, 'aria-label': t('gr_own_title')}, old ? old.text : '');
  if (await askUntil({title: t(old ? 'gr_own_title' : 'gr_own_add'), ok: t('save'), wide: true, fields: area}, (d) => sapi('rules', {action: 'own', own: old ? own.map((x, n) => (n === i ? {...x, text: d.text} : x)) : [...own, {on: true, text: d.text}]}))) { toast(t('saved')); await loadRules(); drawView(); }
}
function moveOwn(i, by) { const own = [...of().rules.own], [x] = own.splice(i, 1); own.splice(i + by, 0, x); return saveOwn(own); }

function ruleRow(r) {
  const name = t('grn_' + r.key), note = r.on && !r.useful ? t(r.bans ? 'gr_needs_chat' : 'gr_needs_list') : null, next = of().rules.next[r.key];
  return h('div', {class: 'rule flat' + (r.on ? ' on' : '')}, toggle(r.on, name, withValue((v) => switchRule(r, v)), 'gr-' + r.key),
    h('div', {class: 'grow rule-main'}, h('div', {class: 'row', style: {gap: '8px'}}, h('b', {}, name), r.danger || r.key === 'restart' && r.options.with === 1 ? h('span', {class: 'tag temporary'}, t('gr_ends_world')) : null, leadsToBan(r) ? h('span', {class: 'tag'}, t('gr_leads')) : null),
      h('div', {class: 'rule-text'}, r.sentence[ruleLang()]), next ? h('div', {class: 'soft hint'}, t('next_time', when(next))) : null, note ? h('div', {class: 'bad-text hint'}, note) : null),
    button(t('edit'), act(() => changeRule(r)), 'small', {'data-focus': 'gre-' + r.key}));
}
function ownRow(o, i, all) {
  return h('div', {class: 'rule flat' + (o.on ? ' on' : '')}, toggle(o.on, o.text, withValue((v) => saveOwn(all.map((x, n) => (n === i ? {...x, on: v} : x)))), 'gro-' + i), h('div', {class: 'grow rule-main'}, h('div', {class: 'rule-text'}, o.text)),
    button(t('edit'), act(() => changeOwn(i)), 'small', {'data-focus': 'groe-' + i}),
    more(() => [o.text.slice(0, 40), i > 0 ? [t('move_up'), () => moveOwn(i, -1)] : false, i < all.length - 1 ? [t('move_down'), () => moveOwn(i, 1)] : false, [t('remove'), () => saveOwn(all.filter((_, n) => n !== i)), 'bad']], 'grom-' + i));
}
const contestValue = (kind, n) => (kind === 'played' ? duration(n) : kind === 'deaths' ? num(n) + '×' : t('per_hour', fixed(n, 1)));
function contestPanel(c) {
  if (!c.on && !c.past.length) return null;
  const table = (kind, l) => h('div', {class: 'table'}, h('table', {}, h('tbody', {}, l.map((x, i) => h('tr', {}, h('td', {class: 'nowrap', style: {width: '1%'}}, `${i + 1}.`), h('td', {}, x.name), h('td', {class: 'num'}, contestValue(kind, x.value)))))));
  return panel([t('gr_contest'), c.end ? h('span', {class: 'soft'}, t('gr_contest_end', when(c.end))) : null], c.now ? [h('p', {class: 'pad soft hint'}, t('grc_' + c.kind)), c.now.length ? table(c.kind, c.now) : h('div', {class: 'empty'}, t('gr_contest_none'))] : null,
    c.past.length ? [h('p', {class: 'pad soft hint'}, t('gr_contest_past')), h('div', {class: 'table'}, h('table', {}, h('tbody', {}, c.past.map((p) => h('tr', {}, h('td', {class: 'nowrap'}, when(p.end)), h('td', {}, t('grc_' + p.kind)), h('td', {}, p.first.map((x, i) => h('div', {}, `${i + 1}. `, i ? x.name : h('b', {}, x.name), ' ', h('span', {class: 'soft'}, contestValue(p.kind, x.value)))))))))) ] : null);
}
/* ---- the worlds that come one after another ---- */
const worldsPut = async (worlds) => { await sapi('rules', {action: 'worlds', worlds}); toast(t('saved')); await loadRules(); drawView(); };
const currentWorldName = () => srv().world || 'world';
async function editPlanned(i) {
  const R = of().rules, old = R.worlds[i] || {...R.worlds[R.worlds.length - 1], seed: ''};
  const x = await askUntil({title: t(R.worlds[i] ? 'gr_fresh' : 'pw_add'), help: t('gr_fresh_help'), ok: t('save'), wide: true, fields: h('div', {class: 'stack', style: {gap: '16px'}}, worldFields({...old, name: old.name || currentWorldName()}))},
    (d) => sapi('rules', {action: 'worlds', worlds: R.worlds[i] ? R.worlds.map((w, n) => (n === i ? worldOf(d) : w)) : [...R.worlds, worldOf(d)]}));
  if (x) { toast(t('saved')); await loadRules(); drawView(); }
}
/** Ready sets. Each takes the name, size and difficulty of the first world. */
const WORLD_SETS = {
  surprise: (w) => [1, 2, 3, 4, 5].map(() => ({...w})),
  types: (w) => ['minecraft:normal', 'minecraft:large_biomes', 'minecraft:amplified'].map((type) => ({...w, type})),
  harder: (w) => [{...w, mode: 1}, {...w, mode: 2}, {...w, mode: 3}, {...w, mode: 3, hard: true}],
  calm: (w) => [{...w, mode: 0}, {...w, mode: 0, type: 'minecraft:flat', bare: true, gamemode: 1}],
};
async function addWorldSet() {
  const R = of().rules, first = R.worlds[0], base = {...first, seed: ''}, note = h('p', {class: 'soft hint'}), names = Object.keys(WORLD_SETS), show = (k) => { note.textContent = t('pwh_' + k); };
  show(names[0]);
  const x = await askUntil({title: t('pw_sets'), help: t('pw_sets_help'), ok: t('add'), wide: true, fields: h('div', {class: 'stack', style: {gap: '14px'}}, h('label', {class: 'field'}, h('b', {}, t('pw_set')), choose(names[0], names.map((k) => [k, t('pws_' + k)]), show, {name: 'set'})), note, check('replace', true, t('pw_replace'), t('pw_replace_help')))},
    (d) => { const add = WORLD_SETS[d.set](base), worlds = d.replace ? add : [...R.worlds, ...add]; if (worlds.length > 40) throw new ApiError(t('pw_many')); return sapi('rules', {action: 'worlds', worlds}); });
  if (x) { toast(t('saved')); await loadRules(); drawView(); }
}
function plannedPanel(R) {
  const all = R.worlds, on = isOn('new_world') || R.rules.some((r) => r.key === 'restart' && r.on && r.options.with === 1);
  const begin = async (i) => { if (await sure(t('pw_begin_ask'), t('new_world_help'), t('pw_begin'))) { await sapi('rules', {action: 'begin', number: i}); toast(t('new_world_made', srv().name)); await loadRules(); drawView(); } };
  const move = (i, by) => { const l = [...all], [x] = l.splice(i, 1); l.splice(i + by, 0, x); return worldsPut(l); };
  const items = (w, i) => [`${i + 1}. ${w.name || currentWorldName()}`, [t('edit'), () => editPlanned(i)], [t('pw_begin'), () => begin(i)], i !== R.nextWorld ? [t('pw_next'), async () => { await sapi('rules', {action: 'turn', number: i}); await loadRules(); drawView(); }] : false, null,
    all.length < 40 ? [t('duplicate'), () => worldsPut([...all.slice(0, i + 1), w, ...all.slice(i + 1)])] : false, i > 0 ? [t('move_up'), () => move(i, -1)] : false, i < all.length - 1 ? [t('move_down'), () => move(i, 1)] : false, all.length > 1 ? [t('remove'), () => worldsPut(all.filter((_, n) => n !== i)), 'bad'] : false];
  return panel([t('pw_title'), button(t('pw_sets'), act(addWorldSet), 'small', {'data-focus': 'pwsets'}), button(t('pw_add'), act(() => editPlanned(-1)), 'small go', {'data-focus': 'pwadd'})],
    h('p', {class: 'pad soft hint'}, t(all.length > 1 ? 'pw_help' : 'pw_help_one')), on ? null : h('p', {class: 'pad note'}, t('pw_off')),
    all.length > 1 ? h('div', {class: 'pad row'}, t('pw_order'), segment(R.order, [['turn', t('pw_turn')], ['random', t('pw_random')]], withValue(async (v) => { await sapi('rules', {action: 'order', key: v}); await loadRules(); drawView(); }))) : null,
    all.map((w, i) => h('div', {class: 'rule flat on', oncontextmenu: contextMenu(() => items(w, i))}, h('div', {class: 'grow rule-main'}, h('div', {class: 'row', style: {gap: '8px'}}, h('b', {}, `${i + 1}. ${w.name || currentWorldName()}`), i === R.nextWorld ? h('span', {class: 'tag good'}, t('pw_is_next')) : null),
      h('div', {class: 'chips tags'}, worldTags(w).map((x) => h('span', {class: 'tag'}, x)))), button(t('edit'), act(() => editPlanned(i)), 'small', {'data-focus': 'pwe' + i}), more(() => items(w, i), 'pwm' + i))));
}
PAGES.rules = () => {
  const R = of().rules, head = [header(t('rules'), copySetButton('rules')), offlineNote()];
  if (!R) return [...head, h('div', {class: 'empty'}, t('loading'))];
  const group = (g) => { const l = R.rules.filter((r) => r.group === g); return panel([t('grg_' + g), h('span', {class: 'soft'}, t('rules_on', l.filter((r) => r.on).length, l.length))], h('p', {class: 'pad soft hint'}, t('grh_' + g), g === 'events' ? ' ' + t('plan_zone', R.now, R.zone) : ''), l.map(ruleRow)); };
  return [...head, srv().plain ? h('div', {class: 'note space'}, t('rules_plain')) : null, h('p', {class: 'soft space', style: {maxWidth: '80ch'}}, t('gr_intro')), h('div', {class: 'split'},
    h('div', {class: 'stack'}, RULE_GROUPS.map((g) => [group(g), g === 'events' ? [contestPanel(R.contest), plannedPanel(R)] : null]),
      panel([t('gr_own'), button(t('gr_own_add'), act(() => changeOwn(-1)), 'small go', {'data-focus': 'grown'})], h('p', {class: 'pad soft hint'}, t(R.own.length ? 'gr_own_help' : 'gr_own_none')), R.own.map(ownRow))),
    h('div', {class: 'stack'},
      panel([t('gr_preview'), R.text ? button(t('gr_copy'), act(() => copyText(R.text)), 'small', {'data-focus': 'grcopy'}) : null], h('div', {class: 'pad stack', style: {gap: '14px'}},
        h('div', {class: 'field'}, h('b', {}, t('gr_lang')), h('div', {}, segment(R.lang, [['cs', 'Čeština'], ['en', 'English'], ['both', t('gr_lang_both')]], withValue((v) => rulesDo({action: 'lang', lang: v})))), h('span', {class: 'soft hint'}, t('gr_lang_help'))),
        R.text ? h('div', {class: 'game-chat'}, R.text.split('\n').map((l) => h('div', {style: {color: R.colour}}, l))) : h('div', {class: 'rules-text soft'}, t('gr_none')), R.text.split('\n').length > 12 ? h('p', {class: 'soft hint'}, t('gr_long')) : null)),
      panel([t('gr_uses')], h('p', {class: 'pad soft hint'}, t('gr_uses_help')), R.uses.map((u) => h('div', {class: 'rule flat' + (u.on ? ' on' : '')}, toggle(u.on, t('mev_' + u.event), withValue((v) => rulesDo({action: 'use', event: u.event, on: v})), 'gru-' + u.event), h('div', {class: 'grow rule-main'}, h('b', {}, t('mev_' + u.event))),
        button(t('edit'), () => { S.msgTab = 'auto'; go('messages'); }, 'small', {'data-focus': 'grue-' + u.event})))),
      panel([t('gr_answers')], h('div', {class: 'opts'}, h('div', {class: 'opt'}, h('div', {class: 'what'}, t('gr_commands'), h('div', {class: 'help'}, t('gr_commands_help'))), h('div', {class: 'ctl'}, toggle(R.commands, t('gr_commands'), withValue((v) => rulesDo({action: 'commands', on: v})), 'grcmd'))),
        h('div', {class: 'opt'}, h('div', {class: 'what'}, t('gr_colour'), h('div', {class: 'help'}, t('gr_colour_help'))), h('div', {class: 'ctl'}, h('input', {type: 'color', value: R.colour, 'aria-label': t('gr_colour'), 'data-focus': 'grcol', onchange: (e) => withValue((v) => rulesDo({action: 'colour', colour: v}))(e.target.value)}))))),
      panel([t('gr_log')], R.log.length ? h('div', {class: 'table'}, h('table', {}, h('tbody', {}, R.log.map((a) => h('tr', {}, h('td', {class: 'nowrap'}, when(a.time)), h('td', {}, t('a_' + a.action)), h('td', {class: 'msg-cell'}, a.detail)))))) : h('div', {class: 'empty'}, t('gr_log_none')))))];
};
