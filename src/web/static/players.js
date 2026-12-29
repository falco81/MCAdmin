'use strict';
/* Players: everybody who has ever been on the servers, with visits, addresses and what they wrote. */
Object.assign(S, {people: null, person: null, personData: null, personPicked: false, personShow: 'chat', peopleTab: 'people', peopleFind: '', peopleWho: 'all', peopleAt: '', bans: null, store: null, look: {text: '', server: '', lines: null}});
const PEOPLE_AT_ONCE = 100, STAFF = ['moderator', 'serveradmin'], BAN_TIMES = [0, 10, 60, 360, 1440, 4320, 10080, 43200];

const personOf = (key) => S.people && S.people.find((p) => p.key === key);
/* Roles come from the server: four standard ones and own ones with a name. */
const roleBy = (key) => ((S.roles && S.roles.roles) || []).find((r) => r.key === key);
const ownRole = (r) => !!r && !!r.name;
const roleName = (key) => { const r = roleBy(key); return ownRole(r) ? r.name : TEXT['role_' + key] ? t('role_' + key) : t('role_gone'); };
const roleRights = (r) => (r && ownRole(r) ? t(r.rights ? 'role_' + r.rights + '_help' : 'role_own_help') : t('role_' + (r ? r.key : 'none') + '_help'));
const roleTag = (key) => (key ? h('span', {class: 'tag role ' + (key === 'serveradmin' ? 'admin' : ['trusted', 'watched', 'moderator'].includes(key) ? key : 'own')}, icon(key === 'watched' ? 'eye' : 'check'), roleName(key)) : null);
const powerChips = (list, none = 'powers_none') => (list.length ? list.map((k) => h('span', {class: 'tag good power', title: t('pow_' + k + '_help')}, t('pow_' + k))) : h('span', {class: 'soft'}, t(none)));
/** What a player has: the role changed by what is set for the player alone. */
const mixPowers = (role, own = {}) => ((S.roles && S.roles.powers) || []).filter((k) => (k in own ? own[k] : !!role && role.powers.includes(k)));
/** Names are not verified by the game, so rights and powers need a confirmed address. */
const needsPlace = (key, own = {}) => { const r = roleBy(key); return !!r && (STAFF.includes(r.rights) || (r.powers.length > 0 && !r.any)) || (!(r && r.any) && Object.values(own).includes(true)); };
/** The warning closest to a disconnection. */
const worstWarning = (p) => [...(p.warnings || [])].sort((a, b) => b.count / b.allowed - a.count / a.allowed)[0];
/** Where a player is now: [server, player]. The key is the name in small letters. */
function onlineAs(key) { for (const s of S.servers || []) for (const p of s.state ? s.state.players : []) if (p.name.toLowerCase() === key) return [s, p]; return null; }
const bansOf = (key, ips = []) => (S.bans || []).filter((b) => b.kind === 'name' ? b.value === key : ips.includes(b.value));
const banUntil = (b) => (b.until ? t('banned_until', when(b.until)) : t('banned_ever'));
function ago(d) {
  const s = (Date.now() - new Date(d)) / 1000, f = new Intl.RelativeTimeFormat(locale(), {numeric: 'auto', style: 'short'});
  return s < 3600 ? f.format(-Math.max(1, Math.round(s / 60)), 'minute') : s < 86400 ? f.format(-Math.round(s / 3600), 'hour') : s < 30 * 86400 ? f.format(-Math.round(s / 86400), 'day') : new Date(d).toLocaleDateString(locale(), {dateStyle: 'medium'});
}
const face = (p, big) => h('span', {class: 'face' + (big ? ' big' : '') + (p.here.length ? ' on' : ''), 'aria-hidden': 'true'}, [...(p.name || '?')][0].toUpperCase());

async function loadPlayers() {
  const q = new URLSearchParams(); if (S.peopleFind.trim()) q.set('find', S.peopleFind.trim()); if (S.peopleAt) q.set('server', S.peopleAt);
  const [people, bans, roles, access] = await Promise.all([api('players?' + q), api('bans'), api('players/tags'), api('players/access')]);
  Object.assign(S, {people, bans, roles, access});
  if (S.person && !personOf(S.person) && !S.personPicked) S.person = S.personData = null;
  if (!S.person) { const first = shownPeople()[0]; S.person = first ? first.key : null; }
  if (S.peopleTab === 'people' && S.person) await loadPerson();
  if (S.peopleTab === 'storage') S.store = await api('players/storage');
}
async function loadPerson() {
  const key = S.person;
  try { const d = await api('players/one?key=' + encodeURIComponent(key)); if (S.person === key) S.personData = d; } catch (e) { if (e.code !== 'no_player') throw e; if (S.person === key) { S.person = S.personData = null; S.personPicked = false; } }
}
async function pickPerson(key) {
  if (S.person !== key) S.personData = null;
  Object.assign(S, {person: key, personPicked: true, peopleTab: 'people'});
  if (S.view !== 'players') { Object.assign(S, {peopleFind: '', peopleWho: 'all', peopleAt: ''}); go('players'); return; }
  drawView();
  if (window.innerWidth <= 1050) scroller().scrollTop = 0;
  await loadPerson(); if (S.view === 'players') refreshView();
}
let peopleTimer = 0;
function peopleChanged() {
  if (S.view !== 'players') return;
  clearTimeout(peopleTimer);
  peopleTimer = setTimeout(() => { if (S.view === 'players') loadPlayers().then(() => { if (S.view === 'players') refreshView(); }).catch(() => {}); }, 900);
}
async function postPeople(body, done) { await api('players', body); toast(t(done)); await loadPlayers(); drawView(); }
const shownPeople = () => (S.people || []).filter((p) => (S.peopleWho === 'online' ? p.here.length : S.peopleWho === 'warned' ? p.warnings.length : S.peopleWho === 'note' ? p.note : S.peopleWho === 'all' || p.role === S.peopleWho)).sort((a, b) => (b.here.length ? 1 : 0) - (a.here.length ? 1 : 0));

/* ---- operations ---- */
/** A choice of confirmed addresses, with the one the player has now marked in advance. */
function placesField(p, d) {
  const on = onlineAs(p.key), now = on ? bareAddress(on[1].ip) : '', all = [...new Set([...d.places, ...(now ? [now] : []), ...d.ips])].slice(0, 10), chosen = new Set(d.places.length ? d.places : now ? [now] : []);
  const box = h('div', {class: 'field'}, h('b', {}, t('role_places')), all.length ? h('div', {class: 'stack tight'}, all.map((ip) => h('label', {class: 'check-line'}, h('input', {type: 'checkbox', checked: chosen.has(ip), onchange: (e) => { if (e.target.checked) chosen.add(ip); else chosen.delete(ip); }}), h('span', {}, h('code', {}, ip), ' ', ip === now ? h('span', {class: 'tag members'}, t('is_online')) : null)))) : h('div', {class: 'note'}, t('role_no_place')), h('span', {class: 'soft hint'}, t('role_places_help')));
  return [box, chosen];
}
async function personNow(p) { const [d, roles] = await Promise.all([api('players/one?key=' + encodeURIComponent(p.key)), api('players/tags')]); S.roles = roles; return d; }
async function setRole(p) {
  const d = await personNow(p), [places, chosen] = placesField(p, d), need = (k) => { places.hidden = !needsPlace(k, d.own); };
  need(d.player.role);
  const one = (key) => { const r = roleBy(key); return h('label', {class: 'choice'}, h('input', {type: 'radio', name: 'role', value: key, checked: key === d.player.role, onchange: () => need(key)}), h('span', {}, h('b', {}, key ? roleName(key) : t('role_none')), h('span', {class: 'soft hint block'}, roleRights(r)), r && r.powers.length ? h('span', {class: 'row power-row'}, powerChips(r.powers)) : null)); };
  const r = await askUntil({title: t('role_title', p.name), help: t('role_help'), ok: t('save'), wide: true, first: 'input:checked', fields: h('div', {class: 'stack', style: {gap: '16px'}}, h('div', {class: 'choices'}, ['', ...S.roles.roles.map((x) => x.key)].map(one)), places)},
    (x) => api('players', {action: 'role', key: p.key, role: x.role, places: needsPlace(x.role, d.own) ? [...chosen] : []}));
  if (r) { toast(t('saved')); await loadPlayers(); drawView(); }
}
/** Powers of one player, stronger than those of the role. */
async function setPowers(p) {
  const d = await personNow(p), role = roleBy(d.player.role), own = {...d.own}, [places, chosen] = placesField(p, d), need = () => { places.hidden = !needsPlace(d.player.role, own); };
  need();
  const line = (k) => h('label', {class: 'power-line'}, h('span', {}, h('b', {}, t('pow_' + k)), h('span', {class: 'soft hint block'}, t('pow_' + k + '_help'))),
    choose(k in own ? (own[k] ? 'on' : 'off') : '', [['', t('power_by_role', t(role && role.powers.includes(k) ? 'power_on' : 'power_off'))], ['on', t('power_on')], ['off', t('power_off')]], (v) => { if (v) own[k] = v === 'on'; else delete own[k]; need(); }, {'aria-label': t('pow_' + k)}));
  const r = await askUntil({title: t('powers_title', p.name), help: t('powers_help'), ok: t('save'), wide: true, fields: h('div', {class: 'stack', style: {gap: '16px'}}, h('div', {class: 'power-lines'}, S.roles.powers.map(line)), places)},
    () => api('players', {action: 'powers', key: p.key, powers: own, places: needsPlace(d.player.role, own) ? [...chosen] : []}));
  if (r) { toast(t('saved')); await loadPlayers(); drawView(); }
}
/** Adds a role or changes one. */
async function editRole(r) {
  const v = r ? {...r, powers: [...r.powers]} : {key: '', name: '', rights: '', powers: [], any: false}, own = !r || ownRole(r), about = h('p', {class: 'soft'}), any = h('label', {class: 'check-line'}, h('input', {type: 'checkbox', checked: v.any, onchange: (e) => { v.any = e.target.checked; }}), h('span', {}, t('role_any'), h('span', {class: 'soft hint block'}, t('role_any_help'))));
  const look = () => { about.textContent = t(v.rights ? 'role_' + v.rights + '_help' : 'role_own_help'); any.hidden = !v.powers.length; };
  look();
  const box = (k) => h('label', {class: 'choice boxed'}, h('input', {type: 'checkbox', checked: v.powers.includes(k), onchange: (e) => { v.powers = S.roles.powers.filter((x) => (x === k ? e.target.checked : v.powers.includes(x))); look(); }}), h('span', {}, h('b', {}, t('pow_' + k)), h('span', {class: 'soft hint block'}, t('pow_' + k + '_help'))));
  let saved;
  const ok = await askUntil({title: r ? t('role_edit', roleName(r.key)) : t('role_new'), ok: t('save'), wide: true, fields: h('div', {class: 'stack', style: {gap: '16px'}},
    own ? h('div', {class: 'pair'}, field(t('role_name'), h('input', {maxlength: '30', required: true, value: v.name, autocomplete: 'off', oninput: (e) => { v.name = e.target.value; }})),
      field(t('role_rights'), choose(v.rights, [['', t('role_rights_none')], ['trusted', t('role_trusted')], ['moderator', t('role_moderator')], ['serveradmin', t('role_serveradmin')]], (x) => { v.rights = x; look(); }))) : null, about,
    h('div', {class: 'field'}, h('b', {}, t('powers')), h('span', {class: 'soft'}, t('role_powers_help')), h('div', {class: 'power-boxes'}, S.roles.powers.map(box))), any)},
  async () => { saved = await api('players/roles', {action: 'save', role: {...v, name: v.name.trim()}}); });
  if (!ok) return;
  toast(saved.confirmed ? t('role_saved_places', num(saved.confirmed)) : t('saved')); await loadPlayers(); drawView();
}
async function deleteRole(r) {
  if (!await sure(t('role_delete', r.name), t('role_delete_help', num((S.roles.who[r.key] || []).length)), t('delete'))) return;
  await api('players/roles', {action: 'delete', role: {key: r.key}}); toast(t('deleted')); if (S.peopleWho === r.key) S.peopleWho = 'all'; await loadPlayers(); drawView();
}
const resetWarnings = (body) => act(async () => { await api('players/warnings', body); toast(t('warn_reset_done')); await loadPlayers(); drawView(); });
async function editNote(p) {
  const r = await ask({title: t('note_title', p.name), help: t('note_help'), ok: t('save'), fields: h('label', {class: 'field'}, t('note'), h('textarea', {name: 'note', rows: '5', maxlength: '1000'}, p.note))});
  if (r) await postPeople({action: 'note', key: p.key, note: r.note}, 'saved');
}
async function forgetPerson(p) {
  if (!await sure(t('forget_title', p.name), t('forget_help'), t('delete'))) return;
  Object.assign(S, {person: null, personData: null, personPicked: false});
  await postPeople({action: 'forget', key: p.key}, 'deleted');
}
/** Bans a name, an address or both. */
async function banForm({name = '', ip = '', server = ''} = {}) {
  const r = await askUntil({title: name || ip ? t('ban_title', name || ip) : t('ban_new'), help: t('ban_help'), ok: t('ban'), bad: true, check: (d) => (d.name.trim() || d.ip.trim() ? '' : t('ban_what')), fields: h('div', {class: 'stack', style: {gap: '14px'}},
    h('div', {class: 'pair'}, field(t('name'), h('input', {name: 'name', maxlength: '40', value: name, autocomplete: 'off'})), field(t('ip_address'), h('input', {name: 'ip', maxlength: '45', value: ip, autocomplete: 'off', placeholder: '203.0.113.7'}))),
    h('div', {class: 'pair'}, field(t('how_long'), choose(0, BAN_TIMES.map((n) => [n, n ? minutes(n) : t('for_ever')]), () => {}, {name: 'minutes'})), field(t('where_banned'), choose(server, [['', t('all_servers')], ...S.servers.map((s) => [s.id, s.name])], () => {}, {name: 'server'}))), reasonField())},
  async (d) => { for (const [kind, value] of [['name', d.name.trim()], ['ip', d.ip.trim()]]) if (value) await api('bans', {action: 'add', server: d.server, kind, value, name: d.name.trim(), reason: d.text.trim(), minutes: +d.minutes}); });
  if (!r) return;
  toast(t('banned')); if (S.view === 'players') { await loadPlayers(); drawView(); }
}
const minutes = (n) => (n < 60 ? spell(n, 'minute') : n < 1440 ? spell(n / 60, 'hour') : spell(n / 1440, 'day'));
const unban = (b) => act(async () => { await api('bans', {action: 'remove', id: b.id}); toast(t('unbanned')); await loadPlayers(); drawView(); });
const personFile = (p) => { h('a', {href: 'api/players/record?key=' + encodeURIComponent(p.key), download: ''}).click(); };
/** Runs an operation with a player on the server where the player is. */
const there = (on, fn) => async () => { if (on[0].id !== S.at) { S.at = on[0].id; refreshTop(); } await fn(on[1]); };
function personItems(p) {
  const on = onlineAs(p.key), ip = S.personData && S.personData.player.key === p.key ? S.personData.ips[0] : '';
  return [p.name, ...(on ? [[t('write'), there(on, players.write)], [t('watch_live'), there(on, (x) => watchAt(x.x, x.y, x.name, x.dim, x.h))], [t('show_on_map'), there(on, (x) => showOnMap(x.x, x.y, x.dim))], [t('inventory'), there(on, players.inventory)], [t('give'), there(on, players.give)], [t('teleport'), there(on, players.teleport)], null] : []),
    [t('role_set'), () => setRole(p)], [t('powers'), () => setPowers(p)], (p.warnings || []).length ? [t('warn_reset_all'), resetWarnings({key: p.key})] : false, ...S.servers.slice(0, 4).flatMap((s) => accessItems(p.name, s.id, S.servers.length > 1 ? ` (${s.name})` : '')), [t('note_edit'), () => editNote(p)], [t('record_file'), () => personFile(p)], null, on ? [t('kick'), there(on, players.kick), 'bad'] : false, [t('ban'), () => banForm({name: p.name, ip}), 'bad'], [t('forget'), () => forgetPerson(p), 'bad']];
}

/* ---- list ---- */
let findTimer = 0;
function peopleList() {
  const list = shownPeople(), limit = S.shown.people || PEOPLE_AT_ONCE, all = S.people;
  const again = () => loadPlayers().then(() => { const p = $('people-list-box'); if (p) p.replaceWith(rows()); }).catch(report);
  const find = h('input', {type: 'search', id: 'people-find', placeholder: t('people_find'), 'aria-label': t('people_find'), value: S.peopleFind, autocomplete: 'off', oninput: (e) => { S.peopleFind = e.target.value; clearTimeout(findTimer); findTimer = setTimeout(again, 300); }});
  const count = {all: all.length, online: all.filter((p) => p.here.length).length, warned: all.filter((p) => p.warnings.length).length, note: all.filter((p) => p.note).length};
  const withRole = S.roles.roles.map((r) => r.key).filter((k) => { count[k] = all.filter((p) => p.role === k).length; return count[k] || S.peopleWho === k; });
  const mark = (p) => { const w = worstWarning(p); return w ? h('span', {class: 'tag bad', title: t('grn_' + w.rule) + ' · ' + serverName(w.server)}, `! ${w.count} / ${w.allowed}`) : null; };
  const row = (p) => h('li', {}, h('button', {type: 'button', class: 'person', 'aria-pressed': String(p.key === S.person), 'data-focus': 'person-' + p.key, onclick: act(() => pickPerson(p.key)), oncontextmenu: contextMenu(() => personItems(p))}, face(p),
    h('span', {class: 'who'}, h('span', {class: 'line'}, h('b', {}, p.name), bansOf(p.key).length ? h('span', {class: 'tag bad'}, t('is_banned')) : null, mark(p)), h('span', {class: 'soft hint'}, p.here.length ? p.here.map(serverName).join(', ') : t('last_seen', ago(p.seen)), p.lines ? ' · ' + t('lines_n', num(p.lines)) : '')),
    h('span', {class: 'side'}, roleTag(p.role), S.servers.some((s) => hasAccess('op', p.name, s.id)) ? h('span', {class: 'tag admin'}, 'OP') : null, h('span', {class: 'soft hint'}, duration(p.played)))));
  const rows = () => { const l = shownPeople(); return h('div', {id: 'people-list-box'}, l.length ? h('ul', {class: 'people-list', id: 'people-list'}, l.slice(0, limit).map(row), l.length > limit ? h('li', {class: 'empty'}, button(t('show_all', num(l.length)), () => { S.shown.people = 1e9; drawView(); }, 'small')) : null) : h('div', {class: 'empty'}, t(S.peopleFind || S.peopleWho !== 'all' || S.peopleAt ? 'people_not_found' : 'people_none'))); };
  return h('section', {class: 'sheet people'}, h('div', {class: 'people-top'}, find, S.servers.length > 1 ? choose(S.peopleAt, [['', t('all_servers')], ...S.servers.map((s) => [s.id, s.name])], (v) => { S.peopleAt = v; act(async () => { await loadPlayers(); drawView(); })(); }, {'aria-label': t('server'), 'data-focus': 'peopleat'}) : null,
    h('div', {class: 'chips'}, ['all', 'online', 'warned', ...withRole, 'note'].map((k) => h('button', {type: 'button', class: 'chip', 'aria-pressed': String(S.peopleWho === k), 'data-focus': 'who-' + k, onclick: () => { S.peopleWho = k; drawView(); }}, withRole.includes(k) ? roleName(k) : t('who_' + k), h('span', {class: 'soft'}, num(count[k])))))), rows(list));
}

/* ---- one player ---- */
function dayGroups(list, timeOf, draw) {
  const days = [];
  for (const x of list) { const day = new Date(timeOf(x)).toLocaleDateString(locale(), {weekday: 'long', day: 'numeric', month: 'long', year: 'numeric'}); if (!days.length || days[days.length - 1][0] !== day) days.push([day, []]); days[days.length - 1][1].push(draw(x)); }
  return days.map(([day, l]) => [h('h3', {}, day), h('div', {class: 'tls'}, l)]);
}
function logLine(m, mark) {
  const quiet = QUIET.includes(m.kind) && m.kind !== 'command', text = quiet ? eventText(m) : m.text;
  return h('div', {class: 'tl' + (quiet ? ' g-event' : m.kind === 'command' ? ' g-command' : ''), oncontextmenu: contextMenu(() => [clock(m.time), [t('pl_open'), () => pickPerson(m.author.toLowerCase())], [t('copy_message'), () => copyText(`${when(m.time)} ${authorOf(m)}: ${text}`)]])},
    h('time', {datetime: m.time}, clock(m.time)), h('span', {class: 'tl-who'}, mark === undefined ? h('span', {class: 'soft'}, serverName(m.server)) : authorOf(m)), h('span', {class: 'tl-text'}, mark ? marked(text, mark) : text, mark === undefined ? null : h('span', {class: 'soft hint'}, ' ' + serverName(m.server))));
}
function marked(text, q) {
  const i = plainText(text).indexOf(plainText(q)); // letters keep their number when the text has no unusual marks
  return i < 0 || plainText(text).length !== text.length ? text : [text.slice(0, i), h('mark', {}, text.slice(i, i + q.length)), text.slice(i + q.length)];
}
function visitLine(v) {
  const seconds = ((v.ended ? new Date(v.ended) : Date.now()) - new Date(v.started)) / 1000;
  return h('div', {class: 'tl', oncontextmenu: contextMenu(() => [when(v.started), [t('copy_address'), () => copyText(v.ip)]])}, h('time', {}, clock(v.started)), h('span', {class: 'tl-who'}, serverName(v.server)),
    h('span', {class: 'tl-text'}, `${clock(v.started)} – ${v.ended ? clock(v.ended) : t('now')} · ${seconds < 60 ? t('a_moment') : duration(seconds)} · ${v.ip} `, TEXT['end_' + v.reason] ? h('span', {class: 'tag ' + (['kicked', 'banned', 'vote'].includes(v.reason) ? 'bad' : '')}, t('end_' + v.reason)) : null));
}
function personCard() {
  const d = S.personData, p = personOf(S.person) || (d && d.player);
  if (!p) return h('section', {class: 'sheet'}, h('div', {class: 'empty'}, t(S.person ? 'loading' : 'pick_player')));
  const full = d && d.player.key === p.key, on = onlineAs(p.key), bans = bansOf(p.key, full ? d.ips : []), fact = (label, value) => h('div', {}, h('span', {class: 'soft hint'}, t(label)), h('b', {}, value));
  const b = (label, fn, cls, id) => button(t(label), act(fn), cls, {'data-focus': id});
  const tools = [on ? b('write', there(on, players.write), '', 'pw') : null, on ? b('give', there(on, players.give), '', 'pg') : null, b('role_set', () => setRole(p), '', 'pr'), b('powers', () => setPowers(p), '', 'pp'), on ? b('kick', there(on, players.kick), 'bad', 'pk') : null, b('ban', () => banForm({name: p.name, ip: full ? d.ips[0] : ''}), 'bad', 'pb'), more(() => personItems(p), 'pmore')];
  const powers = full ? mixPowers(roleBy(p.role), d.own) : [], here = on ? on[1].powers.split(' ').filter(Boolean) : [], need = full && needsPlace(p.role, d.own), away = need && on && !d.places.includes(bareAddress(on[1].ip));
  const dots = (w) => h('span', {class: 'warn-dots', 'aria-hidden': 'true'}, Array.from({length: Math.min(10, w.allowed)}, (_, i) => h('i', {class: i < w.count ? 'on' : ''})));
  const warning = (w) => h('div', {class: 'row'}, h('span', {}, t('grn_' + w.rule)), dots(w), h('b', {}, `${w.count} / ${w.allowed}`), h('span', {class: 'soft hint'}, [serverName(w.server), w.count >= w.allowed ? t('warn_last') : '', w.until ? t('warn_until', when(w.until)) : t('warn_never')].filter(Boolean).join(' · ')), button(t('warn_reset'), resetWarnings({key: p.key, server: w.server, rule: w.rule}), 'small', {'data-focus': 'unwarn-' + w.server + w.rule}));
  const strike = (w) => h('div', {class: 'row'}, h('span', {}, t('strikes')), dots({count: w.count, allowed: w.of}), h('b', {}, `${w.count} / ${w.of}`), h('span', {class: 'soft hint'}, [serverName(w.server), w.ip, t('strikes_until', when(w.until))].join(' · ')), button(t('warn_reset'), resetWarnings({key: p.key, server: w.server, ips: [w.ip]}), 'small', {'data-focus': 'unstrike-' + w.server + w.ip}));
  return h('div', {class: 'stack'}, h('section', {class: 'sheet'}, h('div', {class: 'person-head'},
    h('button', {type: 'button', class: 'icon person-back', title: t('back'), 'aria-label': t('back'), onclick: () => { S.personPicked = false; drawView(); }}, icon('close')), face(p, true),
    h('div', {class: 'grow'}, h('div', {class: 'row'}, h('h2', {}, p.name), roleTag(p.role)), h('div', {class: 'soft'}, on ? [h('span', {class: 'tag members'}, t('is_online')), ' ', on[0].name] : t('last_seen', when(p.seen)))), h('div', {class: 'row'}, tools)),
  h('div', {class: 'person-facts'}, fact('first_seen', when(p.first)), fact('visits', num(p.visits)), fact('played', duration(p.played)), fact('written', num(p.lines))),
  h('dl', {class: 'person-id'},
    bans.length ? [h('dt', {}, t('bans')), h('dd', {class: 'stack tight'}, bans.map((x) => h('div', {class: 'row'}, h('span', {class: 'tag bad'}, x.kind === 'ip' ? x.value : t('by_name')), h('span', {}, banUntil(x)), h('span', {class: 'soft hint'}, [x.server ? serverName(x.server) : t('all_servers'), x.reason].filter(Boolean).join(' · ')), button(t('unban'), unban(x), 'small'))))] : null,
    full && (p.warnings.length || d.strikes.length) ? [h('dt', {}, t('warnings_now')), h('dd', {class: 'stack tight'}, p.warnings.map(warning), d.strikes.map(strike), p.warnings.length > 1 ? h('div', {}, button(t('warn_reset_all'), resetWarnings({key: p.key}), 'small', {'data-focus': 'unwarnall'})) : null)] : null,
    full && powers.length ? [h('dt', {}, t('powers')), h('dd', {class: 'row'}, powerChips(powers), away && !here.length ? h('span', {class: 'bad-text hint'}, t('powers_away')) : null)] : null,
    need ? [h('dt', {}, t('role_places')), h('dd', {class: 'row'}, d.places.length ? d.places.map((ip) => h('span', {class: 'tag good'}, ip)) : h('span', {class: 'bad-text'}, t('role_asleep')), on && !d.places.includes(bareAddress(on[1].ip)) ? button(t('role_confirm', bareAddress(on[1].ip)), act(() => postPeople({action: 'role', key: p.key, role: p.role, places: [...d.places, bareAddress(on[1].ip)].slice(-10)}, 'saved')), 'small go', {'data-focus': 'roleip'}) : null)] : null,
    full && d.ips.length ? [h('dt', {}, t('addresses')), h('dd', {class: 'row'}, d.ips.map((ip) => h('button', {type: 'button', class: 'chip', onclick: (e) => popup(e, [ip, [t('copy_address'), () => copyText(ip)], [t('ban'), () => banForm({name: '', ip}), 'bad']])}, ip)))] : null,
    full && d.also.length ? [h('dt', {}, t('same_address')), h('dd', {class: 'row'}, d.also.map((n) => h('button', {type: 'button', class: 'chip', onclick: act(() => pickPerson(n.toLowerCase()))}, n)))] : null,
    S.access ? [h('dt', {}, t('access')), h('dd', {class: 'stack tight'}, S.servers.filter((s) => S.access[s.id]).map((s) => h('div', {class: 'chips', style: {alignItems: 'center'}}, S.servers.length > 1 ? h('span', {class: 'soft'}, s.name) : null, ['op', 'white'].map((kind) => { const has = hasAccess(kind, p.name, s.id); return h('button', {type: 'button', class: 'chip', 'aria-pressed': String(has), 'data-focus': 'acc-' + kind + s.id, onclick: act(() => setAccess(kind, p.name, !has, s.id))}, t(kind === 'op' ? 'access_op' : 'access_white')); }))))] : null,
    h('dt', {}, t('note')), h('dd', {class: 'row'}, h('span', {class: 'note-text' + (p.note ? '' : ' soft')}, p.note || t('no_note')), button(t('edit'), act(() => editNote(p)), 'small', {'data-focus': 'pn'})))),
  !full ? h('section', {class: 'sheet'}, h('div', {class: 'empty'}, t('loading'))) : panel([t('history'), segment(S.personShow, [['chat', t('show_chat')], ['visits', t('visits')]], (v) => { S.personShow = v; drawView(); })],
    S.personShow === 'visits' ? (d.visits.length ? h('div', {class: 'timeline'}, dayGroups(d.visits, (v) => v.started, visitLine)) : h('div', {class: 'empty'}, t('nothing_there')))
      : d.chat.length ? h('div', {class: 'timeline'}, dayGroups(d.chat, (m) => m.time, (m) => logLine(m))) : h('div', {class: 'empty'}, t('wrote_nothing'))));
}

/* ---- search, bans, storage ---- */
function chatSearch() {
  const L = S.look, input = h('input', {type: 'search', class: 'log-find', placeholder: t('search_ph'), 'aria-label': t('search_ph'), value: L.text, 'data-focus': 'look', oninput: (e) => { L.text = e.target.value; }});
  const run = act(async () => { L.lines = L.text.trim() ? await api('players/search?' + new URLSearchParams({text: L.text.trim(), server: L.server})) : null; drawView(); });
  return h('div', {class: 'stack'}, h('form', {class: 'sheet log-bar', onsubmit: run}, h('div', {class: 'log-row'}, input, choose(L.server, [['', t('all_servers')], ...S.servers.map((s) => [s.id, s.name])], (v) => { L.server = v; }, {'aria-label': t('server')}), h('button', {class: 'btn go'}, t('search')))),
    L.lines === null ? null : panel([t('found_n', num(L.lines.length))], L.lines.length ? h('div', {class: 'timeline'}, dayGroups(L.lines, (m) => m.time, (m) => logLine(m, L.text.trim()))) : h('div', {class: 'empty'}, t('search_none'))));
}
function banList() {
  const row = (b) => h('tr', {}, h('td', {}, b.kind === 'ip' ? h('code', {}, b.value) : h('b', {}, b.name || b.value), b.kind === 'ip' && b.name ? h('div', {class: 'soft hint'}, b.name) : null), h('td', {}, t(b.kind === 'ip' ? 'by_address' : 'by_name')), h('td', {}, b.server ? serverName(b.server) : t('all_servers')), h('td', {}, banUntil(b)), h('td', {}, b.reason || '–', h('div', {class: 'soft hint'}, `${b.by || '–'} · ${when(b.made)}`)), h('td', {class: 'num'}, button(t('unban'), unban(b), 'small')));
  return panel([t('bans'), button(t('ban_new'), act(() => banForm()), 'small go', {'data-focus': 'bannew'})], S.bans && S.bans.length ? h('div', {class: 'table'}, h('table', {}, h('thead', {}, h('tr', {}, ['who', 'kind', 'server', 'how_long', 'ban_reason'].map((k) => h('th', {}, t(k))), h('th', {}, h('span', {class: 'sr'}, t('action'))))), h('tbody', {}, S.bans.map(row)))) : h('div', {class: 'empty'}, t('no_bans')), h('p', {class: 'pad soft hint'}, t('bans_about')));
}
function storage() {
  const d = S.store; if (!d) return h('div', {class: 'empty'}, t('loading'));
  const part = (title, help, control) => h('div', {class: 'store-part'}, h('div', {class: 'grow'}, h('b', {}, t(title)), h('div', {class: 'soft'}, help)), control);
  const keep = choose(d.days, [...new Set([7, 30, 90, 180, 365, 730, 0, d.days])].map((n) => [n, n ? spell(n, 'day') : t('for_ever')]), (v) => act(async () => { const n = +v; if (n && (!d.days || n < d.days) && !await sure(t('keep_title'), t('keep_help', spell(n, 'day')), t('save'))) { drawView(); return; } await postPeople({action: 'days', days: n}, 'saved'); })(), {'aria-label': t('keep'), 'data-focus': 'keep'});
  return h('div', {class: 'stack'}, panel([t('storage')], part('stored', t('stored_n', num(d.players), num(d.visits), num(d.lines)), null), part('keep', t('keep_about'), keep)), panel([t('what_kept')], h('ul', {class: 'pad plain-list what'}, ['what_1', 'what_2', 'what_3'].map((k) => h('li', {}, t(k))))));
}
/* ---- operators and the whitelist of the game ---- */
const loadAccess = async () => { S.access = await api('players/access'); };
const hasAccess = (kind, name, at) => { const a = S.access && S.access[at]; return !!a && (kind === 'op' ? a.ops : a.white).some((e) => e.name.toLowerCase() === name.toLowerCase()); };
async function setAccess(kind, name, on, at, level = 0) {
  if (kind === 'op' && on && !level && !await sure(t('access_make_title', name), t(S.access && S.access[at] && S.access[at].verified ? 'access_make_safe' : 'access_make_help'), t('access_make'))) return;
  const v = await api('players/access', {server: at, kind, name, on, level}); (S.access = S.access || {})[at] = v; toast(t(on ? 'access_added' : 'access_removed', name)); if (S.view === 'players') drawView();
}
const accessItems = (name, at, where = '') => [['op', 'access_make', 'access_unmake'], ['white', 'access_let', 'access_unlet']].map(([kind, yes, no]) => { const has = hasAccess(kind, name, at); return [t(has ? no : yes) + where, act(() => setAccess(kind, name, !has, at))]; });
function accessPage() {
  const at = S.accessAt && S.servers.some((s) => s.id === S.accessAt) ? S.accessAt : S.at, a = S.access && S.access[at]; if (!a) return h('div', {class: 'empty'}, t('loading'));
  const add = (kind) => { const key = 'access-' + kind, input = draft(key, {placeholder: t('access_add_ph'), 'aria-label': t('access_add_ph'), maxlength: '32', autocomplete: 'off', spellcheck: 'false', list: 'access-known'}); return h('form', {class: 'row pad', onsubmit: act(async (e) => { e.preventDefault(); const name = input.value.trim(); if (!name) return; if (!hasAccess(kind, name, at)) { await setAccess(kind, name, true, at); if (!hasAccess(kind, name, at)) return; } S.drafts[key] = ''; drawView(); })}, input, h('button', {class: 'btn go'}, t('add'))); };
  const who_ = (e) => (personOf(e.name.toLowerCase()) ? button(e.name, act(() => pickPerson(e.name.toLowerCase())), 'small') : h('b', {}, e.name));
  const list = (kind, l) => (l.length ? h('div', {class: 'table'}, h('table', {}, h('tbody', {}, l.map((e) => h('tr', {}, h('td', {}, who_(e)), kind === 'op' ? h('td', {}, a.online ? t('access_l' + (e.level || 4)) : choose(e.level || 4, [1, 2, 3, 4].map((n) => [n, t('access_l' + n)]), (v) => act(() => setAccess('op', e.name, true, at, +v))(), {'aria-label': t('access_level')})) : null, h('td', {class: 'num'}, button(t('remove'), act(() => setAccess(kind, e.name, false, at)), 'small bad', {'data-focus': 'accdel-' + kind + e.name}))))))) : h('div', {class: 'empty'}, t('access_none_' + kind)));
  const turn = (key, label, value, help) => h('label', {class: 'check-line pad'}, h('input', {type: 'checkbox', checked: value, 'data-focus': key, onchange: act(async (e) => { try { const r = await api(`server/${at}/settings`, {key, value: String(e.target.checked)}); toast(t(r.restart ? 'saved_restart' : 'saved')); } finally { await loadAccess(); drawView(); } })}), h('span', {}, h('b', {}, t(label)), help ? h('span', {class: 'soft hint block'}, t(help)) : null));
  return h('div', {class: 'stack'}, S.servers.length > 1 ? h('div', {}, choose(at, S.servers.map((s) => [s.id, s.name]), (v) => { S.accessAt = v; drawView(); }, {'aria-label': t('server')})) : null, h('datalist', {id: 'access-known'}, (S.people || []).map((p) => h('option', {value: p.name}))),
    panel([t('access_ops')], h('p', {class: 'pad soft'}, t('access_ops_help'), a.online ? h('span', {class: 'hint block'}, t('access_level_help')) : null), add('op'), list('op', a.ops)),
    panel([t('access_white')], h('p', {class: 'pad soft'}, t('access_white_help')), turn('white-list', 'access_on', a.on), turn('enforce-whitelist', 'access_enforce', a.enforce, 'access_enforce_help'), a.on && !a.white.length ? h('div', {class: 'note'}, t('access_empty')) : null, add('white'), list('white', a.white)));
}
/* ---- roles, their powers and tags in the game ---- */
const ROLE_TAGS = {serveradmin: ['[Admin]', '[A]', '«Admin»', '«A»', '(Admin)', '[Boss]', '[Owner]'], moderator: ['[Mod]', '[M]', '«Mod»', '«M»', '(Mod)', '[Staff]', '[Helper]'], trusted: ['[VIP]', '[V]', '«VIP»', '«V»', '(VIP)', '[+]', '[*]']};
const ROLE_PICTURES = ['★', '☆', '✦', '◆', '◇', '♦', '♥', '♠', '♣', '●', '■', '▲', '⚔', '☠', '♪', '✔', '➤', '⚡'];
function tagIdeas(role) {
  if (ROLE_TAGS[role]) return ROLE_TAGS[role];
  const name = roleName(role), first = [...name][0].toUpperCase();
  return ['[]', '«»', '()'].flatMap((b) => [name, first].map((x) => b[0] + x + b[1])).filter((x) => [...x].length <= 14);
}
function rolesPage() {
  const d = S.roles; if (!d) return h('div', {class: 'empty'}, t('loading'));
  const names = (role) => { const l = d.who[role] || []; return l.length ? h('div', {class: 'row role-who'}, l.slice(0, 30).map((n) => button(n, () => { Object.assign(S, {person: n.toLowerCase(), personPicked: true, peopleTab: 'people'}); drawView(); loadView().catch(report); }, 'small')), l.length > 30 ? h('span', {class: 'soft'}, '+' + num(l.length - 30)) : null) : h('p', {class: 'soft hint'}, t('role_nobody')); };
  const about = (r) => h('div', {class: 'role-row stack'}, h('div', {class: 'row'}, roleTag(r.key), h('span', {class: 'soft grow'}, t('role_count', num((d.who[r.key] || []).length))), r.key === 'watched' ? null : button(t('edit'), act(() => editRole(r)), 'small', {'data-focus': 'role-' + r.key}), ownRole(r) ? button(t('delete'), act(() => deleteRole(r)), 'small bad', {'data-focus': 'roledel-' + r.key}) : null),
    h('p', {class: 'soft'}, roleRights(r)), r.key === 'watched' ? null : h('div', {class: 'row power-row'}, h('span', {}, t('role_in_game')), powerChips(r.powers), r.powers.length && r.any ? h('span', {class: 'soft hint'}, t('role_any_short')) : null), r.key === 'watched' ? null : tagEditor(r.key, d), names(r.key));
  return panel([t('roles'), button(t('role_new'), act(() => editRole()), 'small go', {'data-focus': 'rolenew'})], h('p', {class: 'pad soft'}, t('roles_help')), h('div', {}, d.roles.map(about)));
}
function tagEditor(role, d) {
  S.tagDrafts = S.tagDrafts || {};
  const v = S.tagDrafts[role] = S.tagDrafts[role] || {...d.tags[role]}, sample = (d.who[role] || [])[0] || t('role_sample'), show = h('div', {class: 'preview stack tight'});
  const own = h('input', {type: 'text', maxlength: '14', value: v.text, autocomplete: 'off', spellcheck: 'false', 'aria-label': t('tag_text'), 'data-focus': 'tag-' + role, oninput: (e) => { v.text = e.target.value; look(); }});
  const chips = h('div', {class: 'chips'}, [...tagIdeas(role), ''].map((x) => h('button', {type: 'button', class: 'chip', 'data-v': x, onclick: () => { v.text = own.value = x; look(); }}, x || t('tag_none'))));
  const pictures = h('div', {class: 'tag-pics', role: 'group', 'aria-label': t('tag_picture')});
  const saveButton = h('button', {class: 'btn go', 'data-focus': 'tagsave-' + role}, t('save'));
  const pictureRow = () => pictures.replaceChildren(h('button', {type: 'button', class: 'thing none', 'aria-pressed': String(!v.item), onclick: () => { v.item = ''; look(); }}, t('tag_no_picture')),
    ...[...new Set([...ROLE_PICTURES, ...(v.item ? [v.item] : [])])].map((id) => h('button', {type: 'button', class: 'thing', title: id, 'aria-label': id, 'aria-pressed': String(v.item === id), onclick: () => { v.item = id; look(); }}, h('span', {style: {color: v.colour, fontSize: '20px'}}, id))));
  const look = () => {
    const text = v.text.trim(); for (const b of chips.children) b.setAttribute('aria-pressed', String(b.dataset.v === text)); pictureRow();
    const inChat = v.chat && (text || v.item);
    show.replaceChildren(h('div', {class: 'row'}, h('span', {class: 'soft tag-where'}, t('tag_in_name')), h('span', {class: 'game-chat mini'}, v.name && text ? h('span', {style: {color: v.colour}}, text + ' ') : null, sample)),
      h('div', {class: 'row'}, h('span', {class: 'soft tag-where'}, t('tag_in_chat')), h('span', {class: 'game-chat mini'}, ['<', inChat ? h('span', {style: {color: v.colour}}, [v.item, text].filter(Boolean).join(' ') + ' ') : null, sample + '> '], t('tag_hello'))));
    saveButton.disabled = JSON.stringify({...v, text}) === JSON.stringify(d.tags[role]);
  };
  const check = (key, label, help) => h('label', {class: 'check-line'}, h('input', {type: 'checkbox', checked: v[key], onchange: (e) => { v[key] = e.target.checked; look(); }}), h('span', {}, label, h('span', {class: 'soft hint block'}, help)));
  look();
  S.tagOpen = S.tagOpen || {};
  return h('form', {class: 'stack tag-form', style: {gap: '12px'}, onsubmit: act(async () => {
    v.text = v.text.trim(); await api('players/tags', {role, tag: v}); delete S.tagDrafts[role]; toast(t('saved')); S.roles = await api('players/tags'); drawView();
  })}, chips, h('div', {class: 'row'}, own, saveButton, h('span', {class: 'soft hint grow'}, t('tag_text_help'))), show,
  h('details', {class: 'tag-more', open: !!S.tagOpen[role], ontoggle: (e) => { S.tagOpen[role] = e.target.open; }}, h('summary', {}, t('tag_more')), h('div', {class: 'stack', style: {gap: '16px', paddingTop: '12px'}}, h('div', {class: 'field'}, h('b', {}, t('tag_picture')), pictures), colourField(v.colour, (c) => { v.colour = c; look(); }),
    check('name', t('tag_name'), t('tag_name_help')), check('chat', t('tag_chat'), t('tag_chat_help')), h('div', {}, button(t('tag_default'), () => { S.tagDrafts[role] = {...d.standard[role]}; drawView(); }, 'small')))));
}

PAGES.players = () => {
  const list = $('people-list'), at = list ? list.scrollTop : 0;
  const tab = (v) => { S.peopleTab = v; drawView(); loadView().catch(report); };
  const top = header(t('players'), segment(S.peopleTab, [['people', t('people')], ['search', t('search_tab')], ['roles', t('roles')], ['access', t('access')], ['bans', t('bans')], ['storage', t('storage')]], tab));
  if (!S.people) return [top, h('div', {class: 'empty'}, t('loading'))];
  if (S.peopleTab === 'people') setTimeout(() => { const l = $('people-list'); if (l) l.scrollTop = at; });
  return [top, S.peopleTab === 'roles' ? rolesPage() : S.peopleTab === 'search' ? chatSearch() : S.peopleTab === 'access' ? accessPage() : S.peopleTab === 'bans' ? banList() : S.peopleTab === 'storage' ? storage() : h('div', {class: 'people-split' + (S.personPicked ? ' picked' : '')}, peopleList(), personCard())];
};
