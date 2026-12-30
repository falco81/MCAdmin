'use strict';
/* Things of the game: their pictures, the catalogue to choose from, and places in bags and chests. */

/* ---- facts and pictures ---- */
const libraries = {};
const libKey = () => { const s = srv(); return s ? s.id + '/' + s.version : ''; };
/** Everything about blocks, things and creatures of an instance and its mods. It is asked again after mods change. */
/** Shows how far the server is when the library is being made, which happens after an update and after a change of mods. */
async function watchLibrary(at, work) {
  let over = false, note = null; work.catch(() => {}).then(() => { over = true; if (note) note.remove(); });
  (async () => { await new Promise((ok) => setTimeout(ok, 1500)); while (!over) {
    const s = await api(`server/${at}/world/library?state=1`).catch(() => null); if (over) return;
    if (s && s.making) { if (!note) $('toasts').append(note = h('div', {class: 'toast', role: 'status'}, h('div'), h('div', {class: 'tick-wait'}, h('i')))); note.firstChild.textContent = t('library_making', num(s.part)); note.querySelector('i').style.width = s.part + '%'; }
    await new Promise((ok) => setTimeout(ok, 1000)); } })();
  return work;
}
function loadLibrary(again) {
  const k = libKey(), at = S.at; if (again) delete libraries[k];
  return libraries[k] || (libraries[k] = (async () => {
    const r = await watchLibrary(at, fetch(`api/server/${at}/world/library`)); if (!r.ok) throw new ApiError(errorText(await r.json().catch(() => ({error: 'network'}))));
    const l = await r.json(); l.byId = new Map(l.items.map((i) => [i.id, i])); l.owners = [...new Set(l.items.map((i) => i.id.split(':')[0]))];
    for (const i of l.items) i.find = plainText(i.n) + ' ' + i.id;
    libraries[k].now = l; libraries[k].time = Date.now(); return l;
  })().catch((e) => { delete libraries[k]; throw e; }));
}
const library = () => { const p = libraries[libKey()]; return (p && p.now) || null; };

const PIC = {pages: new Map(), waits: null, wake: new Set()}, TILE = 16, ROW = 64;
/** One page of the pictures of an instance, or null while it loads. */
function atlasPage(l, n) {
  const k = l.hash + '/' + n; let x = PIC.pages.get(k);
  if (!x) { PIC.pages.set(k, x = {ok: false}); x.img = new Image(); x.img.onload = () => { x.ok = true; wakePictures(); }; x.img.src = `api/atlas/${l.hash}/${n}`; }
  return x.ok ? x.img : null;
}
function wakePictures() { if (!PIC.waits) PIC.waits = requestAnimationFrame(() => { PIC.waits = null; for (const f of [...PIC.wake]) f(); }); }
/** Draws a picture of the library into a rectangle. False when there is none yet. */
function drawTile(ctx, n, x, y, w, hh = w) {
  const l = library(); if (!l || n < 0) return false; const img = atlasPage(l, Math.floor(n / (ROW * ROW))); if (!img) return false;
  const i = n % (ROW * ROW); ctx.drawImage(img, i % ROW * TILE, Math.floor(i / ROW) * TILE, TILE, TILE, x, y, w, hh); return true;
}
const hex = (n) => '#' + (n >>> 0).toString(16).padStart(6, '0').slice(-6);
function shade(c, k) { const n = parseInt(c.slice(1), 16), f = (v) => Math.max(0, Math.min(255, Math.round(v * k))); return `rgb(${f(n >> 16)},${f(n >> 8 & 255)},${f(n & 255)})`; }
let tinter = null;
/** A picture in a colour of the biome: grass and leaves are grey in the files. */
function drawTinted(ctx, n, x, y, w, hh, tint) {
  if (!tint) return drawTile(ctx, n, x, y, w, hh); if (!tinter) tinter = h('canvas', {width: TILE, height: TILE}).getContext('2d');
  tinter.globalCompositeOperation = 'source-over'; tinter.clearRect(0, 0, TILE, TILE); if (!drawTile(tinter, n, 0, 0, TILE)) return false;
  tinter.globalCompositeOperation = 'multiply'; tinter.fillStyle = tint; tinter.fillRect(0, 0, TILE, TILE); tinter.globalCompositeOperation = 'destination-in'; drawTile(tinter, n, 0, 0, TILE); ctx.drawImage(tinter.canvas, 0, 0, TILE, TILE, x, y, w, hh); return true;
}
/** Draws a thing into a square. Blocks are seen from a corner as in the game. */
function drawItem(ctx, id, x, y, size) {
  const l = library(), i = l && l.byId.get(id); if (!i) return;
  if (i.p >= 0) { const img = atlasPage(l, 'i' + Math.floor(i.p / 4096)), n = i.p % 4096; if (img) { ctx.imageSmoothingEnabled = size < 32; ctx.imageSmoothingQuality = 'high'; ctx.drawImage(img, n % 64 * 32, Math.floor(n / 64) * 32, 32, 32, x, y, size, size); } return; }
  ctx.imageSmoothingEnabled = false;
  const b = i.b && l.blocks[id];
  if (b && b.k !== 1 && !(i.t >= 0 && b.k === 2 && !b.b)) {
    const box = b.b || [0, 0, 0, 16, 16, 16], u = size / 36, cx = x + size / 2, tint = b.i ? {grass: '#79b84c', leaves: '#59a030', water: '#3f76e4'}[b.i] : '';
    const at = (a, c, d) => [cx + (a - d) * u, y + size * 0.97 - c * u * 1.08 - (32 - a - d) * u * 0.5];
    const face = (o, p, q, tile, colour, dark, tint_, [w, d]) => {
      ctx.save(); ctx.transform((p[0] - o[0]) / w, (p[1] - o[1]) / w, (q[0] - o[0]) / d, (q[1] - o[1]) / d, o[0], o[1]);
      if (!drawTinted(ctx, tile, 0, 0, w, d, tint_)) { ctx.fillStyle = colour || '#888888'; ctx.fillRect(0, 0, w, d); } else if (dark) { ctx.globalCompositeOperation = 'source-atop'; }
      ctx.restore(); if (dark) { ctx.save(); ctx.globalAlpha = dark; ctx.fillStyle = '#000'; ctx.beginPath(); ctx.moveTo(...o); ctx.lineTo(...p); ctx.lineTo(p[0] + q[0] - o[0], p[1] + q[1] - o[1]); ctx.lineTo(...q); ctx.fill(); ctx.restore(); }
    };
    const [x0, y0, z0, x1, y1, z1] = box, side = /grass_block$/.test(id) ? '' : tint;
    face(at(x0, y1, z0), at(x1, y1, z0), at(x0, y1, z1), b.t[0], b.c, 0, tint, [x1 - x0, z1 - z0]);
    face(at(x0, y1, z1), at(x1, y1, z1), at(x0, y0, z1), b.t[1], b.s || b.c, 0.2, side, [x1 - x0, y1 - y0]);
    face(at(x1, y1, z1), at(x1, y1, z0), at(x1, y0, z1), b.t[1], b.s || b.c, 0.42, side, [z1 - z0, y1 - y0]); return;
  }
  const t = i.t >= 0 ? i.t : b ? b.t[1] : -1; if (drawTinted(ctx, t, x, y, size, size, b && b.i === 'leaves' ? '#59a030' : b && b.i === 'grass' ? '#79b84c' : '')) return;
  let n = 7; for (const c of id) n = (n * 31 + c.charCodeAt(0)) >>> 0; const p = size / 10; ctx.fillStyle = `hsl(${n % 360} 35% 45%)`; ctx.beginPath(); ctx.roundRect(x + p, y + p, 8 * p, 8 * p, 1.5 * p); ctx.fill();
  ctx.fillStyle = '#fff'; ctx.font = `700 ${5 * p}px "Segoe UI",system-ui,sans-serif`; ctx.textAlign = 'center'; ctx.textBaseline = 'middle'; ctx.fillText((i.n[0] || '?').toUpperCase(), x + size / 2, y + size * 0.53);
}
/** A thing as an element of the page, drawn again when its picture arrives. */
function itemPicture(id, size = 32) {
  const k = Math.ceil(devicePixelRatio || 1), cv = h('canvas', {class: 'pic', width: size * k, height: size * k, 'aria-hidden': 'true', style: {width: size + 'px', height: size + 'px'}}), ctx = cv.getContext('2d');
  const paint = () => { ctx.setTransform(1, 0, 0, 1, 0, 0); ctx.clearRect(0, 0, cv.width, cv.height); drawItem(ctx, id, 0, 0, size * k); };
  paint(); let seen = false;
  const wake = () => { if (cv.isConnected) { seen = true; paint(); } else if (seen) PIC.wake.delete(wake); };
  PIC.wake.add(wake); setTimeout(() => { if (!cv.isConnected) PIC.wake.delete(wake); }, 4000);
  return cv;
}

/* ---- what a thing is ---- */
const itemById = (id) => { const l = library(); return l && l.byId.get(id); };
const tidy = (id) => { const n = (id || '').split(':').pop().split('/').pop().replaceAll('_', ' '); return n.charAt(0).toUpperCase() + n.slice(1); };
const itemTitle = (id, name) => name || (itemById(id) || {n: tidy(id)}).n;
function itemCard(v) {
  const i = itemById(v.id); return h('div', {class: 'item-card'}, h('b', {}, itemTitle(v.id, v.name), v.n > 1 ? ` (${num(v.n)})` : ''), v.name && i ? h('div', {}, i.n) : null, enchantsOf(v.more).map((x) => h('div', {class: 'says'}, x)), h('div', {class: 'soft'}, v.id), v.more ? h('div', {class: 'soft more-data'}, v.more.length > 220 ? v.more.slice(0, 220) + '…' : v.more) : null);
}
/** Enchantments written in the special data of a thing. */
function enchantsOf(more) {
  if (!more) return []; const out = [], add = (id, n) => out.push(tidy(id) + ' ' + n);
  for (const m of more.matchAll(/id:"([a-z0-9_:./-]+)",lvl:(\d+)s?|lvl:(\d+)s?,id:"([a-z0-9_:./-]+)"/g)) add(m[1] || m[4], m[2] || m[3]);
  const c = /enchantments=\{(?:levels:\{)?([^}]*)\}/.exec(more); if (c) for (const m of c[1].matchAll(/"?([a-z0-9_.-]+:[a-z0-9_./-]+)"?:(\d+)/g)) add(m[1], m[2]);
  return [...new Set(out)].slice(0, 12);
}

let card = null;
const hideCard = () => { if (card) card.remove(); card = null; };
/** Shows what a thing is beside the pointer. */
function withCard(e, get) {
  const show = (ev) => {
    if (ev.pointerType === 'touch') return; hideCard(); const x = get(); if (!x) return;
    card = h('div', {class: 'hover-card'}, x); (e.closest('dialog') || document.body).append(card); move(ev);
  };
  const move = (ev) => { if (!card) return; const w = card.offsetWidth, hh = card.offsetHeight; card.style.left = (ev.clientX + 18 + w > innerWidth ? Math.max(4, ev.clientX - w - 12) : ev.clientX + 18) + 'px'; card.style.top = Math.max(4, Math.min(ev.clientY + 14, innerHeight - hh - 4)) + 'px'; };
  e.addEventListener('pointerenter', show); e.addEventListener('pointermove', move); e.addEventListener('pointerleave', hideCard); e.addEventListener('pointerdown', hideCard);
  return e;
}
/** One place for a thing. `v` is {id, n, name, more} or nothing. */
function slot(v, open, more_) {
  const b = h('button', {type: 'button', class: 'slot' + (v ? '' : ' none') + (v && v.more ? ' special' : ''), 'aria-label': v ? itemTitle(v.id, v.name) + (v.n > 1 ? ' × ' + num(v.n) : '') : t('empty_place'), onclick: open, disabled: !open && !v, ...more_},
    v ? itemPicture(v.id, 34) : null, v && v.n > 1 ? h('span', {class: 'n'}, num(v.n)) : null);
  return v ? withCard(b, () => itemCard(v)) : b;
}

/* ---- the catalogue ---- */
const isBlock = (i) => !!i.b;
const wordIn = (re) => (i) => re.test(i.id);
const ITEM_KINDS = {
  all: () => true, blocks: isBlock, tools: wordIn(/_(pickaxe|axe|shovel|hoe|hammer|excavator|wrench|paxel|drill)$|:(shears|fishing_rod|flint_and_steel|compass|clock|spyglass|brush|lead|name_tag|bucket|water_bucket|lava_bucket|ender_pearl)$/),
  weapons: wordIn(/_(sword|bow|crossbow|spear|dagger|katana|staff|wand)$|:(bow|crossbow|trident|mace|shield|arrow|spectral_arrow|tipped_arrow|tnt|firework_rocket)$/), armor: wordIn(/_(helmet|chestplate|leggings|boots|horse_armor|cap|tunic|pants)$|:(elytra|turtle_helmet|totem_of_undying)$/),
  food: wordIn(/(apple|bread|cooked_|beef|porkchop|mutton|chicken$|rabbit$|cod$|salmon$|carrot$|potato$|melon_slice|cookie|cake|pie$|stew$|soup$|berries|honey_bottle|potion$|milk|sandwich|juice|kelp$|beetroot$|chorus_fruit)/),
  redstone: wordIn(/(redstone|repeater|comparator|piston|observer|hopper|dispenser|dropper|lever|_button$|_pressure_plate$|rail$|minecart|tripwire|target$|note_block|lamp$|daylight_detector|sculk_sensor|crafter$|lightning_rod)/),
  materials: wordIn(/(ingot|nugget|_dust$|gem$|raw_|diamond$|emerald$|lapis_lazuli|coal$|stick$|string$|leather$|_dye$|plate$|gear$|wire$|shard$|crystal$|scrap$|quartz$|slime_ball|gunpowder|blaze_|bone|feather$|flint$|paper$|book$)/),
  spawners: wordIn(/_spawn_egg$/)
};
const recent = () => { try { return (JSON.parse(localStorage.getItem('recent-things')) || []).filter((x) => typeof x === 'string'); } catch (e) { return []; } };
const remember = (id) => { try { localStorage.setItem('recent-things', JSON.stringify([id, ...recent().filter((x) => x !== id)].slice(0, 24))); } catch (e) { /* optional */ } };
/** Names of mods for the filter: the game itself comes first. */
const ownerSelect = (l, value, change) => choose(value, [['', t('all_mods')], ...l.owners.slice().sort((a, b) => (b === 'minecraft') - (a === 'minecraft') || a.localeCompare(b)).map((o) => [o, o])], change, {'aria-label': t('mod')});
/** The catalogue as an element. `pick` is told about every choice. */
function catalogueGrid({kinds = Object.keys(ITEM_KINDS), kind = kinds[0], value = '', pick, sure: done}) {
  const l = library(), CELL = 54; let shown = [], chosen = value, now = kind, owner = '';
  const search = h('input', {type: 'search', placeholder: t('find_name'), 'aria-label': t('find_name'), autocomplete: 'off', oninput: () => fill(), onkeydown: (e) => { if (e.key === 'Enter' && shown[0]) { e.preventDefault(); take(shown.find((i) => i.id === chosen) || shown[0]); } if (e.key === 'ArrowDown') { e.preventDefault(); const b = box.querySelector('.slot'); if (b) b.focus(); } }});
  const chips = h('div', {class: 'chips'}), space = h('div', {class: 'space'}), box = h('div', {class: 'catalogue', onscroll: () => paint()}, space), count = h('span', {class: 'soft hint'});
  const take = (i) => { chosen = i.id; pick(i); paint(true); };
  let drawn = '';
  const paint = (force) => {
    const cols = Math.max(1, Math.floor((box.clientWidth - 4) / CELL)), from = Math.max(0, Math.floor(box.scrollTop / CELL) - 2), rows = Math.ceil((box.clientHeight || 400) / CELL) + 4, key = [cols, from, rows].join();
    if (!force && key === drawn) return; drawn = key;
    space.style.height = Math.ceil(shown.length / cols) * CELL + 'px';
    space.replaceChildren(...shown.slice(from * cols, (from + rows) * cols).map((i, n) => {
      const at = from * cols + n, b = slot({id: i.id, n: 1}, () => take(i), {'aria-pressed': String(i.id === chosen), ondblclick: () => { if (done) done(); }});
      Object.assign(b.style, {position: 'absolute', left: at % cols * CELL + 'px', top: Math.floor(at / cols) * CELL + 'px'});
      b.addEventListener('keydown', (e) => { const d = {ArrowLeft: -1, ArrowRight: 1, ArrowUp: -cols, ArrowDown: cols}[e.key]; if (!d || !shown[at + d]) return; e.preventDefault(); take(shown[at + d]); const r = Math.floor((at + d) / cols) * CELL; if (r < box.scrollTop) box.scrollTop = r; else if (r + CELL > box.scrollTop + box.clientHeight) box.scrollTop = r + CELL - box.clientHeight; paint(true); const x = space.querySelector('[aria-pressed=true]'); if (x) x.focus({preventScroll: true}); });
      return b;
    }));
  };
  const fill = (keep) => {
    const q = plainText(search.value.trim()).split(/\s+/).filter(Boolean), last = recent();
    chips.replaceChildren(...[...(last.length ? ['recent'] : []), ...kinds].map((k) => h('button', {type: 'button', class: 'chip', 'aria-pressed': String(k === now), onclick: () => { now = k; fill(); }}, t('ik_' + k))));
    shown = now === 'recent' ? last.map((id) => l.byId.get(id)).filter((i) => i && kinds.some((k) => ITEM_KINDS[k](i, l))) : l.items.filter((i) => ITEM_KINDS[now](i, l)); if (owner) shown = shown.filter((i) => i.id.startsWith(owner + ':'));
    if (q.length) { shown = shown.filter((i) => q.every((w) => i.find.includes(w))); const s = q.join(' '); shown.sort((a, b) => b.find.startsWith(s) - a.find.startsWith(s) || a.n.length - b.n.length); }
    count.textContent = t('things_found', num(shown.length));
    if (!keep) box.scrollTop = 0; paint(true);
  };
  new ResizeObserver(() => { if (box.isConnected) paint(); }).observe(box);
  fill(); setTimeout(() => { const n = shown.findIndex((i) => i.id === chosen), cols = Math.max(1, Math.floor((box.clientWidth - 4) / CELL)); if (n > 0) box.scrollTop = Math.max(0, Math.floor(n / cols) * CELL - CELL); paint(true); }, 30);
  return {node: h('div', {class: 'stack tight browse'}, h('div', {class: 'row nowrap'}, search, l.owners.length > 1 ? ownerSelect(l, '', (v) => { owner = v; fill(); }) : null), chips, box, count), search, empty: () => shown.length === 0};
}
/** Asks for a thing. Returns {id, n, more}, nothing when it was given up, or {id: ''} for an emptied place. */
async function pickItem({title, help, ok, value, kinds, stack = true, empty, problem, most = 64}) {
  await loadLibrary();
  const v = {id: '', n: 1, more: '', ...value}, side = h('div', {class: 'chosen'}); let form = null, cleared = false;
  const draw = () => {
    const i = itemById(v.id);
    if (!v.id) { side.replaceChildren(h('div', {class: 'empty'}, t('choose_thing'))); return; }
    const amount = h('input', {type: 'number', min: '1', max: String(most), required: true, value: String(v.n), 'aria-label': t('amount'), oninput: (e) => { v.n = +e.target.value; }}), set = (n) => () => { v.n = n; amount.value = String(n); };
    const data = h('textarea', {rows: '3', class: 'more-text', maxlength: '20000', spellcheck: 'false', placeholder: modernThings() ? '[enchantments={sharpness:5}]' : '{Enchantments:[{id:"minecraft:sharpness",lvl:5s}]}', oninput: (e) => { v.more = e.target.value.trim(); }}, v.more || '');
    side.replaceChildren(h('div', {class: 'chosen-pic'}, itemPicture(v.id, 96)), itemCard({id: v.id, n: 1}),
      ...(stack ? [field(t('amount'), h('div', {class: 'row nowrap'}, amount, button('1', set(1), 'small'), button('16', set(16), 'small'), button('64', set(64), 'small'))), h('details', {class: 'more-fields', open: !!v.more}, h('summary', {}, t('special_data')), h('p', {class: 'soft hint'}, t('special_data_help')), data, h('div', {class: 'row'}, button([icon('settings'), h('span', {}, t('nbt_editor'))], act(async () => { const m = await editMore(v.id, v.more); if (m !== null) { v.more = m; draw(); } }), 'small go with-icon')))] : []),
      ...(empty ? [h('div', {}, button(t('make_empty'), () => { cleared = true; form.closest('form').requestSubmit(); }, 'bad small'))] : [])); if (!i) side.append(h('div', {class: 'soft hint'}, t('thing_unknown')));
  };
  const c = catalogueGrid({kinds, value: v.id, pick: (i) => { if (i.id !== v.id) v.more = ''; v.id = i.id; draw(); }, sure: () => form.closest('form').requestSubmit()});
  draw(); form = h('div', {class: 'picker'}, c.node, side);
  const r = await ask({title, help, ok: ok || t('choose'), wide: true, huge: true, wrong: problem, first: 'input[type=search]', check: () => (cleared || v.id ? '' : t('choose_thing')), fields: form});
  hideCard(); if (!r) return null;
  if (cleared) return {id: '', n: 0, more: ''};
  remember(v.id); return v;
}
/** Things have their special data written in another way since 1.20.5. */
const modernThings = () => { const s = srv(); return !!s && cmpVersion(s.mc || '0', '1.20.5') >= 0; };

/* ---- giving, bags and chests ---- */
async function giveItem(p) {
  for (let value = null, problem = '';;) {
    const v = await pickItem({title: t('give_title', p.name), help: t('give_help'), ok: t('give'), value, problem, most: 6400}); if (!v) return;
    try { await doAction('give', {...who(p), thing: v.id, number: v.n, more: v.more}, null); toast(t('given_what', p.name, itemTitle(v.id), num(v.n))); return; } catch (e) { if (!(e instanceof ApiError)) throw e; value = v; problem = e.message; }
  }
}
/** Places for things with moving, changing and emptying. `set(slot, thing)` tells the game. */
function placesGrid({cells, cols, set, hit, reload}) {
  const state = {busy: false}; let dragged = null; const grid = h('div', {class: 'slots', style: {'--cols': cols}});
  const work = (fn) => async () => { if (state.busy) return; state.busy = true; try { await fn(); } catch (e) { report(e); } finally { state.busy = false; await reload().catch(report); } };
  const change = (c) => work(async () => { const o = c.v, v = await pickItem({title: t(o ? 'place_change' : 'place_fill'), ok: t(o ? 'save' : 'place_put'), value: o ? {id: o.id, n: o.n, more: o.more || ''} : null, empty: !!o, most: 99}); if (v) await set(c.slot, v.id ? v : null); })();
  const move = (a, b) => work(async () => { const p = a.v, q = b.v; if (a.slot === b.slot || !p) return; if (q && q.id === p.id && (p.more || '') === (q.more || '') && q.n < 64) { const n = Math.min(64 - q.n, p.n); await set(b.slot, {...q, n: q.n + n}); await set(a.slot, p.n > n ? {...p, n: p.n - n} : null); } else { await set(b.slot, p); await set(a.slot, q || null); } })();
  grid.replaceChildren(...cells.map((c) => slot(c.v, set && (() => change(c)), {...(hit && hit(c.v) ? {'data-hit': '1'} : {}), title: c.title || null, draggable: !!c.v && !!set, ondragstart: (e) => { hideCard(); dragged = placesGrid.from = c; e.dataTransfer.setData('text/plain', String(c.slot)); e.dataTransfer.effectAllowed = 'move'; }, ondragover: (e) => { if (placesGrid.from) { e.preventDefault(); e.currentTarget.classList.add('over'); } }, ondragleave: (e) => e.currentTarget.classList.remove('over'), ondrop: (e) => { e.preventDefault(); e.currentTarget.classList.remove('over'); const a = placesGrid.from; placesGrid.from = null; if (a) move(a, c); }, ondragend: () => { placesGrid.from = null; },
    oncontextmenu: set ? contextMenu(() => (c.v ? [itemTitle(c.v.id, c.v.name), [t('place_change'), () => change(c)], [t('nbt_of_thing') + '…', work(async () => { const m = await editMore(c.v.id, c.v.more || ''); if (m !== null && m !== (c.v.more || '')) await set(c.slot, {...c.v, more: m}); })], [t('place_full'), work(() => set(c.slot, {...c.v, n: 64}))], [t('place_copy'), work(async () => { const free = cells.find((z) => !z.v); if (!free) throw new ApiError(t('chest_full')); await set(free.slot, c.v); })], null, [t('make_empty'), work(() => set(c.slot, null)), 'bad']] : [[t('place_fill'), () => change(c)]])) : null})));
  return {grid, state, work, change, dragging: () => dragged};
}
/** Everything a player has. It can be changed, the player sees it at once. */
async function showInventory(p) {
  await loadLibrary();
  const box = h('div', {class: 'stack'}); let last = '', grids = [];
  const set = (slot_, v) => doAction('inventoryset', {...who(p), value: slot_, thing: v ? v.id : '', number: v ? v.n : 0, more: v ? v.more || '' : ''}, null);
  const load = async (force) => {
    if (grids.some((g) => g.state.busy) && !force) return; const d = await sapi(`world/inventory?id=${p.id}&name=${encodeURIComponent(p.name)}`), text = JSON.stringify(d); if (text === last) return; last = text;
    const at = new Map(d.items.map((i) => [i.slot, i])), cell = (n, title) => ({slot: n, v: at.get(n) || null, title}), some = (a, n) => Array.from({length: n}, (_, i) => cell(a + i)), ender = new Map(d.ender.map((i) => [i.slot, i]));
    const part = (title, cells, cols) => { const g = placesGrid({cells, cols, set, reload: () => load(true)}); grids.push(g); return h('div', {class: 'field'}, h('b', {}, title), g.grid); }; grids = [];
    const extra = d.items.filter((i) => !(i.slot >= 0 && i.slot < 36 || i.slot >= 100 && i.slot < 104 || i.slot === 150));
    box.replaceChildren(h('div', {class: 'row', style: {gap: '26px', alignItems: 'start'}}, part(t('inv_armor'), [cell(103, t('slot_head')), cell(102, t('slot_chest')), cell(101, t('slot_legs')), cell(100, t('slot_feet'))], 4), part(t('inv_offhand'), [cell(150)], 1)), part(t('inv_inventory'), some(9, 27), 9), part(t('inv_hotbar'), some(0, 9), 9), part(t('inv_ender'), Array.from({length: 27}, (_, i) => ({slot: 200 + i, v: ender.get(i) || null})), 9), ...(extra.length ? [h('div', {class: 'field'}, h('b', {}, t('inv_other')), h('div', {class: 'slots loose'}, extra.map((x) => slot(x, null))))] : []));
  };
  await load(); const timer = setInterval(() => load().catch(() => {}), 2500);
  const r = await ask({title: t('inventory_title', p.name), help: t('inventory_help'), ok: t('give_more'), wide: true, first: '.slot', fields: box}); clearInterval(timer); hideCard();
  if (r) await giveItem(p);
}
/** The contents of a chest or of another block that keeps things. Players see every change at once. */
async function openChest(x, h_, y, dim) {
  await loadLibrary();
  let c = null, last = '', g = null; const place = h('div'), note = h('div', {class: 'soft hint', role: 'status'}), q = `x=${x}&h=${h_}&y=${y}&dim=${encodeURIComponent(dim)}`;
  const set = (n, v) => sapi('world/edit', {action: 'chestset', dim, x, h: h_, y, slot: n, id: v ? v.id : '', n: v ? v.n : 0, more: v ? v.more || '' : ''});
  const load = async () => { c = await sapi('world/chest?' + q); const text = JSON.stringify(c); if (text !== last) { last = text; draw(); } };
  const cells = () => { const at = new Map(c.items.map((i) => [i.slot, i])); return Array.from({length: c.size}, (_, n) => ({slot: n, v: at.get(n) || null})); };
  const draw = () => { g = placesGrid({cells: cells(), cols: c.size === 5 ? 5 : c.size <= 4 ? c.size : 9, set, hit: isFound, reload: load}); place.replaceChildren(g.grid); note.textContent = c.loot ? t('chest_loot', c.loot) : c.vanilla ? t('chest_hint') : t('chest_mod'); };
  await load(); const timer = setInterval(() => { if (!g.state.busy) load().catch(() => {}); }, 2000);
  const clear = button(t('chest_clear'), () => g.work(async () => { if (await sure(t('chest_clear'), t('chest_clear_help'), t('chest_clear'))) for (const i of c.items) await set(i.slot, null); })(), 'bad small');
  const add = button(t('gift_add'), () => { const f = cells().find((z) => !z.v); if (!f) toast(t('chest_full'), true); else g.change(f); }, 'small');
  await ask({title: (c.name || itemTitle(c.id)) + ` · ${x} ${h_} ${y}`, ok: t('close'), only: true, wide: true, first: '.slot', fields: h('div', {class: 'stack', style: {gap: '14px'}}, h('div', {class: 'row'}, h('span', {class: 'soft grow'}, dimName(dim)), button(t('nbt_all'), act(() => openBlockData(x, h_, y, dim, c.id)), 'small'), add, clear), place, note)});
  clearInterval(timer); hideCard();
}
/** A reminder that pictures of the game itself are missing. */
function picturesNote() {
  const l = library(); if (!l || l.vanilla) return null;
  return h('div', {class: 'note row space'}, h('span', {class: 'grow'}, t('pictures_missing')), button(t('pictures_go'), () => go('updates'), 'small go', {'data-focus': 'takepics'}));
}
