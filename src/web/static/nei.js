'use strict';
/* The bag of the administrator who walks in the world, and the browser of things and recipes beside it. It looks
 * and works like Not Enough Items. Bags of real players can be opened in the same window. */

const NEI = {of: '', slots: {}, marks: [], saves: [], opts: {}, hand: null, keep: 0, wear: 0, seen: ''};
const NEI_CELL = 36, ARMOR_SLOTS = [103, 102, 101, 100];
const itemOf = (s) => (s ? blockName(s.state || s.id) : '');
/** How many pieces lie in one place. The files of the game do not tell it, tools and clothes lie alone. */
function stackOf(id) {
  const n = id.split(':').pop();
  if (/_(sword|pickaxe|axe|shovel|hoe|helmet|chestplate|leggings|boots|horse_armor|bed|boat|raft|minecart|paxel|hammer|drill|bow|staff|wand)$|^(bow|crossbow|trident|mace|shield|elytra|shears|fishing_rod|flint_and_steel|brush|spyglass|minecart|potion|splash_potion|lingering_potion|saddle|totem_of_undying|cake|enchanted_book|water_bucket|lava_bucket|milk_bucket|powder_snow_bucket|.*_stew|.*_soup|music_disc_.*)$/.test(n)) return 1;
  return /^(ender_pearl|egg|snowball|bucket|honey_bottle|armor_stand|written_book)$|_(sign|banner)$/.test(n) ? 16 : 64;
}
const barFromBag = () => { WALK.bar = Array.from({length: 9}, (_, i) => { const s = NEI.slots[i]; return s ? s.state || s.id : ''; }); };
/** The bag is kept on the server for every administrator and instance. */
async function loadBag() {
  const id = S.at; if (NEI.of === id) { barFromBag(); return; }
  const d = await sapi('bag'); if (S.at !== id) return;
  const good = (o) => Object.fromEntries(Object.entries(o || {}).filter(([k, v]) => /^\d+$/.test(k) && v && typeof v.id === 'string' && v.n > 0));
  Object.assign(NEI, {of: id, hand: null, slots: d ? good(d.slots) : Object.fromEntries(WALK.bar.map((s, i) => [i, s ? {id: blockName(s), n: 64, ...(s.includes('[') ? {state: s} : {})} : null]).filter(([, v]) => v)), marks: d && Array.isArray(d.marks) ? d.marks.filter((x) => typeof x === 'string') : [], saves: d && Array.isArray(d.saves) ? d.saves.map((x) => x && {name: String(x.name || ''), slots: good(x.slots)}) : [], opts: {mode: 'cheat', q: '', kind: 'all', owner: '', amount: 0, ...(d && d.opts)}});
  barFromBag();
}
function sendBag() { clearTimeout(NEI.keep); if (!NEI.keep) return; NEI.keep = 0; const {of: id, slots, marks, saves, opts} = NEI; api(`server/${id}/bag`, {bag: {slots, marks, saves, opts}}).catch(report); }
function keepBag() { barFromBag(); clearTimeout(NEI.keep); NEI.keep = setTimeout(sendBag, 600); }
addEventListener('pagehide', () => sendBag());

/** Text of the search as in NEI: words, @mod, $tag, -not, "more words", one|other. */
function neiSearch(text, tagged) {
  const alts = plainText(text).split('|').map((a) => [...a.matchAll(/(-?)([@$#]?)(?:"([^"]*)"|(\S+))/g)].map((m) => ({no: !!m[1], kind: m[2], w: m[3] !== undefined ? m[3] : m[4]})).filter((x) => x.w)).filter((a) => a.length);
  if (!alts.length) return null;
  const one = (i, x) => (x.kind === '@' ? i.id.split(':')[0].includes(x.w) : x.kind === '$' ? !!(tagged[x.w] && tagged[x.w].has(i.id)) : i.find.includes(x.w)) !== x.no;
  return Object.assign((i) => alts.some((a) => a.every((x) => one(i, x))), {tags: alts.flat().filter((x) => x.kind === '$').map((x) => x.w)});
}
const RECIPE_TABLES = {'minecraft:crafting': 'crafting_table', 'minecraft:smelting': 'furnace', 'minecraft:blasting': 'blast_furnace', 'minecraft:smoking': 'smoker', 'minecraft:campfire_cooking': 'campfire', 'minecraft:stonecutting': 'stonecutter', 'minecraft:smithing': 'smithing_table'};
const recipeTable = (k) => { if (RECIPE_TABLES[k]) return 'minecraft:' + RECIPE_TABLES[k]; const l = library(), [s, n] = k.split(':'); return [k, `${s}:${n}_table`, `${s}:${n}_machine`, `${s}:mechanical_${n.replace(/ing$/, '')}`, `${s}:${n.replace(/ing$/, 'er')}`].find((x) => l.byId.has(x)) || k; };
const recipeTitle = (k) => (RECIPE_TABLES[k] && k !== 'minecraft:crafting' && k !== 'minecraft:smithing' ? itemTitle('minecraft:' + RECIPE_TABLES[k]) : k === 'minecraft:crafting' ? t('nei_crafting') : k === 'minecraft:smithing' ? t('nei_smithing') : tidy(k));

class Nei {
  constructor(walk) {
    Object.assign(this, {walk, who: '', other: null, page: 0, shown: [], over: null, trash: false, light: false, press: null, chain: Promise.resolve(), busy: 0, past: [], recipe: null, tick: 0, tagged: {}, panel: '', dead: false, ender: false, last: ''});
    this.root = h('div', {class: 'nei', tabindex: '-1', role: 'dialog', 'aria-label': t('nei_title')}); this.left = h('div', {class: 'nei-left'}); this.mid = h('div', {class: 'nei-mid'}); this.right = h('div', {class: 'nei-right'});
    this.tip = h('div', {class: 'nei-tip', hidden: true}); this.carry = h('div', {class: 'nei-carry', hidden: true});
    this.search = h('input', {type: 'text', class: 'nei-search', maxlength: '120', spellcheck: 'false', autocomplete: 'off', placeholder: t('nei_search'), 'aria-label': t('nei_search'), title: t('nei_search_help'), value: NEI.opts.q, oninput: () => { NEI.opts.q = this.search.value; keepBag(); this.page = 0; this.fill(); }, ondblclick: () => { this.light = !this.light; this.search.classList.toggle('light', this.light); this.drawMid(); }});
    this.grid = h('div', {class: 'nei-grid'}); this.count = h('span', {class: 'nei-page'}); this.amount = h('input', {type: 'text', inputmode: 'numeric', class: 'nei-amount', maxlength: '4', 'aria-label': t('nei_amount'), title: t('nei_amount_help'), value: NEI.opts.amount || '', placeholder: t('nei_stack'), oninput: () => { this.setAmount(+this.amount.value.replace(/\D/g, '') || 0, true); }});
    const l = library(), b = (text, fn, title) => h('button', {type: 'button', class: 'nei-btn', onclick: fn, title, 'aria-label': title}, text), sel = (value, items, fn, label) => choose(value, items, (v) => { fn(v); keepBag(); this.page = 0; this.fill(); this.root.focus({preventScroll: true}); }, {class: 'nei-select', 'aria-label': label});
    const owners = l.owners.slice().sort((a, c) => (c === 'minecraft') - (a === 'minecraft') || a.localeCompare(c)); if (!owners.includes(NEI.opts.owner)) NEI.opts.owner = '';
    this.right.append(h('div', {class: 'nei-row'}, b('◀', () => this.turn(-1), t('nei_before')), this.count, b('▶', () => this.turn(1), t('nei_after'))),
      h('div', {class: 'nei-row'}, sel(NEI.opts.kind, Object.keys(ITEM_KINDS).map((k) => [k, t('ik_' + k)]), (v) => { NEI.opts.kind = v; }, t('nei_subset')), owners.length > 1 ? sel(NEI.opts.owner, [['', t('all_mods')], ...owners.map((o) => [o, o])], (v) => { NEI.opts.owner = v; }, t('mod')) : null), this.grid,
      h('div', {class: 'nei-row'}, b('−', () => this.setAmount(Math.max(0, (NEI.opts.amount || 0) - (this.shift ? 64 : 1))), t('nei_less')), this.amount, b('+', () => this.setAmount((NEI.opts.amount || 0) + (this.shift ? 64 : 1)), t('nei_more'))));
    this.root.append(this.left, this.mid, this.right, h('div', {class: 'nei-bottom'}, this.search), this.carry, this.tip); walk.box.append(this.root); walk.box.classList.add('has-nei');
    this.listen(); this.drawLeft(); this.drawMid(); this.fill();
    this.look = new ResizeObserver(() => this.drawItems()); this.look.observe(this.grid); this.clock = setInterval(() => this.beat(), 1000); this.root.focus({preventScroll: true});
  }

  /* ---- bags ---- */
  get own() { return !this.who; }
  bag() { return this.own ? NEI.slots : this.other || {}; }
  person() { const g = game(); return g && g.players.find((p) => p.name === this.who); }
  put(n, v) {
    const s = this.bag(); if (v && v.n > 0) s[n] = v; else delete s[n];
    if (this.own) { keepBag(); this.walk.drawBar(); this.walk.wear(); return; }
    const p = this.person(); if (!p) return; const x = v && v.n > 0 ? v : null; this.busy++; // a player has it at once, one change after another
    this.chain = this.chain.then(() => doAction('inventoryset', {...who(p), value: n, thing: x ? x.id : '', number: x ? x.n : 0, more: x ? x.more || '' : ''}, null)).catch(report).finally(() => { if (!--this.busy) this.pull().catch(() => {}); });
  }
  async pull() {
    const p = this.person(); if (this.own) return; if (!p) { this.choose(''); toast(t('nei_left'), true); return; }
    const name = this.who, d = await sapi(`world/inventory?id=${p.id}&name=${encodeURIComponent(p.name)}`); if (this.dead || this.busy || this.who !== name) return; const text = JSON.stringify(d); if (text === this.last) return; this.last = text;
    this.other = Object.fromEntries([...d.items.map((i) => [i.slot, i]), ...d.ender.map((i) => [200 + i.slot, i])].map(([n, i]) => [n, {id: i.id, n: i.n, more: i.more || '', name: i.name}])); this.drawMid();
  }
  choose(name) { this.who = name; this.other = null; this.last = ''; this.ender = false; this.drawLeft(); this.drawMid(); this.pull().catch(report); }
  same(a, b) { return a && b && a.id === b.id && (a.more || '') === (b.more || '') && (a.state || '') === (b.state || ''); }
  /** Puts things to those that are there already, then into empty places. Returns what was left. */
  add(v, places = [...Array(36).keys()]) {
    const s = this.bag(), most = stackOf(v.id); let n = v.n; for (const i of places) { const o = s[i]; if (n && this.same(o, v) && o.n < most) { const k = Math.min(n, most - o.n); this.put(i, {...o, n: o.n + k}); n -= k; } }
    for (const i of places) if (n && !s[i]) { const k = Math.min(n, most); this.put(i, {...v, n: k}); n -= k; } return n;
  }
  give(id, n) { if (id.startsWith('~')) return; const left = this.add({id, n: n || NEI.opts.amount || stackOf(id)}); remember(id); if (left) toast(t('nei_full'), true); this.drawMid(); }
  click(n, e) {
    const s = this.bag(), v = s[n], H = NEI.hand; if (this.trash) { if (v) { if (e.shiftKey) { for (const k of Object.keys(s)) if (s[k] && s[k].id === v.id) this.put(+k, null); } else this.put(n, null); } this.drawMid(); return; }
    if (e.button === 1) { if (v) NEI.hand = {...v, n: stackOf(v.id)}; } else if (H) {
      const most = Math.max(stackOf(H.id), H.n > 64 ? 99 : 1), one = e.button === 2;
      if (!v) { const k = one ? 1 : Math.min(H.n, most); this.put(n, {...H, n: k}); NEI.hand = H.n > k ? {...H, n: H.n - k} : null; } else if (this.same(v, H)) { const k = Math.max(0, Math.min(one ? 1 : H.n, most - v.n)); this.put(n, {...v, n: v.n + k}); NEI.hand = H.n > k ? {...H, n: H.n - k} : null; } else if (!one) { this.put(n, H); NEI.hand = v; }
    } else if (v && e.shiftKey) { this.put(n, null); const to = n < 9 ? [9, 36] : n < 36 ? [0, 9] : [0, 36], left = this.add(v, Array.from({length: to[1] - to[0]}, (_, i) => to[0] + i)); if (left) this.put(n, {...v, n: left}); } else if (v) { const k = e.button === 2 ? Math.ceil(v.n / 2) : v.n; NEI.hand = {...v, n: k}; this.put(n, v.n > k ? {...v, n: v.n - k} : null); }
    this.drawMid(); this.drawCarry();
  }
  /** Throws things on the ground in front of the walker. */
  throwOut(v) { const p = this.walk.p; if (!v || p[1] === null) return; const f = this.walk.forward(); this.walk.edit({action: 'itemat', id: v.id, n: Math.min(99, v.n), x: Math.floor(p[0] + f[0] * 2), h: Math.floor(p[1] + 1), y: Math.floor(p[2] + f[2] * 2)}).catch(report); }
  setAmount(n, typed) { NEI.opts.amount = Math.min(2304, n); if (!typed) this.amount.value = n || ''; keepBag(); }

  /* ---- drawing ---- */
  cell(where, v, n, cls = '') {
    const e = h('button', {type: 'button', tabindex: '-1', class: 'nei-cell ' + cls, 'aria-label': v ? this.nameOf(v.id) + (v.n > 1 ? ' × ' + num(v.n) : '') : t('empty_place')}); e.nei = {where, v, n}; if (where === 'slot') e.dataset.slot = n;
    if (v) { e.append(v.id.startsWith('~') ? this.fluid(v.id) : itemPicture(itemOf(v), 32)); if (v.id.startsWith('~') ? v.n > 1 : v.n > 1) e.append(h('span', {class: 'n'}, v.n >= 10000 ? Math.round(v.n / 1000) + 'k' : String(v.n))); if (v.c) e.append(h('span', {class: 'c'}, Math.round(v.c * 1000) / 10 + '%')); }
    if (v && where === 'slot') { if (v.more) e.classList.add('special'); if (this.light && this.match) { const i = itemById(v.id); e.classList.add(i && this.match(i) ? 'lit' : 'dim'); } } return e;
  }
  fluid(id) { const b = id.slice(1) + '_bucket'; return itemById(b) ? itemPicture(b, 32) : h('i', {class: 'nei-fluid', style: {background: nameColour(id)}}); }
  nameOf(id) { return id.startsWith('~') ? tidy(id.slice(1)) : itemTitle(blockName(id)); }
  drawLeft() {
    const p = this.person(), g = game(), rain = g && g.events.includes('rain'), b = (cls, text, title, fn, on) => h('button', {type: 'button', class: 'nei-btn ' + cls, 'aria-pressed': on === undefined ? null : String(!!on), title, onclick: () => { fn(); this.root.focus({preventScroll: true}); }}, text), go_ = (...a) => act(() => doAction(...a));
    const time = ([k, icon_]) => b('', icon_, t('time_' + k), go_('time', {on: TIMES[k][0], value: TIMES[k][1]}, null));
    const saves = this.panel === 'saves' ? h('div', {class: 'nei-saves'}, Array.from({length: 7}, (_, i) => { const x = NEI.saves[i]; return h('div', {class: 'nei-row'}, h('button', {type: 'button', class: 'nei-btn wide', disabled: !x, title: t('nei_load'), onclick: () => { for (let n = 0; n < 200; n++) if (this.bag()[n] || x.slots[n]) this.put(n, x.slots[n] ? {...x.slots[n]} : null); this.drawMid(); this.root.focus({preventScroll: true}); }}, x ? x.name : t('nei_save_empty', i + 1)),
      b('', '✎', t('nei_save'), act(async () => { const r = await ask({title: t('nei_save'), ok: t('save'), fields: field(t('name'), h('input', {name: 'name', maxlength: '24', required: true, value: x ? x.name : t('nei_save_name', i + 1)}))}); if (r) { NEI.saves[i] = {name: r.name.trim(), slots: Object.fromEntries(Object.entries(this.bag()).filter(([n]) => +n < 200).map(([n, v]) => [n, {...v}]))}; for (let k = 0; k < i; k++) NEI.saves[k] = NEI.saves[k] || null; keepBag(); this.drawLeft(); } })), x ? b('', '✕', t('delete'), () => { NEI.saves[i] = null; keepBag(); this.drawLeft(); }) : null); })) : null;
    this.left.replaceChildren(h('div', {class: 'nei-tools'}, b('wide', t(NEI.opts.mode === 'cheat' ? 'nei_mode_cheat' : 'nei_mode_recipe'), t('nei_mode_help'), () => { NEI.opts.mode = NEI.opts.mode === 'cheat' ? 'recipe' : 'cheat'; keepBag(); this.drawLeft(); }),
      b('', '🗑', t('nei_trash'), () => { if (NEI.hand) { NEI.hand = null; this.drawCarry(); } else { this.trash = !this.trash; this.root.classList.toggle('trash', this.trash); this.drawLeft(); } }, this.trash), b('', '🌧', t(rain ? 'nei_dry' : 'nei_rain'), go_('event', {key: 'rain', on: !rain}, null), rain), b('', '💾', t('nei_saves'), () => { this.panel = this.panel === 'saves' ? '' : 'saves'; this.drawLeft(); }, this.panel === 'saves'),
      [['dawn', '🌅'], ['noon', '☀'], ['dusk', '🌇'], ['midnight', '🌙']].map(time), p ? b('', '❤', t('heal'), go_('heal', {...who(p), value: Math.max(1, p.lifeMax)}, 'healed')) : null, p ? [0, 1, 2, 3].map((n) => b('', 'SCAP'[n], t('nei_gamemode', ['Survival', 'Creative', 'Adventure', 'Spectator'][n]), go_('gamemode', {...who(p), value: n}))) : null, b('', '?', t('nei_help'), act(() => this.help()))), saves || '',
      h('div', {class: 'nei-marks'}, h('span', {class: 'nei-word'}, t('nei_marks')), NEI.marks.length ? h('div', {class: 'nei-markgrid'}, NEI.marks.map((id) => this.cell('mark', {id, n: 1}))) : h('span', {class: 'nei-faint'}, t('nei_marks_none')))); this.leftKey = `${rain}`;
  }
  drawMid() {
    this.over = null; if (this.recipe) { this.drawRecipes(); return; } const s = this.bag(), some = (a, n) => Array.from({length: n}, (_, i) => this.cell('slot', s[a + i], a + i)), g = game(), names = g ? g.players.map((p) => p.name) : [];
    const pick = choose(this.who, [['', S.me && S.me.name ? t('nei_mine', S.me.name) : t('nei_mine_short')], ...names.map((n) => [n, n])], (v) => { this.choose(v); this.root.focus({preventScroll: true}); }, {class: 'nei-select', 'aria-label': t('nei_whose')}); this.names = names.join();
    const bin = h('button', {type: 'button', tabindex: '-1', class: 'nei-cell bin', title: t('nei_bin')}, '🗑'); bin.nei = {where: 'bin'};
    this.mid.replaceChildren(h('div', {class: 'nei-win'}, h('div', {class: 'nei-row'}, pick, this.own ? null : h('button', {type: 'button', class: 'nei-btn', 'aria-pressed': String(this.ender), onclick: () => { this.ender = !this.ender; this.drawMid(); }}, t('nei_ender')), h('span', {class: 'grow'}), h('button', {type: 'button', class: 'nei-btn', 'aria-label': t('close'), onclick: () => this.close()}, '✕')),
      this.ender ? h('div', {class: 'nei-slots'}, some(200, 27)) : h('div', {class: 'nei-body'}, h('div', {class: 'nei-col'}, ARMOR_SLOTS.map((n) => this.cell('slot', s[n], n, 'armor a' + n))), this.figure(s), h('div', {class: 'nei-col end'}, this.cell('slot', s[150], 150, 'off'), bin)),
      !this.own && !this.other ? h('div', {class: 'nei-word'}, t('loading')) : null, h('div', {class: 'nei-slots'}, some(9, 27)), h('div', {class: 'nei-slots belt'}, some(0, 9))));
  }
  /** A figure in its clothes, coloured by the material. */
  figure(s) {
    const cv = h('canvas', {class: 'nei-figure', width: 102, height: 140, 'aria-hidden': 'true'}), x = cv.getContext('2d'), ink = (n, usual) => { const v = s[n]; if (!v) return usual; const k = [['netherite', '#4a4247'], ['diamond', '#4fd6ce'], ['gold', '#f2cf44'], ['iron', '#d6d6d6'], ['chainmail', '#8f8f97'], ['leather', '#8f5a35'], ['turtle', '#4fae57'], ['allthemodium', '#f0c869'], ['vibranium', '#37c9a4'], ['unobtainium', '#b55fe0']].find(([w]) => v.id.includes(w)); return k ? k[1] : nameColour(v.id); };
    const box = (c, a, b, w, hh) => { x.fillStyle = c; x.fillRect(a, b, w, hh); x.fillStyle = 'rgb(0 0 0/.22)'; x.fillRect(a + w * 0.7, b, w * 0.3, hh); };
    const hold = s[this.own ? WALK.at : 0], name = this.own ? '' : this.who, p = this.person(), inHand = this.own ? itemOf(hold) : p && p.held || itemOf(hold), paint = () => {
      x.fillStyle = '#000'; x.fillRect(0, 0, 102, 140); if (drawFigure(x, name, s, inHand, [-6.6, 13, 3.6])) return;
      box('#d8ab88', 39, 12, 24, 24); if (s[103]) box(ink(103), 37, 9, 28, 15); else box('#4a3320', 39, 12, 24, 7); x.fillStyle = '#fff'; x.fillRect(43, 25, 5, 3); x.fillRect(54, 25, 5, 3); x.fillStyle = '#4b3fa8'; x.fillRect(46, 25, 2, 3); x.fillRect(54, 25, 2, 3);
    box(ink(102, '#2f8f86'), 39, 37, 24, 38); box(s[102] ? ink(102) : '#d8ab88', 27, 37, 11, 36); box(s[102] ? ink(102) : '#d8ab88', 64, 37, 11, 36); box(ink(101, '#34406e'), 39, 76, 11, 38); box(ink(101, '#34406e'), 52, 76, 11, 38); box(ink(100, '#5b5b5b'), 38, 106, 13, 12); box(ink(100, '#5b5b5b'), 51, 106, 13, 12);
      if (inHand) drawItem(x, inHand, 14, 62, 24); if (s[150]) drawItem(x, itemOf(s[150]), 64, 62, 24);
    }; paint(); const again = () => { if (cv.isConnected) paint(); else if (this.dead || this.fig !== cv) PIC.wake.delete(again); }; this.fig = cv; PIC.wake.add(again); return cv;
  }
  fill() {
    const l = library(), o = NEI.opts; if (!ITEM_KINDS[o.kind]) o.kind = 'all'; const m = this.match = neiSearch(o.q || '', this.tagged);
    if (m) for (const w of new Set(m.tags)) if (this.tagged[w] === undefined && w.length > 1) { this.tagged[w] = null; sapi('world/tagged?find=' + encodeURIComponent(w)).then((r) => { this.tagged[w] = new Set(r); if (!this.dead) this.fill(); }).catch(() => { delete this.tagged[w]; }); }
    this.shown = l.items.filter((i) => ITEM_KINDS[o.kind](i) && (!o.owner || i.id.startsWith(o.owner + ':')) && (!m || m(i))); this.drawItems(); if (this.light) this.drawMid();
  }
  drawItems() {
    if (this.dead) return; const cols = Math.max(1, Math.floor(this.grid.clientWidth / NEI_CELL)), rows = Math.max(1, Math.floor(this.grid.clientHeight / NEI_CELL)), n = cols * rows, pages = Math.max(1, Math.ceil(this.shown.length / n)); this.page = (this.page % pages + pages) % pages;
    this.grid.style.gridTemplateColumns = `repeat(${cols},${NEI_CELL}px)`; this.grid.replaceChildren(...this.shown.slice(this.page * n, (this.page + 1) * n).map((i) => this.cell('item', {id: i.id, n: 1}))); this.count.textContent = `${this.page + 1}/${pages}`; this.count.title = t('things_found', num(this.shown.length));
  }
  turn(d) { this.page += d; this.drawItems(); this.root.focus({preventScroll: true}); }
  drawCarry() { const v = NEI.hand; this.carry.hidden = !v; if (v) this.carry.replaceChildren(itemPicture(itemOf(v), 32), v.n > 1 ? h('span', {class: 'n'}, String(v.n)) : ''); if (v) this.hideTip(); }
  hideTip() { this.tip.hidden = true; }
  drawTip(e) {
    const o = this.over, v = o && o.v; if (!v || NEI.hand || e.pointerType === 'touch') { this.hideTip(); return; } const i = itemById(blockName(v.id));
    if (this.tipOf !== o) { this.tipOf = o; this.tip.replaceChildren(h('b', {}, v.name || this.nameOf(v.id)), v.name && i ? h('div', {}, i.n) : '', ...enchantsOf(v.more).map((x) => h('div', {class: 'says'}, x)), h('div', {class: 'id'}, v.id.replace('~', '') + (v.id.startsWith('~') ? ` · ${num(v.n)} mB` : '')), v.tag ? h('div', {class: 'id'}, t('nei_any', '#' + v.tag)) : '', h('div', {class: 'mod'}, tidy(blockName(v.id).replace('~', '').split(':')[0] + ':' + blockName(v.id).replace('~', '').split(':')[0]))); }
    this.tip.hidden = false; const r = this.root.getBoundingClientRect(), x = e.clientX - r.left, y = e.clientY - r.top, w = this.tip.offsetWidth; this.tip.style.left = (x + 14 + w > r.width ? Math.max(2, x - w - 10) : x + 14) + 'px'; this.tip.style.top = Math.max(2, Math.min(y - 14, r.height - this.tip.offsetHeight - 2)) + 'px';
  }
  beat() {
    if (this.dead) return; this.tick++; const g = game(); if (g && String(g.events.includes('rain')) !== this.leftKey) this.drawLeft(); if (!this.recipe && g && g.players.map((p) => p.name).join() !== this.names && !this.root.querySelector('select:focus')) this.drawMid();
    if (this.recipe && !this.shift) this.turnThings(); if (!this.own && this.tick % 3 === 0 && !this.busy) this.pull().catch(() => {});
  }

  /* ---- recipes ---- */
  async open(id, use = false, kind = '', page = 0, back = true) {
    id = id.startsWith('~') ? id : blockName(id); const old = this.recipe, mine = this.asks = (this.asks || 0) + 1, per = this.per = this.mid.clientHeight > 620 ? 3 : 2; this.hideTip(); this.root.classList.add('waits');
    try {
      const d = await sapi(`world/recipes?id=${encodeURIComponent(id)}&use=${use ? 1 : 0}&kind=${encodeURIComponent(kind)}&from=${page * per}`); if (this.dead || mine !== this.asks) return;
      if (!d.kinds.length) { toast(t(use ? 'nei_no_uses' : 'nei_no_recipes', this.nameOf(id)), true); return; }
      if (back && old) this.past.push(old); this.recipe = {id, use, kind: d.kind, page, d}; this.drawMid();
    } finally { if (mine === this.asks) this.root.classList.remove('waits'); }
  }
  back() { const p = this.past.pop(); this.recipe = p || null; this.drawMid(); }
  drawRecipes() {
    const r = this.recipe, k = r.d.kinds.find((x) => x.kind === r.kind) || r.d.kinds[0], pages = Math.max(1, Math.ceil(k.n / this.per)), kinds = r.d.kinds, at = kinds.indexOf(k), go_ = (kind, page) => act(() => this.open(r.id, r.use, kind, page, false)), b = (text, title, fn) => h('button', {type: 'button', class: 'nei-btn', title, 'aria-label': title, onclick: fn}, text);
    const near = kinds.length > 9 ? kinds.slice(Math.max(0, Math.min(at - 4, kinds.length - 9)), Math.max(9, at + 5)) : kinds; this.turning = [];
    this.mid.replaceChildren(h('div', {class: 'nei-tabs'}, near.map((x) => h('button', {type: 'button', class: 'nei-tab', 'aria-pressed': String(x === k), title: `${recipeTitle(x.kind)} (${num(x.n)})`, onclick: go_(x.kind, 0)}, itemPicture(recipeTable(x.kind), 28)))),
      h('div', {class: 'nei-win recipes'}, h('div', {class: 'nei-row'}, b('◀', t('nei_before'), go_(kinds[(at + kinds.length - 1) % kinds.length].kind, 0)), h('b', {class: 'grow nei-title'}, recipeTitle(k.kind)), b('▶', t('nei_after'), go_(kinds[(at + 1) % kinds.length].kind, 0))),
        h('div', {class: 'nei-row nei-word'}, h('span', {class: 'grow'}, t(r.use ? 'nei_uses_of' : 'nei_recipes_of', this.nameOf(r.id))), h('button', {type: 'button', class: 'nei-link', onclick: act(() => this.open(r.id, !r.use))}, t(r.use ? 'nei_show_recipes' : 'nei_show_uses'))), h('div', {class: 'nei-list'}, r.d.list.slice(0, this.per).map((x) => this.recipeBox(x))),
        h('div', {class: 'nei-row'}, b('◀', t('nei_before'), go_(k.kind, (r.page + pages - 1) % pages)), h('span', {class: 'grow nei-title'}, `${r.page + 1}/${pages}`), b('▶', t('nei_after'), go_(k.kind, (r.page + 1) % pages)), b('↩', t('back'), () => { this.back(); this.root.focus({preventScroll: true}); }), b('✕', t('nei_bag'), () => { this.past = []; this.recipe = null; this.drawMid(); this.root.focus({preventScroll: true}); }))));
  }
  recipeBox(x) {
    const place = (s) => { if (!s.a.length) return this.cell('empty', null, 0); const v = {id: s.a[0], n: s.n, c: s.c, tag: s.tag}, e = this.cell('recipe', v); if (s.a.length > 1) this.turning.push({s, e, i: 0}); return e; }, craft = x.kind.startsWith('minecraft:crafting') && !x.w, cols = x.w || (craft ? 3 : Math.min(x.in.length, x.in.length > 9 ? 5 : 3)), list = x.in.slice(); if (craft) while (list.length < 9) list.push({a: []});
    const secs = x.time ? t('nei_seconds', num(Math.round(x.time / 2) / 10)) : '', xp = x.xp ? `${num(x.xp)} XP` : '';
    return h('div', {class: 'nei-recipe'}, h('div', {class: 'nei-slots', style: {gridTemplateColumns: `repeat(${cols},${NEI_CELL}px)`}}, list.map(place)), h('div', {class: 'nei-arrow'}, h('span', {}, '➜'), secs || xp ? h('small', {}, [secs, xp].filter(Boolean).join(' · ')) : null, craft || x.w > 0 && x.kind.includes('shapeless') ? h('small', {}, t('nei_any_order')) : null),
      h('div', {class: 'nei-slots out', style: {gridTemplateColumns: `repeat(${Math.min(3, x.out.length)},${NEI_CELL}px)`}}, x.out.map(place)), h('button', {type: 'button', class: 'nei-btn plus', title: t('nei_take'), 'aria-label': t('nei_take'), onclick: () => { const all = new Map(); for (const s of x.in) if (s.a.length && !s.a[0].startsWith('~')) { const now = this.turning.find((q) => q.s === s), id = now ? s.a[now.i] : s.a[0]; all.set(id, (all.get(id) || 0) + s.n); } let left = 0; for (const [id, n] of all) left += this.add({id, n}); toast(t(left ? 'nei_full' : 'nei_taken'), !!left); this.root.focus({preventScroll: true}); }}, '+'));
  }
  turnThings() { for (const x of this.turning || []) { if (this.over && x.e.nei === this.over) continue; x.i = (x.i + 1) % x.s.a.length; const v = {...x.e.nei.v, id: x.s.a[x.i]}, e = this.cell('recipe', v); x.e.replaceWith(e); x.e = e; } }

  /* ---- mouse and keys ---- */
  listen() {
    const r = this.root, on = this.offs = [], add = (e, n, f, o) => { e.addEventListener(n, f, o); on.push(() => e.removeEventListener(n, f, o)); }, at = (e) => { const c = e.target.closest && e.target.closest('.nei-cell'); return c && r.contains(c) ? c.nei : null; };
    add(r, 'pointerdown', (e) => {
      e.stopPropagation(); const o = at(e); this.shift = e.shiftKey; if (!o) { if (e.target === r || e.target === this.mid || e.target === this.left) { r.focus({preventScroll: true}); if (NEI.hand) { const H = NEI.hand, n = e.button === 2 ? 1 : H.n; this.throwOut({...H, n}); NEI.hand = H.n > n ? {...H, n: H.n - n} : null; this.drawCarry(); } } return; }
      e.preventDefault(); r.focus({preventScroll: true}); if (e.target.releasePointerCapture && e.target.hasPointerCapture && e.target.hasPointerCapture(e.pointerId)) e.target.releasePointerCapture(e.pointerId);
      if (o.where === 'bin') { if (NEI.hand) NEI.hand = null; else if (e.shiftKey) for (const k of Object.keys(this.bag())) if (+k < 200) this.put(+k, null); this.drawMid(); this.drawCarry(); return; }
      if (o.where === 'slot') { const had = !!NEI.hand; this.click(o.n, e); this.press = {from: o, x: e.clientX, y: e.clientY, slot: !had && NEI.hand && e.button === 0, far: false}; this.carryTo(e); return; }
      if (!o.v) return; if (NEI.hand && o.where !== 'recipe') { NEI.hand = null; this.drawCarry(); return; } this.press = {from: o, x: e.clientX, y: e.clientY, thing: true, button: e.button, far: false};
    });
    add(window, 'pointermove', (e) => {
      const p = this.press; this.shift = e.shiftKey; if (p && !p.far && Math.hypot(e.clientX - p.x, e.clientY - p.y) > 7) { p.far = true; if (p.thing && p.button === 0 && !p.from.v.id.startsWith('~')) { NEI.hand = {id: p.from.v.id, n: NEI.opts.amount || stackOf(p.from.v.id)}; this.drawCarry(); } }
      this.carryTo(e); const o = at(e); if (o !== this.over) this.over = o; this.drawTip(e);
    });
    add(window, 'pointerup', (e) => {
      const p = this.press; this.press = null; if (!p) return; const el = document.elementFromPoint(e.clientX, e.clientY), c = el && el.closest('.nei-cell'), o = c && r.contains(c) ? c.nei : null;
      if (p.far && NEI.hand && (p.thing || p.slot)) { if (o && o.where === 'slot' && o.n !== p.from.n) this.click(o.n, {button: 0}); else if (o && o.where === 'bin') { NEI.hand = null; this.drawCarry(); this.drawMid(); } return; }
      if (!p.thing || p.far) return; const id = p.from.v.id;
      if (NEI.opts.mode === 'recipe' || p.from.where === 'recipe') act(() => this.open(id, p.button === 2))(); else if (p.button === 1) { NEI.hand = {id, n: stackOf(id)}; this.carryTo(e); this.drawCarry(); } else this.give(id, p.button === 2 ? 1 : 0);
    });
    add(r, 'contextmenu', (e) => { if (e.target.tagName !== 'INPUT') e.preventDefault(); if (e.target === this.search) { e.preventDefault(); this.search.value = ''; this.search.dispatchEvent(new Event('input')); } }); add(r, 'auxclick', (e) => e.preventDefault()); add(r, 'mousedown', (e) => { if (e.button === 1) e.preventDefault(); });
    add(r, 'dblclick', (e) => { const o = at(e), H = NEI.hand; if (!H || !o || o.where !== 'slot') return; const s = this.bag(), most = stackOf(H.id); let n = H.n; for (const k of Object.keys(s)) if (n < most && this.same(s[k], H)) { const q = Math.min(most - n, s[k].n); n += q; this.put(+k, {...s[k], n: s[k].n - q}); } NEI.hand = {...H, n}; this.drawMid(); this.drawCarry(); });
    add(r, 'wheel', (e) => {
      e.preventDefault(); e.stopPropagation(); const d = (e.deltaY || e.deltaX) > 0 ? 1 : -1, o = at(e); if (this.right.contains(e.target)) { this.page += d; this.drawItems(); this.over = null; this.hideTip(); return; }
      if (this.recipe && this.mid.contains(e.target)) { const k = this.recipe.d.kinds.find((x) => x.kind === this.recipe.kind), pages = Math.ceil(k.n / this.per); if (pages > 1 && !this.root.classList.contains('waits')) act(() => this.open(this.recipe.id, this.recipe.use, k.kind, (this.recipe.page + d + pages) % pages, false))(); return; }
      if (o && o.where === 'slot' && o.v) { const v = this.bag()[o.n], n = Math.max(1, Math.min(stackOf(v.id), v.n - d)); if (n !== v.n) { this.put(o.n, {...v, n}); this.drawMid(); } }
    }, {passive: false});
    add(window, 'keyup', (e) => { this.shift = e.shiftKey; }, true);
    add(window, 'keydown', (e) => {
      this.shift = e.shiftKey; if (document.querySelector('dialog[open]') || !r.isConnected) return; const typing = /^(INPUT|SELECT|TEXTAREA)$/.test((document.activeElement || {}).tagName || ''), stop = () => { e.preventDefault(); e.stopImmediatePropagation(); };
      if (typing) { if (e.key === 'Escape' || e.key === 'Enter') { stop(); r.focus({preventScroll: true}); } return; } if (e.altKey || e.metaKey) return; if (e.ctrlKey) { if (e.code === 'KeyF') { stop(); this.search.focus(); this.search.select(); } return; }
      const o = this.over, v = o && o.v, digit = /^(?:Digit|Numpad)([1-9])$/.exec(e.code);
      if (e.key === 'Escape') { stop(); if (NEI.hand) { this.keepHand(); this.drawMid(); this.drawCarry(); } else if (this.recipe) { this.past = []; this.recipe = null; this.drawMid(); } else this.close(); } else if (e.key === 'Backspace') { stop(); if (this.recipe) this.back(); } else if (e.key === 'PageDown' || e.key === 'ArrowRight') { stop(); this.turn(1); } else if (e.key === 'PageUp' || e.key === 'ArrowLeft') { stop(); this.turn(-1); }
      else if (v && (e.code === 'KeyR' || e.code === 'KeyU')) { stop(); act(() => this.open(v.id, e.code === 'KeyU'))(); } else if (v && e.code === 'KeyA' && !v.id.startsWith('~')) { stop(); const id = blockName(v.id); NEI.marks = NEI.marks.includes(id) ? NEI.marks.filter((x) => x !== id) : [...NEI.marks, id].slice(-200); keepBag(); this.drawLeft(); }
      else if (v && digit && !v.id.startsWith('~')) { stop(); const n = +digit[1] - 1, s = this.bag(); if (o.where === 'slot') { const a = s[o.n], b = s[n]; if (o.n !== n) { this.put(n, a); this.put(o.n, b); } } else this.put(n, {id: v.id, n: NEI.opts.amount || stackOf(v.id)}); this.drawMid(); }
      else if (v && o.where === 'slot' && e.code === 'KeyQ') { stop(); const all = e.shiftKey ? v.n : 1; this.throwOut({...v, n: all}); this.put(o.n, {...v, n: v.n - all}); const n = o.n; this.drawMid(); this.overSlot(n); } else if (v && o.where === 'slot' && e.key === 'Delete') { stop(); this.put(o.n, null); this.drawMid(); }
      else if (v && o.where === 'slot' && e.code === 'KeyN') { stop(); act(async () => { const m = await editMore(v.id, v.more || ''); if (m !== null && this.same(this.bag()[o.n], v)) { this.put(o.n, {...v, more: m}); this.drawMid(); } r.focus({preventScroll: true}); })(); }
      else if (e.key === '/' ) { stop(); this.search.focus(); } else if (deedOf(e.code) === 'things') { stop(); if (!e.repeat) this.close(); } else e.stopPropagation();
    }, true);
  }
  overSlot(n) { const c = this.mid.querySelector(`[data-slot="${n}"]`); this.over = c ? c.nei : null; }
  carryTo(e) { const r = this.root.getBoundingClientRect(); this.carry.style.transform = `translate(${e.clientX - r.left - 16}px,${e.clientY - r.top - 16}px)`; }
  help() { return ask({title: t('nei_title'), ok: t('close'), only: true, wide: true, fields: h('div', {class: 'stack'}, h('table', {class: 'keys'}, [['R', 'nk_r'], ['U', 'nk_u'], ['A', 'nk_a'], ['1–9', 'nk_num'], ['Q, Shift+Q', 'nk_q'], ['N', 'nk_n'], ['Delete', 'nk_del'], ['Backspace', 'nk_back'], ['Ctrl+F, /', 'nk_find'], [t('nk_left'), 'nk_left_does'], [t('nk_right'), 'nk_right_does'], [t('nk_middle'), 'nk_middle_does'], ['Shift + ' + t('nk_left'), 'nk_shift'], [t('nk_wheel'), 'nk_wheel_does']].map(([k, x]) => h('tr', {}, h('th', {}, k), h('td', {}, t(x))))), h('p', {class: 'soft'}, t('nei_search_help')), h('p', {class: 'soft'}, t('nei_recipes_note')))}).then(() => this.root.focus({preventScroll: true})); }
  /** What is held goes back to the bag, nothing gets lost. */
  keepHand() { const H = NEI.hand; if (!H) return; NEI.hand = null; const left = this.add(H); if (left) this.throwOut({...H, n: left}); }
  close(back = true) {
    if (this.dead) return; this.keepHand(); this.dead = true; clearInterval(this.clock); this.look.disconnect(); for (const f of this.offs) f(); this.root.remove(); this.walk.box.classList.remove('has-nei'); sendBag(); this.walk.nei = null; if (back) { this.walk.drawBar(); this.walk.cv.focus({preventScroll: true}); }
  }
}
