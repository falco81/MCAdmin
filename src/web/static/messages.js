'use strict';
/* Messages: sending, automatic messages and templates, all shown in the colours of the chat of the game. */

const MSG_TABS = ['send', 'auto', 'templates'];
const PALETTE = ['#ffffff', '#ffcc33', '#ff8c1a', '#ff4040', '#ff66cc', '#b266ff', '#5599ff', '#33ccff', '#33e0a1', '#66dd33', '#c8c8c8'];
const MSG_VARS = {players_online: ['value'], contest_end: ['player', 'first', 'second', 'third'], join: ['player'], first_join: ['player'], leave: ['player'], death: ['player'], chat_word: ['player'], boss_spawn: ['boss'], boss_defeated: ['boss'], event_start: ['event'], event_end: ['event']};
const COMMON_VARS = ['server', 'online', 'max', 'world', 'time', 'real_time', 'rules'], PERSONAL = ['join', 'first_join', 'death', 'chat_word'];
const EVENT_GROUPS = [['players', ['first_join', 'join', 'leave', 'players_online', 'death', 'chat_word']], ['times', ['interval', 'clock', 'calendar', 'day', 'night']], ['game', ['boss_spawn', 'boss_defeated', 'event_start', 'event_end', 'new_world']], ['server', ['contest_end', 'before_stop']]];
Object.assign(S, {msgTab: 'send', msg: {text: '', colour: '#ffcc33', to: '', look: '', show: '', seconds: 20}});

async function loadMessages() { const o = of(); [o.messages, o.rules] = await Promise.all([sapi('messages'), sapi('rules')]); }
const msgDo = (body) => sapi('messages', body);
/** What the values stand for in a preview. */
function sampleVars() {
  const g = game(), s = srv();
  return {server: s.name, online: g ? g.players.length : 3, max: g ? g.max : 8, world: g ? g.name : 'World', time: g ? gameClock(g) : '12:00', real_time: clock(Date.now()), player: g && g.players.length ? g.players[0].name : 'Alice', boss: 'Ender Dragon', event: 'Rain', value: 5, first: '1. Alice (5 h 20 min)', second: '2. Bob (3 h 05 min)', third: '3. Eve (1 h 12 min)', rules: (of().rules && of().rules.text) || t('gr_none')};
}
const fillText = (text) => { const v = sampleVars(); return text.replace(/\{(\w+)\}/g, (x, k) => (k in v ? v[k] : x)); };
const lookName = (x) => x.name || (x.builtin ? t('tpl_' + x.builtin) : '');
/** Puts a text into a template, a line of the template repeats for every line of the text. */
function wrapText(id, text) {
  const x = of().messages && of().messages.templates.find((y) => y.id === id);
  if (!x || !x.text.includes('{text}')) return text;
  return x.text.split('\n').flatMap((l) => (l.includes('{text}') ? text.split('\n').map((y) => l.split('{text}').join(y)) : [l])).join('\n');
}
/** Looks to choose from, shown as they are. */
function lookPicker(value, set, colour) {
  const list = of().messages.templates.filter((x) => x.text.includes('{text}'));
  const box = h('div', {class: 'looks', role: 'radiogroup', 'aria-label': t('tpl_look')}, [{id: '', name: t('tpl_none'), text: '{text}', colour: '#ffffff'}, ...list].map((x) => h('button', {type: 'button', class: 'look', role: 'radio', 'aria-checked': String(x.id === value), 'data-v': x.id, 'data-focus': 'look-' + x.id, onclick: () => {
    for (const b of box.children) b.setAttribute('aria-checked', String(b.dataset.v === x.id)); if (x.id && colour) colour(x.colour); set(x.id);
  }}, h('span', {}, lookName(x)), h('div', {class: 'game-chat mini'}, x.text.split('\n').map((l) => h('div', {class: isLine(l) ? 'game-line' : '', style: {color: x.colour}}, gameText(l.replace('{text}', t('tpl_sample')).replace('{server}', srv().name))))))));
  return h('div', {class: 'field'}, h('b', {}, t('tpl_look')), box);
}
const SHOW_FORMS = ['', 'window', 'side'];
/** Where players see the text: in the chat, in a window or beside the game. */
function showField(m, changed) {
  const old = game() && srv().old;
  return h('div', {class: 'field'}, h('b', {}, t('show_where')), segment(m.show || '', SHOW_FORMS.map((x) => [x, t('show_' + (x || 'chat'))]), (v) => { m.show = v; changed(); }),
    h('span', {class: 'soft hint'}, t('show_' + (m.show || 'chat') + '_help')), m.show && old ? h('div', {class: 'note'}, t('show_old')) : null,
    m.show === 'side' ? h('label', {class: 'row'}, t('show_seconds'), h('input', {type: 'number', class: 'short', min: '5', max: '600', required: true, value: String(m.seconds || 20), 'data-focus': 'showsec', oninput: (e) => { m.seconds = +e.target.value; }})) : null);
}
/** The message as players see it. */
function gameChat(text, colour, how) {
  if (how !== 'window') return h('div', {class: how === 'side' ? 'game-side' : ''}, chatLook(text, colour));
  const bare = fillText(text || t('msg_sample')).replace(/\[c\/[0-9a-fA-F]{6}:((?:\\\]|[^\]])*)\]/g, '$1').replace(/\[[iagn](?:\/[^:\]]*)?:[^\]]*\]/g, '').split('\n').filter((l) => !l.trim() || /[\p{L}\p{N}]/u.test(l)).map((l) => l.trim()).join('\n');
  return h('div', {class: 'game-window'}, h('div', {}, bare), h('span', {}, t('close')));
}
const chatLook = (text, colour) => h('div', {class: 'game-chat'}, (text || t('msg_sample')).split('\n').map((l) => h('div', {class: isLine(l) ? 'game-line' : '', style: {color: colour}}, gameText(fillText(l)))));
/** A line of a template that only divides, it does not break when there is less room than in the game. */
const isLine = (l) => /^\[c\/[0-9a-fA-F]{6}:[=~*-]+\]$/.test(l.trim());
function colourField(value, set) {
  const own = h('input', {type: 'color', value, 'aria-label': t('own_colour'), title: t('own_colour'), oninput: (e) => { mark(e.target.value); }});
  const row = h('div', {class: 'swatches', role: 'group', 'aria-label': t('colour')}, PALETTE.map((c) => h('button', {type: 'button', 'data-v': c, title: c, 'aria-label': c, style: {background: c}, onclick: () => { own.value = c; mark(c); }})), own);
  const mark = (c, quiet) => { for (const b of row.querySelectorAll('button')) b.setAttribute('aria-pressed', String(b.dataset.v === c)); if (!quiet) set(c); };
  mark(value, true);
  return h('div', {class: 'field'}, h('b', {}, t('colour')), row);
}
/** Writes into a text where the cursor is. */
function writeInto(area, text, around) {
  const i = area(), a = i.selectionStart, b = i.selectionEnd, chosen = i.value.slice(a, b);
  i.focus(); i.setRangeText(around ? around(chosen) : text, a, b, 'end'); i.dispatchEvent(new Event('input', {bubbles: true}));
}
function textTools(area, vars) {
  const hold = {onmousedown: (e) => e.preventDefault()};
  return h('div', {class: 'values'}, h('span', {class: 'soft'}, t('put_value')), vars.map((v) => h('button', {type: 'button', class: 'chip', title: `{${v}}`, ...hold, onclick: () => writeInto(area, `{${v}}`)}, t('mv_' + v))),
    h('button', {type: 'button', class: 'chip', ...hold, onclick: (e) => popup(e, [t('tint_help'), ...PALETTE.slice(1, 10).map((c) => [h('span', {class: 'row'}, h('i', {class: 'livery', style: {background: c, width: '26px'}}), c), () => writeInto(area, '', (x) => `[c/${c.slice(1).toUpperCase()}:${x || t('text')}]`)])])}, t('put_colour') + ' ▾'));
}
/** A text with its tools and a preview below. */
function textEditor(m, key, vars, colour, rows = 4) {
  const show = h('div', {class: 'preview'}), look = () => show.replaceChildren(gameChat(key === 'text' && m.look ? wrapText(m.look, m[key] || t('msg_sample')) : m[key], colour(), m.show));
  const area = h('textarea', {rows: String(rows), maxlength: '2000', required: true, 'aria-label': t('message'), placeholder: t('msg_text_hint'), oninput: (e) => { m[key] = e.target.value; look(); }}, m[key]);
  look();
  return {look, node: h('div', {class: 'field'}, h('b', {}, t('message')), area, textTools(() => area, vars), h('b', {}, t('preview')), show)};
}
PAGES.messages = () => {
  const head = [header(t('messages'), copySetButton('messages')), offlineNote()], d = of().messages;
  if (!d) return [...head, h('div', {class: 'empty'}, t('loading'))];
  return [...head, h('div', {class: 'tabs-row'}, segment(S.msgTab, MSG_TABS.map((x) => [x, t('msg_tab_' + x)]), (v) => { S.msgTab = v; drawView(); })), {send: sendPage, auto: autoPage, templates: templatesPage}[S.msgTab](d)];
};
function sendPage(d) {
  const m = S.msg, l = here(), ready = d.templates.filter((x) => !x.text.includes('{text}'));
  if (m.look && !d.templates.some((x) => x.id === m.look)) m.look = '';
  if (m.to && !l.some((p) => p.id + ':' + p.name === m.to)) m.to = '';
  const text = textEditor(m, 'text', ['player', ...COMMON_VARS].slice(m.to ? 0 : 1), () => m.colour);
  return h('section', {class: 'sheet'}, h('form', {class: 'pad stack', style: {gap: '16px'}, onsubmit: act(async () => {
    const i = m.to.indexOf(':');
    await msgDo({action: 'send', look: m.look, colour: m.colour, text: m.text, show: m.show, seconds: m.show === 'side' ? m.seconds : 0, player: m.to ? +m.to.slice(0, i) : 0, name: m.to ? m.to.slice(i + 1) : ''}); m.text = ''; toast(t('msg_sent')); drawView();
  })},
  h('div', {class: 'pair'}, field(t('to'), choose(m.to, [['', t('everyone')], ...l.map((p) => [p.id + ':' + p.name, p.name])], (v) => { m.to = v; drawView(); }, {'data-focus': 'msgto'})),
    ready.length ? field(t('tpl_ready'), choose('', [['', t('tpl_choose')], ...ready.map((x) => [x.id, x.name])], (v) => { const x = ready.find((y) => y.id === v); if (x) { m.text = x.text; m.colour = x.colour; } drawView(); }, {'data-focus': 'msgtpl'})) : null),
  lookPicker(m.look, (v) => { m.look = v; drawView(); }, (c) => { m.colour = c; }), showField(m, drawView), text.node, colourField(m.colour, (c) => { m.colour = c; text.look(); }), h('div', {class: 'row'}, h('button', {class: 'btn go', disabled: !game()}, t('send')))));
}

/* ---- automatic messages ---- */
const niceDate = (d) => new Date(`2024-${d}T00:00:00Z`).toLocaleDateString(locale(), {day: 'numeric', month: 'long', timeZone: 'UTC'});
/** What must happen, in one sentence. */
function ruleWhen(r) {
  const parts = [t('evw_' + r.event, r.event === 'interval' ? num(r.minutes) : r.event === 'clock' ? r.clock + ((r.days || []).length ? ' · ' + [1, 2, 3, 4, 5, 6, 0].filter((x) => r.days.includes(x)).map((x) => weekdayName(x, 'short')).join(', ') : '') : r.event === 'calendar' ? `${niceDate(r.date)} ${r.clock}` : r.event === 'players_online' ? num(r.number) : r.words)];
  if (r.players) parts.push(t('rule_players', num(r.players)));
  if (r.delay) parts.push(t('rule_delay', num(r.delay)));
  if (r.pause) parts.push(t('rule_pause', num(r.pause)));
  return parts.join(' · ');
}
function autoPage(d) {
  const save = async (r) => { await msgDo({action: 'rule', rule: r}); await loadMessages(); drawView(); };
  const row = (r) => h('div', {class: 'rule' + (r.on ? ' on' : '')},
    toggle(r.on, t('mev_' + r.event), (v) => act(async () => { try { await save({...r, on: v, texts: r.texts.length ? r.texts : [t('mevt_' + r.event)]}); } catch (e) { drawView(); throw e; } })(), 'rule-' + r.id),
    h('div', {class: 'grow rule-main'}, h('b', {}, t('mev_' + r.event)), h('div', {class: 'soft hint'}, ruleWhen(r)), h('div', {class: 'rule-text'}, h('i', {class: 'dot', style: {background: r.colour}}), ' ', (r.texts[0] || t('mevt_' + r.event)).split('\n')[0], r.texts.length > 1 ? h('span', {class: 'tag'}, t('rule_more', r.texts.length - 1)) : null)),
    r.private || r.show ? h('div', {class: 'rule-tags'}, r.show ? h('span', {class: 'tag'}, t('show_' + r.show)) : null, r.private ? h('span', {class: 'tag'}, t('to_player')) : null) : null,
    button(t('edit'), act(() => editRule(r)), 'small', {'data-focus': 're-' + r.id}),
    more(() => [t('mev_' + r.event), r.texts.length ? [t('rule_try'), async () => { await msgDo({action: 'rule_try', id: r.id}); toast(t('msg_sent')); }] : false, [t('duplicate'), () => editRule({...r, id: '', on: false})], null, [t('remove'), async () => { if (await sure(t('rule_remove'), t('rule_remove_help'), t('remove'))) { await msgDo({action: 'rule_delete', id: r.id}); await loadMessages(); drawView(); } }, 'bad']], 'rm-' + r.id));
  return [h('div', {class: 'row space'}, h('p', {class: 'soft grow', style: {flexBasis: '320px'}}, t('auto_help')), button(t('rule_add'), act(() => editRule(null)), 'go', {'data-focus': 'ruleadd'})),
    d.rules.length ? h('div', {class: 'stack'}, EVENT_GROUPS.map(([g, events]) => { const list = d.rules.filter((r) => events.includes(r.event)); return list.length ? panel([t('evg_' + g), h('span', {class: 'soft'}, t('rules_on', list.filter((r) => r.on).length, list.length))], list.map(row)) : null; })) : h('section', {class: 'sheet'}, h('div', {class: 'empty'}, t('no_rules')))];
}
function dayPicker(r) {
  return h('div', {class: 'field'}, h('b', {}, t('on_days')), h('div', {class: 'chips'}, [1, 2, 3, 4, 5, 6, 0].map((d) => h('button', {type: 'button', class: 'chip', 'aria-pressed': String(r.days.includes(d)), onclick: (e) => { r.days = r.days.includes(d) ? r.days.filter((x) => x !== d) : [...r.days, d]; e.currentTarget.setAttribute('aria-pressed', String(r.days.includes(d))); }}, weekdayName(d, 'short')))), h('span', {class: 'soft hint'}, t('on_days_help')));
}
function dateField(r) {
  const [m, d] = r.date.split('-').map(Number), put = (a, b) => { r.date = `${String(a).padStart(2, '0')}-${String(b).padStart(2, '0')}`; };
  const day = h('input', {type: 'number', class: 'short', min: '1', max: '31', required: true, value: String(d), 'aria-label': t('day_of_month'), oninput: () => put(+month.value, +day.value || 1)});
  const month = h('select', {'aria-label': t('month'), onchange: () => put(+month.value, +day.value || 1)}, Array.from({length: 12}, (_, i) => h('option', {value: i + 1, selected: i + 1 === m}, new Date(Date.UTC(2024, i, 1)).toLocaleDateString(locale(), {month: 'long', timeZone: 'UTC'}))));
  return h('div', {class: 'field'}, h('b', {}, t('on_date')), h('div', {class: 'row'}, day, month));
}
async function editRule(old) {
  const r = {id: '', on: true, event: 'join', private: false, colour: '#ffcc33', template: '', texts: [t('mevt_join')], show: '', seconds: 20, minutes: 30, clock: '20:00', days: [], date: '12-24', number: 5, words: '', players: 0, pause: 0, delay: 0, ...(old ? structuredClone(old) : {})};
  if (!r.texts.length) r.texts = [t('mevt_' + r.event)];
  for (const [k, v] of [['days', []], ['date', '12-24'], ['clock', '20:00'], ['minutes', 30], ['number', 5], ['seconds', 20]]) if (!r[k]) r[k] = v;
  const box = h('div', {class: 'stack', style: {gap: '18px'}});
  const draw = () => {
    const num1 = (key, min, max, label, help) => field(label, h('input', {type: 'number', min: String(min), max: String(max), required: true, value: String(r[key]), oninput: (e) => { r[key] = +e.target.value; }}), help);
    const personal = PERSONAL.includes(r.event); if (!personal) r.private = false;
    const timeField = () => field(t('at_time'), h('input', {type: 'time', required: true, value: r.clock, oninput: (e) => { r.clock = e.target.value.slice(0, 5); }}));
    const show = h('div', {class: 'preview'}), look = () => show.replaceChildren(...r.texts.map((x) => gameChat(wrapText(r.template, x || t('msg_sample')), r.colour, r.show)));
    let last = null;
    const areas = h('div', {class: 'stack tight'}, r.texts.map((x, i) => { const a = h('textarea', {rows: '3', maxlength: '2000', required: true, 'aria-label': t('message'), onfocus: (e) => { last = e.target; }, oninput: (e) => { r.texts[i] = e.target.value; look(); }}, x); last = last || a; return h('div', {class: 'text-row'}, a, r.texts.length > 1 ? h('button', {class: 'icon', type: 'button', title: t('remove'), 'aria-label': t('remove'), onclick: () => { r.texts.splice(i, 1); draw(); }}, icon('close')) : null); }));
    look();
    box.replaceChildren(...[
      field(t('when_send'), h('select', {onchange: (e) => { const same = r.texts.length === 1 && EVENT_GROUPS.some(([, l]) => l.some((k) => r.texts[0] === t('mevt_' + k))); r.event = e.target.value; if (same) r.texts = [t('mevt_' + r.event)]; draw(); }}, EVENT_GROUPS.map(([g, l]) => h('optgroup', {label: t('evg_' + g)}, l.map((k) => h('option', {value: k, selected: k === r.event}, t('mev_' + k))))))),
      r.event === 'interval' ? num1('minutes', 1, 10080, t('every_minutes')) : r.event === 'players_online' ? num1('number', 1, 255, t('when_players')) : r.event === 'clock' ? [timeField(), dayPicker(r)] : r.event === 'calendar' ? h('div', {class: 'pair'}, dateField(r), timeField()) : r.event === 'chat_word' ? field(t('words'), h('input', {type: 'text', required: true, maxlength: '300', value: r.words, oninput: (e) => { r.words = e.target.value; }}), t('words_help')) : null,
      h('div', {class: 'field'}, h('b', {}, t('message')), areas, textTools(() => last, [...(MSG_VARS[r.event] || []), ...COMMON_VARS]), h('div', {class: 'row'}, button(t('text_add'), () => { r.texts.push(''); draw(); }, 'small'), h('span', {class: 'soft hint'}, t('text_add_help')))),
      showField(r, draw), h('div', {class: 'field'}, h('b', {}, t('preview')), show), lookPicker(r.template, (v) => { r.template = v; draw(); }, (c) => { r.colour = c; }), colourField(r.colour, (c) => { r.colour = c; look(); }),
      personal ? h('label', {class: 'check-line'}, h('input', {type: 'checkbox', checked: r.private, onchange: (e) => { r.private = e.target.checked; }}), h('span', {}, t('only_to_player'))) : null,
      h('div', {class: 'pair'}, num1('players', 0, 255, t('least_players')), num1('pause', 0, 86400, t('pause_between'), t('pause_help'))), num1('delay', 0, 3600, t('delay_before'), t('delay_help'))].flat().filter(Boolean));
  };
  draw();
  if (await askUntil({title: t(old && old.id ? 'rule_edit' : 'rule_add'), ok: t('save'), wide: true, fields: box}, () => msgDo({action: 'rule', rule: r}))) { toast(t('saved')); await loadMessages(); drawView(); }
}

/* ---- templates ---- */
function templatesPage(d) {
  const items = (x) => [lookName(x), [t('tpl_use'), () => { Object.assign(S.msg, x.text.includes('{text}') ? {look: x.id, colour: x.colour} : {text: x.text, colour: x.colour}); S.msgTab = 'send'; drawView(); }], [t('edit'), () => editTemplate(x)], [t('duplicate'), () => editTemplate({...x, id: '', builtin: '', name: t('copy_of', lookName(x))})], x.builtin ? [t('tpl_original'), async () => { if (await sure(t('tpl_original'), t('tpl_original_help'), t('tpl_original'))) { await msgDo({action: 'template_original', id: x.id}); await loadMessages(); drawView(); } }] : false, null, [t('remove'), async () => { if (await sure(t('tpl_remove'), lookName(x), t('remove'))) { await msgDo({action: 'template_delete', id: x.id}); await loadMessages(); drawView(); } }, 'bad']];
  return [h('div', {class: 'row space'}, h('p', {class: 'soft grow', style: {flexBasis: '320px'}}, t('tpl_help')), d.templates.filter((x) => x.builtin).length < 12 ? button(t('tpl_missing'), act(async () => { await msgDo({action: 'templates_back'}); await loadMessages(); drawView(); }), '', {'data-focus': 'tplback'}) : null, button(t('tpl_add'), act(() => editTemplate(null)), 'go', {'data-focus': 'tpladd'})),
    d.templates.length ? h('div', {class: 'tpl-grid'}, d.templates.map((x) => h('section', {class: 'sheet tpl', oncontextmenu: contextMenu(() => items(x))}, h('div', {class: 'title'}, h('b', {class: 'grow'}, lookName(x)), more(() => items(x), 'tm-' + x.id)), h('div', {class: 'pad stack tight'}, gameChat(x.text.split('{text}').join(t('msg_sample')), x.colour), h('div', {class: 'row'}, button(t('tpl_use'), () => items(x)[1][1](), 'small go'), button(t('edit'), act(() => editTemplate(x)), 'small')))))) : h('section', {class: 'sheet'}, h('div', {class: 'empty'}, t('no_templates')))];
}
async function editTemplate(old) {
  const x = old ? {...old} : {id: '', name: '', colour: '#ffcc33', text: '{text}'}, text = textEditor(x, 'text', ['text', ...COMMON_VARS], () => x.colour, 5);
  const r = await askUntil({title: t(old && old.id ? 'tpl_edit' : 'tpl_add'), ok: t('save'), wide: true, fields: h('div', {class: 'stack', style: {gap: '16px'}}, field(t('name'), h('input', {required: !x.builtin, maxlength: '40', value: x.name, placeholder: x.builtin ? t('tpl_' + x.builtin) : '', oninput: (e) => { x.name = e.target.value; }})), h('p', {class: 'soft hint'}, t('tpl_edit_help')), text.node, colourField(x.colour, (c) => { x.colour = c; text.look(); }))}, () => msgDo({action: 'template', template: x}));
  if (r) { toast(t('saved')); await loadMessages(); drawView(); }
}
