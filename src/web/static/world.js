'use strict';
/* The world: time, weather, bosses, rules of the game, residents and chests. */

const HAPPENINGS = ['rain', 'thunder'], BOSSES = ['ender_dragon', 'wither', 'warden', 'elder_guardian', 'ravager'];
const TIMES = {dawn: [true, 0], noon: [true, 6000], dusk: [true, 12000], midnight: [false, 5000]};

async function loadWorld() {
  const tab = S.worldTab || 'now';
  if (!game()) return;
  if (tab === 'all') of().props = await sapi('world/props');
  if (tab === 'residents') of().residents = await sapi('world/residents');
  if (tab === 'chests' && !of().chests) await findChests();
}
async function findChests() { await loadLibrary().catch(() => {}); const q = of().chestFind; of().chests = await sapi('world/chests?find=' + encodeURIComponent(!q ? '' : q.id ? '#' + q.id : q.name)); }

function worldFacts(g) {
  return facts([[t('world_name'), g.name], [t('difficulty'), t('mode_' + g.mode) + (g.hard ? ' · hardcore' : '')], [t('seed'), g.seed ? h('span', {class: 'seed'}, h('code', {}, g.seed), copyButton(() => g.seed, 'seed')) : '–'], [t('days_played'), num(g.days)], [t('spawn_point'), `${g.spawnX} ${g.spawnH} ${g.spawnY}`],
    [t('happening'), g.events.length ? g.events.map((e) => t('ev_' + e)).join(', ') : t('nothing')]]);
}
const doing = (action, more, focus) => ({onclick: act(() => doAction(action, more)), 'data-focus': focus});
const tool = (label, action, more, focus, cls = '') => h('button', {class: 'btn ' + cls, type: 'button', ...doing(action, more, focus)}, label);
const timeButtons = (focus, cls) => Object.entries(TIMES).map(([k, [on, value]]) => tool(t('time_' + k), 'time', {on, value}, focus + k, cls));

function nowTab(g) {
  const on = new Set(g.events), some = g.players.length > 0, minutes = gameMinutes(g);
  const setTime = (v) => { if (!v) return; const [a, b] = v.split(':').map(Number), ticks = Math.round(((a * 60 + b - 360 + 1440) % 1440) / 0.06); act(() => doAction('time', ticks < 13000 ? {on: true, value: ticks} : {on: false, value: Math.min(10999, ticks - 13000)}))(); };
  const target = choose(S.bossFor && g.players.some((p) => p.id + ':' + p.name === S.bossFor) ? S.bossFor : some ? g.players[0].id + ':' + g.players[0].name : '', some ? g.players.map((p) => [p.id + ':' + p.name, p.name]) : [['', '–']], (v) => { S.bossFor = v; }, {'aria-label': t('player'), 'data-focus': 'bossfor'});
  const at = () => { const i = target.value.indexOf(':'); return {id: +target.value.slice(0, i), name: target.value.slice(i + 1)}; };
  const boss = (key) => button(t('b_' + key), act(async () => {
    if (!some) throw new ApiError(t('boss_nobody'));
    if (!await ask({title: t('b_' + key), help: t('boss_ask', at().name), ok: t('call_boss'), bad: true})) return;
    await doAction('boss', {...at(), thing: 'minecraft:' + key}, null); toast(t('boss_called'));
  }), 'small' + (some ? '' : ' faint'), {'data-focus': 'boss' + key});
  return [h('div', {class: 'split even'},
    h('div', {class: 'stack'},
      panel([t('time_title'), h('span', {class: 'clock small'}, gameClock(g))], h('div', {class: 'pad stack', style: {gap: '14px'}},
        h('div', {class: 'row'}, timeButtons('')),
        h('div', {class: 'row'}, h('label', {class: 'row'}, t('time_exact'), h('input', {type: 'time', value: `${String(Math.floor(minutes / 60)).padStart(2, '0')}:${String(minutes % 60).padStart(2, '0')}`, onchange: (e) => setTime(e.target.value), 'data-focus': 'time'})),
          h('label', {class: 'row'}, t('moon'), choose(g.moon, [0, 1, 2, 3, 4, 5, 6, 7].map((i) => [i, t('moon_' + i)]), (v) => act(() => doAction('moon', {value: +v}))(), {'data-focus': 'moon'}))))),
      panel([t('events_title')], h('div', {class: 'opts'}, HAPPENINGS.map((k) => h('div', {class: 'opt'}, h('div', {class: 'what'}, t('ev_' + k), h('div', {class: 'help'}, t('evh_' + k))), h('div', {class: 'ctl'}, toggle(on.has(k), t('ev_' + k), (v) => act(async () => { try { await doAction('event', {key: k, on: v}); } finally { drawView(); } })(), 'ev' + k)))),
        h('div', {class: 'opt'}, h('div', {class: 'what'}, t('difficulty'), h('div', {class: 'help'}, t('mode_help'))), h('div', {class: 'ctl'}, modeSelect(g)))))),
    h('div', {class: 'stack'},
      panel([t('bosses'), h('label', {class: 'row'}, h('span', {class: 'soft'}, t('at_player')), target)], h('div', {class: 'pad stack', style: {gap: '14px'}},
        g.bosses.length ? h('div', {class: 'stack tight'}, g.bosses.map((b) => h('div', {class: 'row'}, h('b', {class: 'grow'}, b.name), lifeBar(b.life, b.lifeMax)))) : null,
        some ? null : h('div', {class: 'soft'}, t('boss_nobody')), h('div', {class: 'chips'}, BOSSES.map(boss)),
        h('div', {class: 'row'}, button(t('call_npc'), act(async () => {
          if (!some) throw new ApiError(t('boss_nobody'));
          await loadLibrary().catch(() => {});
          const r = await askUntil({title: t('call_npc'), help: t('call_npc_help', at().name), ok: t('call'), check: needName('npc'), fields: [findField('npc', t('creature'), creatureList()), number('number', t('amount'), 1, 1, 50)]}, (d) => doAction('npc', {...at(), thing: d.npc, number: +d.number}, null));
          if (r) toast(t('done'));
        }), some ? '' : 'faint', {'data-focus': 'npc'})))),
      panel([t('cleaning')], h('div', {class: 'opts'}, [['butcher', 'butcher_help', num(g.npcs)], ['sweep', 'sweep_help', num(g.items)]].map(([k, help, n]) => h('div', {class: 'opt'}, h('div', {class: 'what'}, t(k), h('div', {class: 'help'}, t(help, n))), h('div', {class: 'ctl'}, button(t('do_it'), act(async () => { const r = await doAction(k, {}, null); toast(r.result != null ? t('done_n', r.result) : t('done')); }), 'small', {'data-focus': k}))))))))];
}
const modeSelect = (g) => choose(g.mode, MODES.map((m) => [m, t('mode_' + m)]), (v) => act(async () => { if (await ask({title: t('mode_ask', t('mode_' + v)), help: t('mode_help'), ok: t('change')})) await doAction('mode', {value: +v}); else drawView(); })(), {'aria-label': t('difficulty'), 'data-focus': 'mode'});
function residentsTab() {
  const d = of().residents;
  if (!d) return h('div', {class: 'empty'}, t('loading'));
  const kind = (r) => tidy(r.kind), items = (r) => [r.name, [t('watch_live'), () => watchAt(r.x, r.y, '', OVERWORLD, r.h)], [t('show_on_map'), () => showOnMap(r.x, r.y, OVERWORLD)], [t('rename'), async () => { const x = await askUntil({title: t('npc_name'), ok: t('save'), fields: h('label', {class: 'field'}, t('name'), h('input', {name: 'text', value: r.name, required: true, maxlength: '40'}))}, (v) => sapi('world/edit', {action: 'npcname', id: r.id, text: v.text})); if (x) { toast(t('saved')); await loadView(); } }], null, [t('remove'), async () => { if (await sure(t('npc_remove', r.name), t('npc_remove_help'), t('remove'))) { await sapi('world/edit', {action: 'npcgone', id: r.id}); await loadView(); } }, 'bad']];
  return h('div', {class: 'stack'}, h('p', {class: 'soft'}, t('residents_help')), h('section', {class: 'sheet'}, dataTable('residents', d.map((r) => ({...r, i: r.id})), [['kind', 'resident', 'text', kind], ['rname', 'name', 'text', (r) => r.name || '–'], ['rlife', 'life', 'num', (r) => r.life || 0], ['home', 'place', 'node', (r) => r.x, (r) => `${Math.round(r.x)} ${Math.round(r.h)} ${Math.round(r.y)}`]], items, 'no_residents')));
}
function chestsTab() {
  const list = of().chests, q = of().chestFind, look = (v) => { of().chestFind = v; act(async () => { await findChests(); if (S.view === 'world') drawView(); })(); }, limit = S.shown.chests || 60;
  return h('div', {class: 'stack'}, h('div', {class: 'row'}, h('div', {class: 'grow'}, itemSearch({words: true, value: q ? q.name : '', label: t('chest_find'), pick: look, clear: () => { if (q) look(null); }})), q ? [button(t('mark_live'), act(async () => { go('live'); await seek(q); }), 'go'), button(t('show_on_map'), act(async () => { go('map'); await seek(q); }))] : null), h('p', {class: 'soft hint'}, t('chests_help')),
    !list ? h('div', {class: 'empty'}, t('loading')) : !list.length ? h('section', {class: 'sheet'}, h('div', {class: 'empty'}, t('no_chests'))) :
      h('section', {class: 'sheet opts'}, list.slice(0, limit).map((c) => h('div', {class: 'opt chest'}, h('div', {class: 'what'}, h('b', {}, c.name || itemTitle(c.id)), h('span', {class: 'soft hint'}, ` ${c.x} ${c.h} ${c.y} · ${dimName(c.dim)}`), (c.items || []).length ? h('div', {class: 'slots loose'}, c.items.map((i) => slot(i, null, q && q.id === i.id ? {'data-hit': '1'} : null))) : h('div', {class: 'help'}, t('empty'))), h('div', {class: 'ctl'}, button(t('edit'), act(async () => { await openChest(c.x, c.h, c.y, c.dim); await findChests(); drawView(); }), 'small'), button(t('watch_live'), () => watchAt(c.x + 0.5, c.y + 0.5, '', c.dim, c.h), 'small'), button(t('show_on_map'), () => showOnMap(c.x, c.y, c.dim), 'small')))),
        list.length > limit ? h('div', {class: 'empty'}, button(t('show_all', num(list.length)), () => { S.shown.chests = 1e9; drawView(); }, 'small')) : null));
}
/* rules of the game: the old names and since 1.21.11 the new ones */
const RULES_OF_GAME = {
  players: 'keepInventory/keep_inventory naturalRegeneration/natural_health_regeneration doImmediateRespawn/immediate_respawn playersSleepingPercentage/players_sleeping_percentage spawnRadius/respawn_radius fallDamage/fall_damage fireDamage/fire_damage drowningDamage/drowning_damage freezeDamage/freeze_damage pvp/pvp doLimitedCrafting/limited_crafting enderPearlsVanishOnDeath/ender_pearls_vanish_on_death locatorBar/locator_bar',
  creatures: 'doMobSpawning/spawn_mobs spawnMonsters/spawn_monsters mobGriefing/mob_griefing doMobLoot/mob_drops doInsomnia/spawn_phantoms doPatrolSpawning/spawn_patrols doTraderSpawning/spawn_wandering_traders doWardenSpawning/spawn_wardens disableRaids/- -/raids forgiveDeadPlayers/forgive_dead_players universalAnger/universal_anger maxEntityCramming/max_entity_cramming spawnerBlocksEnabled/spawner_blocks_work',
  world: 'doDaylightCycle/advance_time doWeatherCycle/advance_weather doFireTick/- -/fire_spread_radius_around_player doTileDrops/block_drops doEntityDrops/entity_drops randomTickSpeed/random_tick_speed doVinesSpread/spread_vines snowAccumulationHeight/max_snow_accumulation_height waterSourceConversion/water_source_conversion lavaSourceConversion/lava_source_conversion tntExplodes/tnt_explodes blockExplosionDropDecay/block_explosion_drop_decay mobExplosionDropDecay/mob_explosion_drop_decay tntExplosionDropDecay/tnt_explosion_drop_decay projectilesCanBreakBlocks/projectiles_can_break_blocks minecartMaxSpeed/max_minecart_speed allowEnteringNetherUsingPortals/allow_entering_nether_using_portals',
  messages: 'showDeathMessages/show_death_messages announceAdvancements/show_advancement_messages commandBlockOutput/command_block_output sendCommandFeedback/send_command_feedback logAdminCommands/log_admin_commands reducedDebugInfo/reduced_debug_info spectatorsGenerateChunks/spectators_generate_chunks commandBlocksEnabled/command_blocks_work disableElytraMovementCheck/- -/elytra_movement_check'
};
const RULE_PAIRS = Object.entries(RULES_OF_GAME).flatMap(([g, l]) => l.split(' ').map((x) => [...x.split('/'), g]));
const ruleLabel = (k) => { const p = RULE_PAIRS.find((x) => x[0] === k || x[1] === k), n = p ? (p[0] === '-' ? p[1] : p[0]) : k; return TEXT['gr_' + n + '_name'] ? t('gr_' + n + '_name') : TEXT['gmr_' + n] ? t('gmr_' + n) : tidy(k.replace(/([A-Z])/g, '_$1').toLowerCase()); };
/** The name of a rule in the version of this instance. */
const ruleNow = (old) => { const p = RULE_PAIRS.find((x) => x[0] === old), s = srv(); return p && s && cmpVersion(s.mc || '0', '1.21.11') >= 0 ? p[1] : old; };
function propRow({key: k, value: v}) {
  const label = ruleLabel(k), put = async (x) => { try { await doAction('prop', {key: k, text: String(x)}); } finally { of().props = await sapi('world/props').catch(() => of().props); drawView(); } };
  let control;
  if (v === 'true' || v === 'false') control = toggle(v === 'true', label, (x) => act(() => put(x))(), 'pp' + k);
  else { const b = h('button', {class: 'btn go small', hidden: true}, t('save')), i = h('input', {type: 'number', class: 'short', required: true, value: v, min: '-1', max: '100000000', 'aria-label': label, 'data-focus': 'pp' + k, oninput: () => { b.hidden = i.value === v; }}); control = h('form', {class: 'row', onsubmit: act(() => put(i.value.trim()))}, b, i); }
  return h('div', {class: 'opt'}, h('div', {class: 'what'}, label, h('div', {class: 'help'}, h('code', {}, k))), h('div', {class: 'ctl'}, control));
}
function allTab() {
  const d = of().props; if (!d) return h('div', {class: 'empty'}, t('loading')); if (!d.length) return h('div', {class: 'empty'}, t('none_found'));
  const groupOf = (k) => (RULE_PAIRS.find((x) => x[0] === k || x[1] === k) || [0, 0, 'world'])[2], group = (g) => { const l = d.filter((x) => groupOf(x.key) === g); return l.length ? panel([t('props_' + g)], h('div', {class: 'opts'}, l.map(propRow))) : null; };
  return [h('p', {class: 'soft space'}, t('props_help')), h('div', {class: 'split even'}, h('div', {class: 'stack'}, group('players'), group('messages')), h('div', {class: 'stack'}, group('creatures'), group('world')))];
}
PAGES.world = () => {
  const g = game(), tab = S.worldTab || 'now', pick = (v) => { S.worldTab = v; if (v === 'chests') of().chests = null; drawView(); loadView().catch(report); };
  const head = [header(t('world'), g ? segment(tab, ['now', 'all', 'residents', 'chests'].map((k) => [k, t('wt_' + k)]), pick) : null, copySetButton('gamerules')), offlineNote()];
  return g ? [...head, {now: nowTab, all: allTab, residents: residentsTab, chests: chestsTab}[tab](g)] : head;
};
