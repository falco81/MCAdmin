'use strict';
/* The live view of the world and its editor. The server sends only compressed chunks and places of players and
 * creatures, everything is unpacked and drawn here. The walk in the first person is in walk.js. */

const L = {of: '', page: null, x: 0, y: 0, z: 0, dim: OVERWORLD, land: null, pen: null, cut: null, walk: false, goal: null, follow: '', names: true, light: true, grid: false, mini: true, chat: true, chests: true, dimmed: true, finder: false, miniZ: 1, tool: 'hand', shape: 'brush', size: 1, item: 'minecraft:stone', state: '', where: 'on', liquid: 'water', paint: 'red', wire: 'redstone_wire', copy: null, low: 0, high: 0};
function watchAt(x, y, follow, dim, h_) { L.goal = [x, y, dim || OVERWORLD, h_]; L.follow = follow || ''; if (panelCovers()) closePanel(); if ((S.view === 'live' || S.over) && L.page) L.page.goal(); else go('live'); }
function stopFollow() { L.follow = ''; if (L.page) L.page.live(true); refreshView(); }
/** Builds the live view when there is none for this server yet. It stays alive behind the panel and other pages. */
function drawLive() {
  const box = $('live'), g = game(), key = [S.at, !!g, g && g.name, LANG, L.walk, L.dim].join(); if (box.hidden && !box.firstChild) return;
  if (box.dataset.key === key && box.firstChild) { if (L.page) L.page.live(); return; }
  if (L.destroy) { L.destroy(); L.destroy = null; } if (!srv()) return;
  box.dataset.key = key; let page; try { page = livePage(); } catch (e) { console.error(e); page = [h('div', {class: 'note bad'}, t('page_failed') + ' ' + e.message)]; }
  box.replaceChildren(...page.filter(Boolean)); if (S.over) sizePanel();
}
function dropLand() { if (L.land) L.land.close(); L.land = L.pen = null; }
function reloadLive() { const b = $('live'); b.dataset.key = ''; dropLand(); drawLive(); }
const keepLook = () => { try { localStorage.setItem('live', JSON.stringify(Object.fromEntries(['names', 'light', 'grid', 'mini', 'chat', 'chests', 'dimmed'].map((k) => [k, L[k]])))); } catch (e) { /* optional */ } };
try { const was = JSON.parse(localStorage.getItem('live') || '{}'); for (const k of ['names', 'light', 'grid', 'mini', 'chat', 'dimmed']) if (typeof was[k] === 'boolean') L[k] = was[k]; } catch (e) { /* the usual look */ }
/** The chunks and the pen of the dimension that is watched. */
function useLand() {
  if (!L.land || L.land.server !== S.at || L.land.dim !== L.dim) { dropLand(); L.land = new Land(S.at, L.dim); L.pen = new Pen(L.land); } return L.land;
}

/* ---- the world from above ---- */
const COLOURS = {white: '#e9ecec', light_gray: '#8e8e86', gray: '#3e4447', black: '#141519', brown: '#724728', red: '#a12722', orange: '#f07613', yellow: '#f8c627', lime: '#70b919', green: '#546d1b', cyan: '#158991', light_blue: '#3aafd9', blue: '#35399d', purple: '#792aac', magenta: '#bd44b3', pink: '#ed8dac'};
const COLOURED = new RegExp('^([a-z0-9_.-]+:)(' + Object.keys(COLOURS).sort((a, b) => b.length - a.length).join('|') + ')_(.+)$');
/** The same block in another colour, or nothing when it has none. */
function recoloured(state, colour) {
  const name = blockName(state), p = propsOf(state), l = library(), plain = {'minecraft:terracotta': 'terracotta', 'minecraft:glass': 'stained_glass', 'minecraft:glass_pane': 'stained_glass_pane', 'minecraft:shulker_box': 'shulker_box', 'minecraft:candle': 'candle'}[name], m = COLOURED.exec(name);
  const to = m ? m[1] + colour + '_' + m[3] : plain ? 'minecraft:' + colour + '_' + plain : ''; return to && (!l || l.blocks[to] || !l.vanilla) ? withProps(to, p) : '';
}
const DARKEST = 0.24; // an administrator has to see something at night and underground too
const daylight = (g) => { if (!g) return 1; const v = (g.time % 24000), up = v < 12000 ? 1 : v < 13800 ? 1 - (v - 12000) / 1800 : v < 22200 ? 0 : (v - 22200) / 1800; return 0.16 + 0.84 * Math.max(0, Math.min(1, up)); };
/** Paints one chunk as it is seen from above, at or under the height of the cut. */
function pieceImage(land, c, px, cut) {
  const cv = c.cv && c.cv.width === 16 * px ? c.cv : h('canvas', {width: 16 * px, height: 16 * px}), ctx = cv.getContext('2d'), tops = c.tops || (c.tops = new Int16Array(256)); c.cv = cv; let waits = false;
  ctx.setTransform(1, 0, 0, 1, 0, 0); ctx.clearRect(0, 0, 16 * px, 16 * px); ctx.imageSmoothingEnabled = false; const X = c.cx * 16, Z = c.cz * 16, l = library();
  const high = (x, z) => { const v = land.column(x, z, cut); return v ? (v.over.length ? v.over[0][0] : v.y) : null; };
  const paint = (k, sx, sz, alpha) => {
    let done = false; const parts = k.parts || (k.plant ? [[1, 0, 1, 15, 16, 15]] : null); ctx.globalAlpha = alpha;
    if (px > 4) {
      const n = k.plant ? k.tiles[1] : k.axis === 'x' || k.axis === 'z' ? k.tiles[1] : k.tiles[0];
      if (parts && !k.plant) { done = n >= 0; for (const b of parts) { ctx.save(); ctx.beginPath(); ctx.rect(sx + b[0] * px / 16, sz + b[2] * px / 16, Math.max(1, (b[3] - b[0]) * px / 16), Math.max(1, (b[5] - b[2]) * px / 16)); ctx.clip(); if (done) done = drawTinted(ctx, n, sx, sz, px, px, k.tint); ctx.restore(); } } else done = n >= 0 && drawTinted(ctx, n, sx, sz, px, px, k.tint);
      if (!done && n >= 0 && l) waits = true;
    }
    if (!done) { ctx.fillStyle = k.colour; if (k.plant) ctx.fillRect(sx + px * 0.3, sz + px * 0.3, px * 0.4, px * 0.4); else for (const b of k.parts || [[0, 0, 0, 16, 16, 16]]) ctx.fillRect(sx + b[0] * px / 16, sz + b[2] * px / 16, (b[3] - b[0]) * px / 16, (b[5] - b[2]) * px / 16); }
    ctx.globalAlpha = 1;
  };
  for (let z = 0; z < 16; z++) for (let x = 0; x < 16; x++) {
    const v = land.column(X + x, Z + z, cut), sx = x * px, sz = z * px; if (!v) continue; const first = v.over.length ? v.over[0][0] : v.y; tops[z * 16 + x] = first;
    if (v.id) paint(lookOf(v.id), sx, sz, 1); else { ctx.fillStyle = '#05070c'; ctx.fillRect(sx, sz, px, px); }
    let wet = 0, wetTop = 0; for (const [y, id] of v.over) { const k = lookOf(id); if (k.liquid === 1) { if (!wet) wetTop = y; wet++; } }
    for (let i = v.over.length - 1; i >= 0; i--) {
      const [y, id] = v.over[i], k = lookOf(id);
      if (k.liquid === 2) paint(k, sx, sz, 1); else if (k.liquid === 1) { if (y === wetTop) { ctx.fillStyle = '#2b5fc4'; ctx.globalAlpha = Math.min(0.86, 0.42 + wet * 0.05); ctx.fillRect(sx, sz, px, px); if (px > 4) { ctx.globalAlpha = 0.35; drawTinted(ctx, k.tiles[0], sx, sz, px, px, TINTS.water); } ctx.globalAlpha = 1; } } else paint(k, sx, sz, 1);
    }
    let dark = 0; if (cut !== null) dark = Math.min(0.72, Math.max(0, cut - first) * 0.07);
    const n = high(X + x, Z + z - 1), w = high(X + x - 1, Z + z), d = (n === null ? 0 : first - n) + (w === null ? 0 : first - w);
    if (d < 0) dark = Math.min(0.8, dark + 0.1 + Math.min(0.2, -d * 0.02)); if (dark) { ctx.fillStyle = `rgb(0 0 0/${dark})`; ctx.fillRect(sx, sz, px, px); }
    if (d > 0) { ctx.fillStyle = `rgb(255 255 255/${0.07 + Math.min(0.07, d * 0.01)})`; ctx.fillRect(sx, sz, px, px); }
    if (px > 4) { ctx.fillStyle = 'rgb(0 0 0/.4)'; if (n !== null && n > first) ctx.fillRect(sx, sz, px, Math.max(1, px / 10)); if (w !== null && w > first) ctx.fillRect(sx, sz, Math.max(1, px / 10), px); }
  }
  c.dirty = false; c.waits = waits; c.px = px; c.cut = cut; c.shine = null;
}
/** A small picture of the light on a chunk, laid over it. */
function lightImage(land, c, day) {
  const cv = c.shineCv || (c.shineCv = h('canvas', {width: 16, height: 16})), ctx = cv.getContext('2d'), img = ctx.createImageData(16, 16), d = img.data;
  for (let z = 0; z < 16; z++) for (let x = 0; x < 16; x++) {
    const y = c.tops[z * 16 + x] + 1, a = Math.max(DARKEST, day * land.sky(c.cx * 16 + x, y, c.cz * 16 + z) / 15), b = (land.lamp(c.cx * 16 + x, y, c.cz * 16 + z) / 15) ** 1.2, i = (z * 16 + x) * 4;
    d[i] = 255 * Math.min(1, Math.max(a, b)); d[i + 1] = 255 * Math.min(1, Math.max(a, b * 0.92)); d[i + 2] = 255 * Math.min(1, Math.max(Math.min(1, a * (day < 0.6 ? 1.25 : 1)), b * 0.72)); d[i + 3] = 255;
  }
  ctx.putImageData(img, 0, 0); c.shine = day;
}
const nameColour = (n) => { let v = 7; for (const c of n) v = (v * 31 + c.charCodeAt(0)) >>> 0; return `hsl(${v % 360} 75% 62%)`; };
const FRIENDLY = /villager|wolf|cat|horse|parrot|golem|allay|trader|cow|pig(?!lin)|sheep|chicken|rabbit|fox|bee|donkey|llama|goat|camel/i;

const KEYS_HELP = [['Alt + Q', 'pn_title'], ['F', 'find_thing'], ['N', 'next_found'], ['G', 'go_to'], ['T', 'chat'], ['M', 'minimap'], ['L', 'light_as_game'], ['V', 'walk_start'], ['I', 'nbt_all'], ['H', 'ticks'], ['C', 'tk_why'], ['Q, E', 'key_cut'], ['1 – 8', 'editor'], ['W A S D', 'key_move'], ['+ −', 'key_zoom'], ['Ctrl + Z, Ctrl + Y', 'key_undo'], ['Esc', 'key_esc']];

/* ---- the page ---- */
const STORES = /chest|barrel|shulker|crate|drawer|cabinet|cupboard|vault|backpack|locker|storage_box|safe/;
const TOOLS = {hand: 'M8 11V6a1.500 1.500 0 0 1 3 0v4V4.500a1.500 1.500 0 0 1 3 0V10V6a1.500 1.500 0 0 1 3 0v8c0 4-2 6-5.500 6S7 18 5 14.500l-1.200-2.200c-.6-1.300 1-2.300 2-1.200z', block: 'M4 7l8-4 8 4v10l-8 4-8-4zM4 7l8 4 8-4M12 11v10', put: 'M7 3h10v9H7zM6 12h12v4H6zM7 16v5M17 16v5', erase: 'M4 15 13 6l6 6-8 8H8zM9 10l6 6', pick: 'M14 4l6 6M12 6l6 6-9 9H4v-5zM15 3l6 6', liquid: 'M12 3c4 5 6 8 6 11a6 6 0 0 1-12 0c0-3 2-6 6-11z', paint: 'M4 4h13v5H4zM17 6h3v6h-9v3M9 15h4v6H9z', wire: 'M4 6h6v12h10M4 4v4M20 16v4', select: 'M4 8V4h4M16 4h4v4M20 16v4h-4M8 20H4v-4M11 4h2M11 20h2M4 11v2M20 11v2'};
Object.assign(ICONS, Object.fromEntries(Object.entries(TOOLS).map(([k, v]) => ['tool_' + k, v])), {undo: 'M9 5 4 10l5 5M4 10h10a6 6 0 0 1 0 12h-3', redo: 'M15 5l5 5-5 5M20 10H10a6 6 0 0 0 0 12h3', heart: 'M12 20C5 15 3 11.500 3 8.500A4.500 4.500 0 0 1 12 7a4.500 4.500 0 0 1 9 1.500c0 3-2 6.500-9 11.500z', walk: 'M12 3a2 2 0 1 0 0 4 2 2 0 0 0 0-4zM12 8v6M12 10l-4 3M12 10l4 2M12 14l-3 7M12 14l3 7', layers: 'M12 4 3 9l9 5 9-5zM3 14l9 5 9-5', picture: 'M4 5h16v14H4zM4 16l5-5 4 4 3-3 4 4M15 9h.01'});

const WIRED = ['redstone_wire', 'redstone_torch', 'repeater', 'comparator', 'lever', 'stone_button', 'redstone_block', 'redstone_lamp', 'piston', 'sticky_piston', 'observer', 'target', 'rail', 'powered_rail', 'detector_rail'];
/** Chat, the finder, the small map and other things over the world are the same from above and in the walk. */
function livePage() {
  const id = S.at, g0 = game();
  if (L.of !== id) { Object.assign(L, {of: id, z: 0, follow: L.goal ? L.follow : '', walk: false}); if (!L.goal) L.dim = OVERWORLD; }
  if (!g0) { dropLand(); return [h('div', {class: 'map-off'}, header(t('live')), offlineNote())]; }
  if (L.goal && L.goal[2] !== L.dim) L.dim = L.goal[2];
  $('live').dataset.key = [S.at, true, g0.name, LANG, L.walk, L.dim].join();
  const land = useLand(), pen = L.pen, cv = h('canvas', {tabindex: '0', 'aria-label': t('live')}), walking = L.walk, ctx = walking ? null : cv.getContext('2d', {alpha: false}), info = h('div', {class: 'coords', hidden: true}), wait = h('div', {class: 'gate'}, h('p', {}, t('loading'))), tools = h('div', {class: 'tools', role: 'toolbar', 'aria-label': t('editor'), hidden: walking}), opts = h('div', {class: 'tool-opts', hidden: true}), note = h('div', {class: 'live-note', hidden: true});
  const zoomBy = (f) => () => zoom(f, [cv.width / 2, cv.height / 2]);
  const box = h('div', {class: 'map live' + (walking ? ' walking' : '')}, cv, wait, tools, opts, note, info, walking ? null : h('div', {class: 'zoom'}, h('button', {type: 'button', 'aria-label': t('zoom_in'), title: t('zoom_in'), onclick: zoomBy(1.4)}, '+'), h('button', {type: 'button', 'aria-label': t('zoom_out'), title: t('zoom_out'), onclick: zoomBy(1 / 1.4)}, '−')));
  const k = () => devicePixelRatio || 1, awake = () => !document.hidden && !$('live').hidden; let dead = false, ready = false, old = null, now_ = null, frameAsked = 0, hover = null, drag = null, tileTimer = null;
  const edit = (body) => api(`server/${id}/world/edit`, {dim: L.dim, ...body});
  const place = ([px, py]) => [L.x + (px - cv.width / 2) / L.z, L.y + (py - cv.height / 2) / L.z];
  const point = (e) => { const r = cv.getBoundingClientRect(), z = cv.width / r.width; return [(e.clientX - r.left) * z, (e.clientY - r.top) * z]; };
  const least = () => 0.5 * k(), most = () => 64 * k();
  const clampView = () => { L.z = Math.max(least(), Math.min(most(), L.z)); L.x = Math.max(-3e7, Math.min(3e7, L.x)); L.y = Math.max(-3e7, Math.min(3e7, L.y)); };
  function zoom(f, at) { if (!L.z || walking) return; const [wx, wy] = place(at); L.z = Math.max(least(), Math.min(most(), L.z * f)); if (!L.follow) { L.x = wx - (at[0] - cv.width / 2) / L.z; L.y = wy - (at[1] - cv.height / 2) / L.z; } clampView(); soon(); }

  /* pieces of the world */
  const near_ = () => L.z >= 2.4 * k(); // farther away there are only the finished pictures of regions
  const seen = () => { if (walking || !near_()) return []; const [x0, y0] = place([0, 0]), [x1, y1] = place([cv.width, cv.height]), l = []; for (let y = Math.floor(y0 / 16); y * 16 < y1; y++) for (let x = Math.floor(x0 / 16); x * 16 < x1; x++) l.push([x, y]); return l; };
  const wanted = () => { const l = walking ? walk.wanted() : seen(), mx = L.x / 16, my = L.y / 16; return l.map((p) => [Math.hypot(p[0] + 0.5 - mx, p[1] + 0.5 - my), p]).sort((a, b) => a[0] - b[0]).map((p) => p[1]); };
  const soon = () => { clearTimeout(tileTimer); tileTimer = setTimeout(loadTiles, 60); }; let round = 0;
  async function loadTiles() {
    clearTimeout(tileTimer); if (dead) return; if (land.busy || !awake() || !L.z || !cv.width || !ready) { tileTimer = setTimeout(loadTiles, land.busy ? 80 : 700); return; }
    const all = wanted(), now = performance.now(), fresh = all.filter(([x, z]) => !land.chunk(x, z)), stale = all.filter(([x, z]) => { const c = land.chunk(x, z); return c && now - c.asked > 4000; }), list = fresh.length ? fresh.slice(0, 160) : stale.slice(0, 400);
    if (list.length) { await land.load(list, !fresh.length || !round); round++; if (dead) return; note.textContent = land.problem || (land.old ? t('world_old') : ''); note.hidden = !note.textContent; wait.hidden = true; }
    else if (!walking && !near_()) wait.hidden = true;
    land.thin(Math.floor(L.x / 16), Math.floor(L.y / 16), 3000); tileTimer = setTimeout(loadTiles, fresh.length > list.length ? 0 : 1500);
  }
  async function loadScene() {
    while (!dead) {
      if (awake() && L.z && game()) {
        const r = walking ? 72 : 0, [x0, y0] = walking ? [L.x - r, L.y - r] : place([0, 0]), [x1, y1] = walking ? [L.x + r, L.y + r] : place([cv.width, cv.height]);
        if (x1 - x0 < 700 && y1 - y0 < 700) try { const d = await sapi(`world/scene?dim=${encodeURIComponent(L.dim)}&x0=${Math.floor(x0)}&y0=${Math.floor(y0)}&x1=${Math.ceil(x1)}&y1=${Math.ceil(y1)}`); if (dead) return; const at = performance.now(); d.at = at; d.map = new Map([...d.npcs, ...d.items].map((o) => [o.id, o])); d.gap = now_ ? Math.min(1500, at - now_.at) : 500; old = now_; now_ = d; } catch (e) { await new Promise((ok) => setTimeout(ok, 1500)); } else now_ = null;
      }
      await new Promise((ok) => setTimeout(ok, awake() ? 450 : 1000));
    }
  }
  /** Where a creature is between the last two reports of the game. */
  const between = (o) => { const q = old && old.map.get(o.id), f = Math.min(1.1, (performance.now() - now_.at) / now_.gap); if (!q || Math.abs(q.x - o.x) > 20 || Math.abs(q.y - o.y) > 20) return [o.x, o.y, o.h]; return [q.x + (o.x - q.x) * f, q.y + (o.y - q.y) * f, q.h + (o.h - q.h) * f]; };
  const paths = new Map(); // players come with the state of the server once a second
  const smooth = (p) => { const n = performance.now(); let q = paths.get(p.name); if (!q) paths.set(p.name, q = {a: p, b: p, at: n}); if (q.b !== p && (q.b.x !== p.x || q.b.y !== p.y || q.b.h !== p.h)) { const f = Math.min(1, (n - q.at) / 1000); q.a = {x: q.a.x + (q.b.x - q.a.x) * f, y: q.a.y + (q.b.y - q.a.y) * f, h: q.a.h + (q.b.h - q.a.h) * f}; q.b = p; q.at = n; if (Math.hypot(q.a.x - p.x, q.a.y - p.y) > 40) q.a = p; } const f = Math.min(1, (n - q.at) / 1000); return [q.a.x + (q.b.x - q.a.x) * f, q.a.y + (q.b.y - q.a.y) * f, q.a.h + (q.b.h - q.a.h) * f, Math.atan2(q.b.x - q.a.x, q.b.y - q.a.y), Math.hypot(q.b.x - q.a.x, q.b.y - q.a.y)]; };
  const players_ = () => { const g = game(); return g ? g.players.filter((p) => p.dim === L.dim) : []; };

  /* drawing */
  const region = new Map(); let regions = {of: '', list: new Map()};
  function regionImage(x, y) { const at = regions.list.get(x + '/' + y); if (!at) return null; const key = `${x}/${y}/${at}`; let i = region.get(key); if (!i) { if (region.size > 90) region.clear(); i = new Image(); i.src = `api/server/${id}/map/${x}/${y}?dim=${encodeURIComponent(L.dim)}&t=${at}`; region.set(key, i); } return i.complete && i.naturalWidth ? i : null; }
  const loadRegions = async () => { if (dead || !awake()) return; try { const d = await sapi('map?dim=' + encodeURIComponent(L.dim)); if (!dead) regions = {list: new Map(d.regions.map(([x, y, z]) => [x + '/' + y, z]))}; if (!dead && d.dims.join() !== [...which.options].map((o) => o.value).join()) { which.replaceChildren(...d.dims.map((x) => h('option', {value: x}, dimName(x)))); which.value = L.dim; } } catch (e) { /* tried again */ } };
  const regionTimer = setInterval(loadRegions, 45000);
  function drawRegions(c, w, hh, s) { const [x0, y0, x1, y1] = [L.x - w / 2 / s, L.y - hh / 2 / s, L.x + w / 2 / s, L.y + hh / 2 / s]; c.imageSmoothingEnabled = s < 1; for (let y = Math.floor(y0 / 512); y * 512 < y1; y++) for (let x = Math.floor(x0 / 512); x * 512 < x1; x++) { const i = regionImage(x, y); if (i) { const a = Math.round((x * 512 - L.x) * s + w / 2), b = Math.round((y * 512 - L.y) * s + hh / 2); c.drawImage(i, a, b, Math.round((x * 512 + 512 - L.x) * s + w / 2) - a, Math.round((y * 512 + 512 - L.y) * s + hh / 2) - b); } } }
  function render() {
    frameAsked = 0; if (dead) return; frameAsked = requestAnimationFrame(render);
    if (!cv.width || !L.z || !ready || !awake()) return; const g = game(); if (!g) return; const time = performance.now();
    if (L.follow) { const p = g.players.find((q) => q.name === L.follow); if (p && p.dim !== L.dim) { watchAt(p.x, p.y, p.name, p.dim, p.h); return; } if (p && !walking) { const [x, y] = smooth(p), far = Math.hypot(x - L.x, y - L.y) > 60; L.x += (x - L.x) * (far ? 1 : 0.18); L.y += (y - L.y) * (far ? 1 : 0.18); } }
    if (walking) { walk.frame(time, {g, day: L.light ? daylight(g) : 1, creatures: now_ ? now_.npcs.map((n) => [n, between(n)]) : [], items: now_ ? now_.items.map((n) => [n, between(n)]) : [], players: players_().map((p) => [p, smooth(p)])}); drawMini(time); return; }
    ctx.setTransform(1, 0, 0, 1, 0, 0); ctx.fillStyle = '#0b1210'; ctx.fillRect(0, 0, cv.width, cv.height); const day = L.light ? Math.round(daylight(g) * 24) / 24 : 1;
    if (!near_() || seen().some(([x, z]) => !land.chunk(x, z))) { drawRegions(ctx, cv.width, cv.height, L.z); if (day < 1) { ctx.fillStyle = `rgb(4 8 30/${(1 - Math.max(0.35, day)) * 0.8})`; ctx.fillRect(0, 0, cv.width, cv.height); } }
    const q = L.z / 16, px = L.z / k() < 7 ? 4 : 16, sx = (x) => Math.round((x - L.x) * L.z + cv.width / 2), sy = (y) => Math.round((y - L.y) * L.z + cv.height / 2), budget = time + 13; ctx.imageSmoothingEnabled = L.z < px; ctx.imageSmoothingQuality = 'medium'; let missing = false;
    for (const [x, y] of seen()) {
      const c = land.chunk(x, y); if (!c) { missing = true; continue; } if (!c.ready) continue;
      if ((c.dirty || c.px !== px || c.cut !== L.cut || c.waits && c.woke !== wokeAt) && performance.now() < budget) { c.woke = wokeAt; pieceImage(land, c, px, L.cut); }
      if (!c.cv) continue; const a = sx(x * 16), b = sy(y * 16), w = sx(x * 16 + 16) - a, hh = sy(y * 16 + 16) - b; ctx.drawImage(c.cv, a, b, w, hh);
      if (L.light) { if (c.shine !== day) lightImage(land, c, day); ctx.globalCompositeOperation = 'multiply'; ctx.imageSmoothingEnabled = true; ctx.drawImage(c.shineCv, a, b, w, hh); ctx.globalCompositeOperation = 'source-over'; ctx.imageSmoothingEnabled = L.z < px; }
    }
    if (missing && !land.busy) soon();
    if (TK.show) drawHeat(ctx, cv, L.dim, k(), place, spot, inCut); if (L.chests) drawStores(); if (now_) things(); drawPlayers(); marksFound(q, time);
    ctx.setTransform(q, 0, 0, q, cv.width / 2 - L.x * L.z, cv.height / 2 - L.y * L.z);
    if (L.grid && L.z >= 5 * k()) { const [x0, y0] = place([0, 0]), [x1, y1] = place([cv.width, cv.height]); for (let x = Math.ceil(x0); x < x1; x++) { ctx.fillStyle = x % 16 ? 'rgb(255 255 255/.12)' : 'rgb(255 220 90/.5)'; ctx.fillRect(x * 16, y0 * 16, 1 / q, (y1 - y0) * 16); } for (let y = Math.ceil(y0); y < y1; y++) { ctx.fillStyle = y % 16 ? 'rgb(255 255 255/.12)' : 'rgb(255 220 90/.5)'; ctx.fillRect(x0 * 16, y * 16, (x1 - x0) * 16, 1 / q); } }
    cursor(q); ctx.setTransform(1, 0, 0, 1, 0, 0); arrows(); drawMini(time);
  }
  const spot = (x, y) => [(x - L.x) * L.z + cv.width / 2, (y - L.y) * L.z + cv.height / 2];
  const word = (text, x, y, colour, size) => { const z = k(); ctx.font = `600 ${size * z}px "Segoe UI",system-ui,sans-serif`; ctx.textAlign = 'center'; ctx.textBaseline = 'bottom'; ctx.lineJoin = 'round'; ctx.lineWidth = 3.5 * z; ctx.strokeStyle = 'rgb(0 0 0/.8)'; ctx.strokeText(text, x, y); ctx.fillStyle = colour; ctx.fillText(text, x, y); };
  /** With a cut only what is near its height is seen. */
  const inCut = (h_) => L.cut === null || h_ <= L.cut + 2 && h_ > L.cut - 14;
  function things() {
    const z = k(); for (const o of now_.items) { if (!inCut(o.h)) continue; const [x, y] = spot(...between(o)), r = Math.max(2 * z, L.z * 0.14); ctx.fillStyle = '#ffe9a8'; ctx.strokeStyle = 'rgb(0 0 0/.7)'; ctx.lineWidth = z; ctx.beginPath(); ctx.rect(x - r, y - r, 2 * r, 2 * r); ctx.fill(); ctx.stroke(); }
    for (const n of now_.npcs) {
      if (!inCut(n.h)) continue; const [x, y] = spot(...between(n)), r = Math.max(4 * z, L.z * 0.36), good = FRIENDLY.test(n.name); const heat = TK.show ? heatOfCreature(n, L.dim) : null; const face = creatureFace(n); if (face) {
        const q = Math.max(9 * z, L.z * 0.48); ctx.fillStyle = heat ? heat.colour : 'rgb(24 30 28/.72)'; ctx.strokeStyle = heat ? heat.colour : good ? '#7fdc9b' : '#ff8f7a'; ctx.lineWidth = 1.5 * z; ctx.beginPath(); ctx.roundRect(x - q, y - q, 2 * q, 2 * q, q * 0.3); ctx.fill(); ctx.imageSmoothingEnabled = false; const e = q * 0.84; if (face === 'egg' || face === 'item') drawItem(ctx, kindOfCreature(n) + (face === 'egg' ? '_spawn_egg' : ''), x - e, y - e, 2 * e); else ctx.drawImage(face, x - e, y - e, 2 * e, 2 * e); ctx.stroke();
        if (L.names && L.z > 11 * z) word(heat ? `${n.name} ${msText(heat.ms)}` : n.name, x, y - q - 3 * z, good ? '#cfe6ff' : '#ffd9d0', 12); continue;
      }
      ctx.fillStyle = heat ? heat.colour : good ? '#5fbf77' : `hsl(${[...n.name].reduce((a, c) => a * 31 + c.charCodeAt(0) >>> 0, 7) % 360} 50% 45%)`; ctx.strokeStyle = 'rgb(0 0 0/.75)'; ctx.lineWidth = 1.5 * z; ctx.beginPath(); ctx.roundRect(x - r, y - r, 2 * r, 2 * r, r * 0.35); ctx.fill(); ctx.stroke();
      ctx.fillStyle = '#fff'; ctx.fillRect(x - r * 0.55, y - r * 0.35, r * 0.4, r * 0.4); ctx.fillRect(x + r * 0.15, y - r * 0.35, r * 0.4, r * 0.4); ctx.fillStyle = '#111'; ctx.fillRect(x - r * 0.4, y - r * 0.2, r * 0.22, r * 0.25); ctx.fillRect(x + r * 0.2, y - r * 0.2, r * 0.22, r * 0.25);
      if (L.names && L.z > 11 * z) word(heat ? `${n.name} ${msText(heat.ms)}` : n.name, x, y - r - 3 * z, good ? '#cfe6ff' : '#ffd9d0', 12);
    }
  }
  /** Chests of all loaded chunks, also those under a roof or in the ground, which are not seen from above. */
  const storesOf = (c) => (c.stores && c.stores.of === c.boxes ? c.stores.l : (c.stores = {of: c.boxes, l: (c.boxes || []).filter((b) => STORES.test(b[3]) && !/ender_chest/.test(b[3]))}).l);
  function drawStores() {
    const z = k(), size = Math.max(11 * z, Math.min(L.z, 40 * z)), [x0, y0] = place([0, 0]), [x1, y1] = place([cv.width, cv.height]); let n = 0; if (L.z < 2 * z) return;
    for (const c of land.chunks.values()) for (const b of storesOf(c)) {
      if (b[0] < x0 - 1 || b[0] > x1 || b[2] < y0 - 1 || b[2] > y1 || !inCut(b[1]) || n++ > 1500) continue; const [x, y] = spot(b[0] + 0.5, b[2] + 0.5), a = x - size / 2, d = y - size / 2;
      ctx.fillStyle = 'rgb(20 14 4/.55)'; ctx.strokeStyle = '#f0b429'; ctx.lineWidth = 1.5 * z; ctx.beginPath(); ctx.roundRect(a, d, size, size, size * 0.16); ctx.fill(); drawItem(ctx, itemById(b[3]) ? b[3] : 'minecraft:chest', a + size * 0.1, d + size * 0.08, size * 0.8); ctx.stroke();
    }
  }
  /** Chests of the column under the pointer, the highest first. */
  function storesAt(at) {
    if (!L.chests || L.z < 2 * k()) return []; const [px, py] = place(at); let best = null, most = Math.max(8 * k(), L.z * 0.72); const all = [];
    for (const c of land.chunks.values()) if (Math.abs(c.cx * 16 + 8 - px) < 40 && Math.abs(c.cz * 16 + 8 - py) < 40) for (const b of storesOf(c)) { if (!inCut(b[1])) continue; all.push(b); const [x, y] = spot(b[0] + 0.5, b[2] + 0.5), d = Math.hypot(x - at[0], y - at[1]); if (d < most) { most = d; best = b; } }
    return best ? all.filter((b) => b[0] === best[0] && b[2] === best[2]).sort((a, b) => b[1] - a[1]) : [];
  }
  function drawPlayers() {
    const z = k(); for (const p of players_()) {
      const [wx, wy, , way, moved_] = smooth(p), [x, y] = spot(wx, wy), r = Math.max(6 * z, L.z * 0.42), c = nameColour(p.name); ctx.globalAlpha = p.dead || !inCut(p.h) ? 0.45 : 1;
      if (moved_ > 0.2) { ctx.save(); ctx.translate(x, y); ctx.rotate(-way); ctx.fillStyle = c; ctx.beginPath(); ctx.moveTo(0, r * 1.75); ctx.lineTo(-r * 0.6, r * 0.8); ctx.lineTo(r * 0.6, r * 0.8); ctx.fill(); ctx.restore(); }
      ctx.fillStyle = c; ctx.strokeStyle = '#fff'; ctx.lineWidth = 2 * z; ctx.beginPath(); ctx.roundRect(x - r, y - r, 2 * r, 2 * r, r * 0.25); ctx.fill(); ctx.stroke(); ctx.fillStyle = 'rgb(0 0 0/.75)'; ctx.font = `800 ${r * 1.25}px "Segoe UI",system-ui,sans-serif`; ctx.textAlign = 'center'; ctx.textBaseline = 'middle'; ctx.fillText(p.name[0].toUpperCase(), x, y + r * 0.08);
      if (L.names) { let up = y - r - 4 * z; if (p.life < p.lifeMax && !p.dead) { const w = 44 * z; ctx.fillStyle = 'rgb(0 0 0/.7)'; ctx.fillRect(x - w / 2 - z, up - 6 * z, w + 2 * z, 6 * z); ctx.fillStyle = p.life / p.lifeMax > 0.5 ? '#4cd964' : p.life / p.lifeMax > 0.25 ? '#ffcc33' : '#ff4b3e'; ctx.fillRect(x - w / 2, up - 5 * z, w * p.life / p.lifeMax, 4 * z); up -= 8 * z; } word(p.name + (p.dead ? ' ✝' : ''), x, up, c, 14); }
      ctx.globalAlpha = 1;
    }
  }

  /* editing */
  const item = () => itemById(L.item), stateNow = () => L.item + (L.state ? '[' + L.state.replace(/^\[|\]$/g, '') + ']' : '');
  /** The highest seen block of a column and the height where the tool works. */
  const topAt = (x, y) => { const v = land.column(x, y, L.cut); if (!v || !v.id && !v.over.length) return v ? {h: v.y, id: 0} : null; const o = v.over.find(([, i]) => !lookOf(i).liquid || true); return o ? {h: o[0], id: o[1], under: v} : {h: v.y, id: v.id, under: v}; };
  /** The highest block that is not a liquid or a plant: people build on it. */
  const groundAt = (x, y) => { const v = land.column(x, y, L.cut); if (!v) return null; const o = v.over.find(([, i]) => { const l = lookOf(i); return !l.liquid && !l.plant; }); return o ? {h: o[0], id: o[1]} : {h: v.y, id: v.id}; };
  const heightFor = (x, y) => { const v = groundAt(x, y); if (!v) return null; return L.where === 'cut' && L.cut !== null ? L.cut : L.where === 'instead' ? v.h : v.h + 1; };
  const ACT = {
    block(x, y) { const n = heightFor(x, y); if (n !== null) pen.put(x, n, y, stateNow()); },
    erase(x, y) { const v = topAt(x, y); if (v && v.id && !lookOf(v.id).liquid) pen.put(x, v.h, y, lookOf(v.id).wet ? 'minecraft:water' : 'minecraft:air'); },
    liquid(x, y) { if (L.liquid === 'none') { for (let i = 0; i < 64; i++) { const v = topAt(x, y); if (!v || !v.id || !lookOf(v.id).liquid) break; if (!pen.put(x, v.h, y, 'minecraft:air')) break; } return; } const n = heightFor(x, y); if (n !== null) pen.put(x, n, y, 'minecraft:' + L.liquid); },
    paint(x, y) { const v = topAt(x, y); if (!v || !v.id) return; const to = recoloured(STATES.list[v.id], L.paint); if (to) pen.put(x, v.h, y, to); else painted = false; },
    wire(x, y) { const v = groundAt(x, y); if (!v) return; if (L.wire === 'none') { const w = topAt(x, y); if (w && WIRED.some((n) => STATES.list[w.id].startsWith('minecraft:' + n))) pen.put(x, w.h, y, 'minecraft:air'); return; } const n = L.where === 'cut' && L.cut !== null ? L.cut : v.h + 1; pen.put(x, n, y, 'minecraft:' + L.wire); }
  }; let painted = true, done = new Set();
  /** Every column only once in a stroke, or blocks would grow under a pointer that stands still. */
  const once = (x, y) => { const key = x + ',' + y; if (done.has(key)) return; done.add(key); ACT[L.tool](x, y); };
  const start = () => { pen.begin(); done = new Set(); painted = true; };
  const finish = () => { pen.end(); if (!painted && L.tool === 'paint') toast(t('no_colour'), true); painted = true; };
  const cells = (x, y) => { const n = L.size, o = Math.floor((n - 1) / 2), l = []; for (let b = 0; b < n; b++) for (let a = 0; a < n; a++) l.push([x - o + a, y - o + b]); return l; };
  /** Every place between two points of a stroke, so that a fast one has no gaps. */
  const along = ([x0, y0], [x1, y1], fn) => { const n = Math.max(Math.abs(x1 - x0), Math.abs(y1 - y0)); for (let i = 1; i <= n; i++) fn(Math.round(x0 + (x1 - x0) * i / n), Math.round(y0 + (y1 - y0) * i / n)); };
  const area = (a, b) => [Math.min(a[0], b[0]), Math.min(a[1], b[1]), Math.max(a[0], b[0]), Math.max(a[1], b[1])];
  const rectOf = () => (drag && drag.kind === 'rect' ? area(drag.from, drag.to) : null);
  function applyRect(r) { if ((r[2] - r[0] + 1) * (r[3] - r[1] + 1) > 20000) { toast(t('e_too_big'), true); return; } start(); for (let y = r[1]; y <= r[3]; y++) for (let x = r[0]; x <= r[2]; x++) once(x, y); finish(); }
  /** The box between two heights over the chosen area. */
  const boxOf = (r) => [r[0], Math.min(L.low, L.high), r[1], r[2], Math.max(L.low, L.high), r[3]], sizeOf = (b) => (b[3] - b[0] + 1) * (b[4] - b[1] + 1) * (b[5] - b[2] + 1);
  function heightsFor(r) { let low = 999, high = -999; for (let y = r[1]; y <= r[3]; y++) for (let x = r[0]; x <= r[2]; x++) { const g = groundAt(x, y), v = topAt(x, y); if (g) low = Math.min(low, g.h); if (v) high = Math.max(high, v.h); } if (low > high) low = high = L.cut === null ? 64 : L.cut; L.low = low; L.high = high; }
  function copy_(r) {
    const b = boxOf(r); if (sizeOf(b) > 32768) { toast(t('e_too_big'), true); return false; } const l = [];
    for (let y = b[1]; y <= b[4]; y++) for (let z = b[2]; z <= b[5]; z++) for (let x = b[0]; x <= b[3]; x++) { const v = land.get(x, y, z); if (v < 0) { toast(t('copy_unseen'), true); return false; } l.push(STATES.list[v]); }
    L.copy = {w: b[3] - b[0] + 1, h: b[4] - b[1] + 1, d: b[5] - b[2] + 1, from: b, dim: L.dim, cells: l, air: true}; return true;
  }
  /** Contents of chests do not go along here. The button for a copy made by the game itself takes them. */
  const paste = ([x, y]) => { const c = L.copy, g = groundAt(x, y); if (!g) return; const base = L.where === 'cut' && L.cut !== null ? L.cut : L.where === 'instead' ? g.h : g.h + 1; pen.begin(); let i = 0; for (let a = 0; a < c.h; a++) for (let b = 0; b < c.d; b++) for (let e = 0; e < c.w; e++) { const s = c.cells[i++]; if (s === 'minecraft:air' && !c.air) continue; pen.put(x + e, base + a, y + b, s); } pen.end(); };
  const wipe = (r) => { const b = boxOf(r); if (sizeOf(b) > 32768) { toast(t('e_too_big'), true); return; } pen.begin(); for (let y = b[1]; y <= b[4]; y++) for (let z = b[2]; z <= b[5]; z++) for (let x = b[0]; x <= b[3]; x++) pen.put(x, y, z, 'minecraft:air'); pen.end(); };
  const fillBox = (r) => { const b = boxOf(r); if (sizeOf(b) > 32768) { toast(t('e_too_big'), true); return; } pen.begin(); for (let y = b[1]; y <= b[4]; y++) for (let z = b[2]; z <= b[5]; z++) for (let x = b[0]; x <= b[3]; x++) pen.put(x, y, z, stateNow()); pen.end(); };
  const cloneBox = async (r) => { const b = boxOf(r), d = await askUntil({title: t('clone_box'), help: t('clone_box_help'), ok: t('copy'), fields: h('div', {class: 'pair'}, number('x', 'X', b[0] + (b[3] - b[0] + 1), -3e7, 3e7), number('h', t('height'), b[1], -2048, 2047), number('y', 'Z', b[2], -3e7, 3e7))}, (v) => edit({action: 'clone', box: [...b, +v.x, +v.h, +v.y]})); if (d) { toast(t('done')); setTimeout(() => refresh(), 600); } };
  const refresh = () => { for (const c of land.chunks.values()) c.asked = 0; soon(); };
  let picked = null, pasting = false;
  function cursor(q) {
    if (!hover || L.tool === 'hand') { if (L.tool === 'hand' && hover) { ctx.lineWidth = 1.5 / q; ctx.strokeStyle = 'rgb(255 255 255/.5)'; ctx.strokeRect(hover[0] * 16, hover[1] * 16, 16, 16); } return; }
    const frame = (r, c) => { ctx.lineWidth = 2 / q; ctx.fillStyle = c + '33'; ctx.strokeStyle = c; const a = [r[0] * 16, r[1] * 16, (r[2] - r[0] + 1) * 16, (r[3] - r[1] + 1) * 16]; ctx.fillRect(...a); ctx.strokeRect(...a); }, r = rectOf();
    if (L.tool === 'select') { if (pasting && L.copy) frame([hover[0], hover[1], hover[0] + L.copy.w - 1, hover[1] + L.copy.d - 1], '#6cf0a0'); else if (r || picked) frame(r || picked, '#ffd45a'); return; }
    if (r) { frame(r, L.tool === 'erase' ? '#ff6b5e' : '#6cf0a0'); return; }
    if (L.tool === 'pick') { frame([...hover, ...hover], '#ffffff'); return; }
    const l = cells(...hover), a = l[0], b = l.at(-1); if (L.tool === 'block') { const e = lookOf(stateId(stateNow())); ctx.globalAlpha = 0.65; ctx.imageSmoothingEnabled = false; for (const [x, y] of l.length < 30 ? l : []) drawTinted(ctx, e.tiles[0], x * 16, y * 16, 16, 16, e.tint); ctx.globalAlpha = 1; } frame([...a, ...b], L.tool === 'erase' ? '#ff6b5e' : '#6cf0a0');
  }
  /** Takes the kind of a block with everything special about it. */
  const pickUp = ([x, y]) => { const v = topAt(x, y); if (!v || !v.id) { toast(t('pick_none'), true); return; } const s = STATES.list[v.id]; L.item = blockName(s); L.state = s.slice(L.item.length).replace(/^\[|\]$/g, ''); L.tool = 'block'; remember(L.item); drawTools(); };

  /* tools */
  const pickThing = async () => { const v = await pickItem({title: t('choose_build'), stack: false, kinds: ['blocks'], value: {id: L.item}}); if (v) { L.item = v.id; L.state = ''; L.tool = 'block'; drawTools(); } };
  function drawTools() {
    if (dead || walking) return; const tool = (n) => h('button', {type: 'button', class: 'tool', title: t('tool_' + n), 'aria-label': t('tool_' + n), 'aria-pressed': String(L.tool === n), onclick: () => { L.tool = n; picked = null; pasting = false; if (n !== 'hand') unfollow(); drawTools(); }}, icon('tool_' + n));
    tools.replaceChildren(...['hand', 'block', 'erase', 'pick', 'liquid', 'paint', 'wire', 'select'].map(tool), h('hr'), h('button', {type: 'button', class: 'tool', title: t('undo') + ' (Ctrl+Z)', 'aria-label': t('undo'), disabled: !pen.undo.length, onclick: act(() => pen.back())}, icon('undo')), h('button', {type: 'button', class: 'tool', title: t('redo') + ' (Ctrl+Y)', 'aria-label': t('redo'), disabled: !pen.redo.length, onclick: act(() => pen.again())}, icon('redo')));
    const set = (key) => (v) => { L[key] = v; drawTools(); }, size = () => [segment(L.shape, [['brush', t('brush')], ['rect', t('rectangle')]], set('shape')), L.shape === 'brush' ? h('label', {class: 'row nowrap'}, t('size'), h('input', {type: 'range', min: '1', max: '12', value: String(L.size), oninput: (e) => { L.size = +e.target.value; e.target.nextSibling.textContent = L.size; }}), h('b', {}, String(L.size))) : null], where = () => segment(L.where === 'cut' && L.cut === null ? 'on' : L.where, [['on', t('place_on')], ['instead', t('place_instead')], ...(L.cut === null ? [] : [['cut', t('place_cut', L.cut)]])], set('where'));
    const swatch = (on, colour, label, fn) => h('button', {type: 'button', class: 'swatch', style: {background: colour}, 'aria-pressed': String(on), title: label, 'aria-label': label, onclick: fn}), high = (key) => h('input', {type: 'number', class: 'short', min: '-2048', max: '2047', value: String(L[key]), 'aria-label': t(key === 'low' ? 'height_from' : 'height_to'), onchange: (e) => { L[key] = Math.round(+e.target.value) || 0; drawTools(); }});
    const o = {
      block: () => [h('button', {type: 'button', class: 'thing', onclick: act(pickThing)}, itemPicture(L.item, 32), h('span', {}, itemTitle(L.item)), h('span', {class: 'soft'}, t('change'))), h('input', {type: 'text', class: 'state', value: L.state, placeholder: 'facing=north', title: t('state_help'), 'aria-label': t('state_help'), spellcheck: 'false', onchange: (e) => { L.state = e.target.value.trim().toLowerCase(); }}), where(), ...size()],
      erase: () => size(), pick: () => [h('span', {class: 'soft hint'}, t('pick_hint'))],
      liquid: () => [h('div', {class: 'row nowrap'}, [['water', '#2b5fc4'], ['lava', '#e8641b']].map(([n, c]) => swatch(L.liquid === n, c, t('liquid_' + n), () => set('liquid')(n))), h('button', {type: 'button', class: 'chip', 'aria-pressed': String(L.liquid === 'none'), onclick: () => set('liquid')('none')}, t('drain'))), L.liquid === 'none' ? null : where(), ...size()],
      paint: () => [h('div', {class: 'swatches'}, Object.entries(COLOURS).map(([n, c]) => swatch(L.paint === n, c, t('colour_' + n), () => set('paint')(n)))), h('span', {class: 'soft hint'}, t('paint_hint')), ...size()],
      wire: () => [h('div', {class: 'row'}, WIRED.map((n) => h('button', {type: 'button', class: 'swatch pic-swatch', 'aria-pressed': String(L.wire === n), title: itemTitle('minecraft:' + n), 'aria-label': itemTitle('minecraft:' + n), onclick: () => set('wire')(n)}, itemPicture(n === 'redstone_wire' ? 'minecraft:redstone' : 'minecraft:' + n, 24))), h('button', {type: 'button', class: 'chip', 'aria-pressed': String(L.wire === 'none'), onclick: () => set('wire')('none')}, t('remove'))), ...size()],
      select: () => [picked && !pasting ? [h('span', {class: 'row nowrap'}, t('heights'), high('low'), '–', high('high')), button(t('copy'), () => { if (copy_(picked)) { pasting = true; drawTools(); } }, 'small go'), button(t('cut'), () => { if (copy_(picked)) { wipe(picked); pasting = true; drawTools(); } }, 'small'), button(t('fill_with', itemTitle(L.item)), () => fillBox(picked), 'small'), button(t('clone_box') + '…', act(() => cloneBox(picked)), 'small'), button(t('delete'), () => { wipe(picked); picked = null; drawTools(); }, 'small bad')] : null, L.copy && !pasting ? button(t('paste'), () => { pasting = true; drawTools(); }, 'small') : null, pasting ? [where(), h('label', {class: 'row nowrap'}, h('input', {type: 'checkbox', checked: L.copy.air, onchange: (e) => { L.copy.air = e.target.checked; }}), t('with_air'))] : null, h('span', {class: 'soft hint'}, pasting ? t('paste_hint') : picked ? t('picked_size', num(picked[2] - picked[0] + 1), num(Math.abs(L.high - L.low) + 1), num(picked[3] - picked[1] + 1)) : t('select_hint')), pasting ? button(t('cancel'), () => { pasting = false; drawTools(); }, 'small') : null]
    }[L.tool];
    opts.hidden = !o; opts.replaceChildren(...(o ? [h('b', {}, t('tool_' + L.tool)), ...o()].flat(9).filter(Boolean) : [])); box.dataset.tool = L.tool;
  }

  /* what is under the pointer */
  const residentItems = (n) => { const b = {id: n.id}; return [n.name, [t('go_here_3d'), () => walkTo(n.x, n.y, L.dim, n.h)], ...game().players.map((p) => [t('teleport_here', p.name), () => doAction('teleport', {...who(p), x: Math.floor(n.x), y: Math.floor(n.y), h: Math.round(n.h), dim: L.dim}, 'teleported')]), null, [t('nbt_all') + '…', () => openCreatureData(n)], [t('rename'), async () => { const r = await askUntil({title: t('npc_name'), ok: t('save'), fields: h('label', {class: 'field'}, t('name'), h('input', {name: 'text', value: n.name, required: true, maxlength: '40'}))}, (d) => edit({action: 'npcname', ...b, text: d.text})); if (r) toast(t('saved')); }], ...game().players.map((p) => [t('npc_to', p.name), () => edit({action: 'npcmove', ...b, dim: p.dim, x: Math.floor(p.x), h: Math.round(p.h), y: Math.floor(p.y)})]), [t('npc_place'), () => carryNow({kind: 'npc', id: n.id, name: n.name})], null, [t('remove'), async () => { if (await sure(t('npc_remove', n.name), t('npc_remove_help'), t('remove'))) await edit({action: 'npcgone', ...b}); }, 'bad']]; };
  /** The nearest player or creature under the pointer. Places have a height too, it is not a size. */
  const under = (at) => {
    const pick = (l, where, r) => { let best = null, most = Math.max(10 * k(), L.z * r); for (const o of l) { const [x, y] = where(o), [a, b] = spot(x, y), d = Math.hypot(a - at[0], b - at[1]); if (d < most) { most = d; best = o; } } return best; };
    const p = pick(players_(), smooth, 0.6); if (p) return ['player', p]; const n = now_ && pick(now_.npcs.filter((o) => o.id && inCut(o.h)), between, 0.5); return n ? ['npc', n] : null;
  };
  const boxAt = (x, y) => { const v = land.column(x, y, L.cut); if (!v) return null; const l = [...v.over, [v.y, v.id]]; for (const [h_, i] of l.slice(0, 4)) { const s = lookOf(i); if (/_sign$/.test(s.name)) return ['sign', x, h_, y]; if (keepsThings(x, h_, y)) return ['chest', x, h_, y]; } return null; };
  /** The block with own data in a column, nearest to what is seen. */
  const dataAt = (x, y, h_) => { const c = land.chunk(x >> 4, y >> 4); if (!c || !c.boxes) return null; const v = (h_ === undefined ? topAt(x, y) : {h: h_}) || {h: 64}, l = c.boxes.filter((b) => b[0] === x && b[2] === y && (h_ === undefined ? L.cut === null || b[1] <= L.cut : b[1] === h_)); return l.sort((a, b) => Math.abs(a[1] - v.h) - Math.abs(b[1] - v.h))[0] || null; };
  const heatSpot = (x, y, h_) => { const d = heatNow(), at = d && d.dims.get(L.dim); return at && at.spots.find((s) => s.kind === 'box' && s.x === x && s.y === y && (h_ === undefined ? inCut(s.h) : s.h === h_)); };
  /** A block without own data has only its state: all properties can be changed. */
  const openState = async (x, h_, y, state) => {
    const name = blockName(state), p = propsOf(state), known = {facing: ['north', 'south', 'west', 'east', 'up', 'down'], axis: ['x', 'y', 'z'], half: ['top', 'bottom', 'upper', 'lower'], type: ['top', 'bottom', 'double', 'single', 'left', 'right'], shape: ['straight', 'inner_left', 'inner_right', 'outer_left', 'outer_right']};
    const inputs = Object.entries(p).map(([k, v]) => field(k, v === 'true' || v === 'false' ? choose(v, [['true', 'true'], ['false', 'false']], () => {}, {name: 'p_' + k}) : h('span', {}, h('input', {name: 'p_' + k, value: v, maxlength: '40', required: true, pattern: '[a-z0-9_]+', autocomplete: 'off', list: known[k] ? 'state-' + k : null}), known[k] ? h('datalist', {id: 'state-' + k}, known[k].map((o) => h('option', {value: o}))) : null)));
    const r = await ask({title: `${itemTitle(name)} · ${x} ${h_} ${y}`, help: t('state_edit_help'), ok: t('save'), fields: h('div', {class: 'stack', style: {gap: '14px'}}, field(t('state_block'), h('input', {name: 'block', value: name, required: true, maxlength: '120', pattern: '[a-z0-9_.\\-]+:[a-z0-9_.\\-\\/]+', spellcheck: 'false', autocomplete: 'off'})), inputs.length ? h('div', {class: 'nbt-kinds'}, inputs) : h('p', {class: 'soft'}, t('state_none')))});
    if (!r) return; const to = withProps(r.block.trim(), r.block.trim() === name ? Object.fromEntries(Object.keys(p).map((k) => [k, r['p_' + k].trim()])) : {}); if (to !== state) { pen.one(x, h_, y, to); toast(t('saved')); }
  };
  const openData = (x, y, h_, state) => { const b = dataAt(x, y, h_); if (!b && state) return openState(x, h_, y, state); if (!b) { toast(t('nbt_no_block'), true); return; } return openBlockData(b[0], b[1], b[2], L.dim, b[3]); };
  const keepsThings = (x, h_, y) => { const c = land.chunk(x >> 4, y >> 4), b = c && c.boxes.find((e) => e[0] === x && e[1] === h_ && e[2] === y); return b ? !/sign|bed$|banner|skull|bell|conduit|enchanting|end_portal|beacon|daylight|comparator|sculk|spawner|piston|lectern|jukebox/.test(b[3]) : /:(.*chest|barrel|.*shulker_box|hopper|dispenser|dropper|furnace|blast_furnace|smoker|brewing_stand|crafter)$/.test(lookOf(land.get(x, h_, y)).name) && !/ender_chest/.test(lookOf(land.get(x, h_, y)).name); };
  async function openSign(x, h_, y) { const text = await sapi(`world/sign?x=${x}&h=${h_}&y=${y}&dim=${encodeURIComponent(L.dim)}`), r = await askUntil({title: t('sign_title'), ok: t('save'), fields: h('label', {class: 'field'}, t('text'), h('textarea', {name: 'text', rows: 4, maxlength: '400'}, text))}, (d) => edit({action: 'signtext', x, h: h_, y, text: d.text})); if (r) toast(t('saved')); }
  const openAt = (e, at) => act(async () => {
    const [x, y] = place(at).map(Math.floor); if (CARRY) { const v = groundAt(x, y); await putDown(x, y, L.dim, v ? v.h + 1 : undefined); return; }
    if (e.pointerType === 'touch') menuAt(e, at); // the left button of a mouse only moves the view
  })();
  const creatures = async (x, h_, y) => { const r = await askUntil({title: t('npc_here'), ok: t('call'), check: needName('npc'), fields: [findField('npc', t('creature'), creatureList()), number('n', t('amount'), 1, 1, 50)]}, (d) => edit({action: 'npcat', id: d.npc, x, h: h_, y, n: +d.n})); if (r) toast(t('done')); };
  const drop = async (x, h_, y) => { const v = await pickItem({title: t('item_here'), ok: t('drop')}); if (v) await edit({action: 'itemat', id: v.id, x, h: h_, y, n: v.n}); };
  const menuAt = (e, at) => {
    const o = under(at); if (o) { popup(e, o[0] === 'player' ? playerItems(o[1]) : residentItems(o[1])); return; } const l = storesAt(at), [x, y] = l.length ? [l[0][0], l[0][2]] : place(at).map(Math.floor); menuOf(e, x, y, topAt(x, y), boxAt(x, y), l);
  };
  const menuOf = (e, x, y, v, c, stores = []) => { const h_ = v ? v.h : undefined, what = v && v.id ? lookOf(v.id).title : ''; popup(e, [`${what ? what + ' · ' : ''}${x} ${h_ === undefined ? '' : h_ + ' '}${y}`, ...stores.flatMap((b) => [[t('chest_open_at', itemById(b[3]) ? itemTitle(b[3]) : t('open_chest'), b[1]), () => openChest(b[0], b[1], b[2], L.dim)], [t('chest_go', b[1]), () => walkTo(b[0] + 0.5, b[2] + 0.5, L.dim, b[1])]]), stores.length ? null : false, c && !stores.some((b) => b[1] === c[2]) && [t(c[0] === 'chest' ? 'open_chest' : 'open_sign'), () => (c[0] === 'chest' ? openChest(c[1], c[2], c[3], L.dim) : openSign(c[1], c[2], c[3]))], heatSpot(x, y) && [t('tk_why') + ` (${perTick(heatSpot(x, y).ms)})`, () => openCause(heatSpot(x, y), L.dim)], dataAt(x, y) && [t('nbt_all') + '…', () => openData(x, y)], what && !walking && [t('tool_pick'), () => pickUp([x, y])], h_ !== undefined && [t('item_here'), () => drop(x, h_ + 1, y)], h_ !== undefined && [t('npc_here'), () => creatures(x, h_ + 1, y)], h_ !== undefined && !walking && [t('cut_here', h_), () => setCut(h_)], null, ...mapItems(x, y, true, h_).slice(1)].filter((i) => i || i === null)); };
  const startWalk = (x, y, h_) => { L.walkAt = [x + 0.5, h_ === undefined ? null : h_ + 1, y + 0.5]; L.walk = true; drawLive(); };

  /* the height of the cut */
  const cutText = h('b'), cutRange = h('input', {type: 'range', min: '-64', max: '320', 'aria-label': t('cut_height'), oninput: (e) => setCut(+e.target.value)}), cutBox = h('div', {class: 'cut', hidden: true}, h('button', {type: 'button', class: 'icon', title: t('cut_off'), 'aria-label': t('cut_off'), onclick: () => setCut(null)}, icon('close')), cutText, cutRange, h('div', {class: 'row nowrap'}, h('button', {type: 'button', class: 'icon', title: t('cut_up') + ' (E)', 'aria-label': t('cut_up'), onclick: () => moveCut(1)}, icon('up')), h('button', {type: 'button', class: 'icon', title: t('cut_down') + ' (Q)', 'aria-label': t('cut_down'), onclick: () => moveCut(-1)}, icon('down'))));
  function setCut(v) { L.cut = v === null ? null : Math.max(-2032, Math.min(2047, v)); if (v === null && L.where === 'cut') L.where = 'on'; cutBox.hidden = L.cut === null || walking; cutText.textContent = L.cut === null ? '' : L.cut; if (L.cut !== null) cutRange.value = String(L.cut); drawTools(); drawSide(); }
  const moveCut = (d) => { if (L.cut === null) { const v = groundAt(Math.floor(L.x), Math.floor(L.y)); setCut(v ? v.h : 64); } else setCut(L.cut + d); };

  /* pointer and keys */
  let lastAt = null; const ptr = new Map(), listen = (n, fn, o) => { if (!walking) cv.addEventListener(n, fn, o); }; let gap = 0, moved = 0, space = false;
  const cell = (at) => place(at).map(Math.floor);
  listen('pointerdown', (e) => {
    if (e.button === 2) return; cv.focus({preventScroll: true}); if (closedBy === e.timeStamp && L.tool !== 'hand') return; cv.setPointerCapture(e.pointerId); const at = point(e); if (!ptr.size) moved = closedBy === e.timeStamp ? 99 : 0; ptr.set(e.pointerId, at);
    if (ptr.size > 1) { if (drag && drag.kind === 'stroke') finish(); drag = {kind: 'pan'}; return; }
    const c = hover = cell(at), pan = L.tool === 'hand' || CARRY || e.button === 1 || space;
    if (pan) { drag = {kind: 'pan'}; box.classList.add('drag'); return; }
    if (L.tool === 'pick') { pickUp(c); drag = {kind: 'none'}; return; }
    if (L.tool === 'select' && pasting) { paste(c); drag = {kind: 'none'}; return; }
    if (L.tool === 'select' || L.shape === 'rect' || e.shiftKey) { picked = null; drag = {kind: 'rect', from: c, to: c}; return; }
    start(); drag = {kind: 'stroke', at: c}; cells(...c).forEach(([x, y]) => once(x, y));
  });
  listen('pointermove', (e) => {
    const p = point(e), was = ptr.get(e.pointerId); lastAt = p; hover = L.z ? cell(p) : null; if (hover) tell(hover); if (!was) return; ptr.set(e.pointerId, p);
    if (ptr.size === 2) { moved = 99; const [a, b] = [...ptr.values()], d = Math.hypot(a[0] - b[0], a[1] - b[1]); if (gap) zoom(d / gap, [(a[0] + b[0]) / 2, (a[1] + b[1]) / 2]); gap = d; return; }
    if (!drag) return;
    if (drag.kind === 'pan') { moved += Math.abs(p[0] - was[0]) + Math.abs(p[1] - was[1]); if (moved > 6) unfollow(); L.x -= (p[0] - was[0]) / L.z; L.y -= (p[1] - was[1]) / L.z; clampView(); } else if (drag.kind === 'rect') drag.to = hover; else if (drag.kind === 'stroke' && (hover[0] !== drag.at[0] || hover[1] !== drag.at[1])) { along(drag.at, hover, (x, y) => cells(x, y).forEach(([a, b]) => once(a, b))); drag.at = hover; }
  });
  const up = (e) => {
    const had = ptr.delete(e.pointerId); gap = 0; box.classList.remove('drag'); if (ptr.size) return; const d = drag; drag = null; if (!had || !d) return;
    if (d.kind === 'stroke') finish(); else if (d.kind === 'rect' && e.type === 'pointerup') { const r = area(d.from, d.to); if (L.tool === 'select') { picked = r; heightsFor(r); drawTools(); } else applyRect(r); } else if (d.kind === 'pan' && e.type === 'pointerup' && moved < 6 && (L.tool === 'hand' || CARRY)) openAt(e, point(e));
  };
  listen('pointerup', up); listen('pointercancel', up); listen('pointerleave', () => { if (!ptr.size) { hover = null; info.hidden = true; } });
  listen('wheel', (e) => { e.preventDefault(); zoom(Math.exp(-e.deltaY * (e.deltaMode ? 40 : 1) / 500), point(e)); }, {passive: false});
  listen('contextmenu', (e) => { e.preventDefault(); if (drag && drag.kind !== 'pan') return; ptr.clear(); drag = null; menuAt(e, point(e)); });
  listen('keydown', (e) => {
    const s = 120 / (L.z || 1), d = {ArrowLeft: [-s, 0], ArrowRight: [s, 0], ArrowUp: [0, -s], ArrowDown: [0, s], a: [-s, 0], d: [s, 0], w: [0, -s], s: [0, s]}[e.key], n = '12345678'.indexOf(e.key);
    if ((e.ctrlKey || e.metaKey) && 'zy'.includes(e.key.toLowerCase())) { e.preventDefault(); act(() => (e.key.toLowerCase() === 'z' && !e.shiftKey ? pen.back() : pen.again()))(); return; } if (e.ctrlKey || e.metaKey) return;
    if (d) { e.preventDefault(); unfollow(); L.x += d[0]; L.y += d[1]; clampView(); } else if (e.key === '+' || e.key === '=') zoomBy(1.4)(); else if (e.key === '-') zoomBy(1 / 1.4)(); else if (e.key === ' ') { e.preventDefault(); space = true; } else if (e.key === 'Escape') { pasting = false; picked = null; L.tool = 'hand'; drawTools(); } else if (n >= 0) tools.children[n].click(); else if (e.key === 'f') { e.preventDefault(); openFinder(); } else if (e.key === 'g') { e.preventDefault(); goTo(); } else if (e.key === 'm') flip('mini'); else if (e.key === 'l') flip('light'); else if (e.key === 'i') { e.preventDefault(); if (hover) act(async () => { const o = drag ? null : under(lastAt || [cv.width / 2, cv.height / 2]); if (o && o[0] === 'npc') await openCreatureData(o[1]); else if (o) await openPlayerData(o[1].name); else await openData(...hover); })(); } else if (e.key === 'h') showHeat(!TK.show); else if (e.key === 'c') { const s = hover && heatSpot(...hover); if (s) act(() => openCause(s, L.dim))(); else toast(t('tk_no_spot'), true); } else if (e.key === 'v') startWalk(Math.floor(L.x), Math.floor(L.y)); else if (e.key === 'e') moveCut(1); else if (e.key === 'q' && !e.altKey) moveCut(-1); else if (e.key === 'n') visit((found() || {at: 0}).at + 1); else if (e.key === 'Enter' || e.key === 't') { e.preventDefault(); if (!L.chat) flip('chat'); talkInput.focus(); }
  });
  listen('keyup', (e) => { if (e.key === ' ') space = false; });
  const tell = ([x, y]) => { const g = game(), v = land.column(x, y, L.cut); info.hidden = !g; if (!g) return; const l = v ? [...v.over.slice(0, 3).map((o) => o[1]), v.id].filter(Boolean).map((i) => lookOf(i).title) : [], h_ = v ? (v.over.length ? v.over[0][0] : v.y) : null; info.textContent = [`${x} ${h_ === null ? '' : h_ + ' '}${y}`, placeText(x, y, g, L.dim), [...new Set(l)].join(' / ')].filter(Boolean).join(' · '); };

  /* found things */
  const foundHere = () => { const f = found(); return f && f.list ? f.list.filter((c) => c.dim === L.dim) : []; };
  function marksFound(q, time) {
    const f = found(); if (!f || !f.list || !f.list.length) return; ctx.setTransform(q, 0, 0, q, cv.width / 2 - L.x * L.z, cv.height / 2 - L.y * L.z); const [x0, y0] = place([0, 0]), [x1, y1] = place([cv.width, cv.height]), l = foundHere().filter((c) => c.x > x0 - 4 && c.x < x1 + 1 && c.y > y0 - 3 && c.y < y1 + 1), pulse = 0.5 + Math.sin(time / 260) / 2, least_ = 9 * k() / L.z;
    const area_ = (c) => { const pad = Math.max(0.1, least_ - 0.5); return [(c.x - pad) * 16, (c.y - pad) * 16, (1 + 2 * pad) * 16, (1 + 2 * pad) * 16]; };
    if (L.dimmed) { ctx.fillStyle = 'rgb(4 8 16/.55)'; ctx.beginPath(); ctx.rect(x0 * 16, y0 * 16, (x1 - x0) * 16, (y1 - y0) * 16); for (const c of l) ctx.roundRect(...area_(c), 6); ctx.fill('evenodd'); }
    for (const c of l) {
      const a = area_(c), on = f.list[f.at] === c, grow = (on ? 5 : 3) * pulse / q; ctx.lineJoin = 'round'; ctx.strokeStyle = on ? 'rgb(255 255 255/.95)' : 'rgb(255 205 60/.95)'; ctx.shadowColor = '#ffc83c'; ctx.shadowBlur = 18 * pulse + 6; ctx.lineWidth = (on ? 3.5 : 2.5) * k() / q;
      ctx.beginPath(); ctx.roundRect(a[0] - grow, a[1] - grow, a[2] + 2 * grow, a[3] + 2 * grow, 5); ctx.stroke(); ctx.shadowBlur = 0;
    }
    if (l.length > 60) return; ctx.save(); ctx.setTransform(1, 0, 0, 1, 0, 0); ctx.imageSmoothingEnabled = false; const z = k(); ctx.font = `700 ${12 * z}px "Segoe UI",system-ui,sans-serif`; ctx.textAlign = 'left'; ctx.textBaseline = 'middle';
    for (const c of l) {
      const text = f.id ? '× ' + num(c.n) : c.name, tw = ctx.measureText(text).width, icon_ = f.id ? 22 * z : 0, w = tw + icon_ + 12 * z, a = area_(c), x = (a[0] + a[2] / 2) / 16, sx = (x - L.x) * L.z + cv.width / 2 - w / 2, sy = (a[1] / 16 - L.y) * L.z + cv.height / 2 - 33 * z;
      ctx.fillStyle = 'rgb(12 20 34/.92)'; ctx.strokeStyle = '#ffc83c'; ctx.lineWidth = 1.5 * z; ctx.beginPath(); ctx.roundRect(sx, sy, w, 25 * z, 5 * z); ctx.fill(); ctx.stroke(); if (f.id) drawItem(ctx, f.id, sx + 4 * z, sy + 2.5 * z, 20 * z); ctx.fillStyle = '#fff'; ctx.fillText(text, sx + icon_ + 6 * z, sy + 13 * z);
    }
    ctx.restore();
  }
  /** Points at the edge to the nearest found chests that are out of sight. */
  function arrows() {
    const f = found(); if (!f || !f.list) return; const z = k(), cx = cv.width / 2, cy = cv.height / 2, m = 30 * z, taken = [];
    for (const c of foundHere().map((o) => [Math.hypot(o.x - L.x, o.y - L.y), o]).sort((a, b) => a[0] - b[0])) {
      const dx = (c[1].x + 0.5 - L.x) * L.z, dy = (c[1].y + 0.5 - L.y) * L.z; if (Math.abs(dx) < cx && Math.abs(dy) < cy) continue; if (taken.length >= 6) break;
      const r = Math.min((cx - m) / Math.abs(dx || 1e-6), (cy - m) / Math.abs(dy || 1e-6)), x = cx + dx * r, y = cy + dy * r; if (taken.some(([a, b]) => Math.hypot(a - x, b - y) < 62 * z)) continue; taken.push([x, y]);
      ctx.save(); ctx.translate(x, y); ctx.rotate(Math.atan2(dy, dx)); ctx.fillStyle = '#ffc83c'; ctx.strokeStyle = 'rgb(0 0 0/.75)'; ctx.lineWidth = 2 * z; ctx.beginPath(); ctx.moveTo(14 * z, 0); ctx.lineTo(-7 * z, -10 * z); ctx.lineTo(-2 * z, 0); ctx.lineTo(-7 * z, 10 * z); ctx.closePath(); ctx.stroke(); ctx.fill(); ctx.restore();
      ctx.font = `600 ${11 * z}px "Segoe UI",system-ui,sans-serif`; ctx.textAlign = 'center'; ctx.textBaseline = 'middle'; ctx.lineWidth = 3 * z; ctx.strokeStyle = 'rgb(0 0 0/.85)'; const ux = x - Math.sign(dx) * (Math.abs(dx) * r > cx - m - 1 ? 26 * z : 0), uy = y - Math.sign(dy) * (Math.abs(dy) * r > cy - m - 1 ? 20 * z : 0); ctx.strokeText(num(Math.round(c[0])), ux, uy); ctx.fillStyle = '#fff'; ctx.fillText(num(Math.round(c[0])), ux, uy);
    }
  }
  const results = h('div', {class: 'found'}), field_ = h('div', {class: 'grow'}), finder = h('div', {class: 'finder', hidden: true}, h('div', {class: 'row nowrap finder-head'}, field_, h('button', {type: 'button', class: 'icon', title: t('dim_rest'), 'aria-label': t('dim_rest'), 'aria-pressed': String(L.dimmed), onclick: (e) => { flip('dimmed'); e.currentTarget.setAttribute('aria-pressed', String(L.dimmed)); }}, icon('bulb')), h('button', {type: 'button', class: 'icon', title: t('close'), 'aria-label': t('close'), onclick: () => { L.finder = false; seek(null); showFinder(); cv.focus({preventScroll: true}); }}, icon('close'))), results);
  finder.addEventListener('keydown', (e) => { if (e.key === 'Escape') { L.finder = false; seek(null); showFinder(); cv.focus({preventScroll: true}); } });
  const drawFound = () => { const l = results.querySelector('.found-list'), at = l ? l.scrollTop : 0; if (found()) { if (!L.finder) { L.finder = true; showFinder(); } } if (field_.firstChild) field_.firstChild.say((found() || {name: ''}).name); results.replaceChildren(...foundList()); const n = results.querySelector('.found-list'); if (n) { n.scrollTop = at; const on = n.querySelector('.on'); if (on && (on.offsetTop < n.scrollTop || on.offsetTop + on.offsetHeight > n.scrollTop + n.clientHeight)) n.scrollTop = on.offsetTop - 60; } };
  function showFinder(focus) {
    finder.hidden = !L.finder; if (!L.finder) { field_.replaceChildren(); drawSide(); return; }
    if (!field_.firstChild) field_.append(itemSearch({words: true, value: (found() || {name: ''}).name, pick: (q) => { seek(q).catch(report); }, clear: () => { if (found()) seek(null); }}));
    drawFound(); drawSide(); if (focus) { const i = field_.firstChild.input; i.focus(); i.select(); }
  }

  /* buttons on the right */
  const side = h('div', {class: 'side-tools', role: 'toolbar', 'aria-label': t('view_tools')});
  const flip = (key) => { L[key] = !L[key]; keepLook(); drawSide(); if (key === 'light') lightBox.checked = L.light; };
  function drawSide() {
    const b = (name, label, on, fn) => h('button', {type: 'button', class: 'tool', title: label, 'aria-label': label, 'aria-pressed': on === null ? null : String(!!on), onclick: fn}, icon(name));
    side.replaceChildren(...[b('search', t('find_thing') + ' (F)', L.finder, () => { if (L.finder) { L.finder = false; seek(null); showFinder(); } else openFinder(); }), b('target', t('go_to') + ' (G)', null, goTo), b('chat', t('chat') + ' (T)', L.chat, () => flip('chat')), b('map', t('minimap') + ' (M)', L.mini, () => flip('mini')), b('access', t('claims_layer'), null, () => { M.claims = true; showOnMap(L.x, L.y, L.dim); }), walking ? null : b('box', t('chests_layer'), L.chests, () => { flip('chests'); }), b('ticks', t('ticks') + ' (H)', TK.show, () => showHeat(!TK.show)), b('bulb', t('light_as_game') + ' (L)', L.light, () => flip('light')), walking ? null : b('layers', t('cut_height') + ' (Q, E)', L.cut !== null, () => (L.cut === null ? moveCut(0) : setCut(null))), b('walk', t(walking ? 'walk_end' : 'walk_start') + ' (V)', walking, () => { if (walking) { L.walk = false; drawLive(); } else startWalk(Math.floor(L.x), Math.floor(L.y)); }), b(isFull() ? 'unfull' : 'full', t(isFull() ? 'pn_unfull' : 'fullscreen'), null, toggleFull)].filter(Boolean));
    talk.hidden = !L.chat; mini.hidden = !L.mini;
  }
  /** Places worth a look: people, residents, the spawn point or any place by numbers. */
  function goTo(e) {
    const g = game(), r = side.children[1].getBoundingClientRect(), to = (p) => () => watchAt(p.x, p.y, '', p.dim || OVERWORLD, p.h), at = {clientX: r.left - 240, clientY: r.top}; if (!g) return;
    popup(at, [t('go_to'), ...g.players.map((p) => [p.name, () => watchAt(p.x, p.y, p.name, p.dim, p.h)]), g.players.length ? null : false, [t('spawn_point'), to({x: g.spawnX, y: g.spawnY, h: g.spawnH})], ...g.bosses.map((b) => [b.name, to(b)]),
      [t('residents') + '…', async () => { const d = of().residents = await sapi('world/residents'); popup(at, [t('residents'), ...d.slice(0, 60).map((n) => [n.name, to(n)]), ...(d.length ? [] : [t('no_residents')])]); }],
      [t('coordinates') + '…', async () => { const d = await ask({title: t('coordinates'), ok: t('go_there'), fields: h('div', {class: 'pair'}, number('x', 'X', Math.round(L.x), -3e7, 3e7), number('y', 'Z', Math.round(L.y), -3e7, 3e7))}); if (d) watchAt(+d.x, +d.y, '', L.dim); }]].filter((x) => x !== false));
  }

  /* chat over the game */
  const talkLines = h('div', {class: 'talk-lines'}), talkInput = h('input', {type: 'text', placeholder: t('message'), 'aria-label': t('message'), maxlength: '400', autocomplete: 'off', onkeydown: (e) => { if (e.key === 'Escape') { e.stopPropagation(); cv.focus({preventScroll: true}); } }});
  const talk = h('form', {class: 'talk', onsubmit: async (e) => { e.preventDefault(); const text = talkInput.value.trim(); if (!text) { cv.focus({preventScroll: true}); return; } try { await sapi('chat', {text}); talkInput.value = ''; } catch (x) { report(x); } }}, talkLines, h('div', {class: 'row nowrap'}, talkInput, h('button', {type: 'submit', class: 'btn small go'}, t('send'))));
  const hear = (m) => { const end = talkLines.scrollTop + talkLines.clientHeight > talkLines.scrollHeight - 30; talkLines.append(chatLine(m)); while (talkLines.children.length > 80) talkLines.firstChild.remove(); if (end) talkLines.scrollTop = talkLines.scrollHeight; };
  const fillTalk = async () => { try { await loadChat(); } catch (e) { return; } if (dead) return; talkLines.replaceChildren(...of(id).chat.slice(-40).map(chatLine)); talkLines.scrollTop = talkLines.scrollHeight; };

  /* the small map */
  const mv = h('canvas', {'aria-label': t('minimap')}), mini = h('div', {class: 'minimap'}, mv), mx = mv.getContext('2d'), small = {drawn: 0};
  const miniScale = () => mv.width / 360 * L.miniZ;
  function drawMini(time) {
    if (!L.mini || time - small.drawn < (held ? 15 : 100) || !mv.clientWidth) return; small.drawn = time; const z = k(), w = Math.round(mv.clientWidth * z), hh = Math.round(mv.clientHeight * z), g = game(); if (mv.width !== w || mv.height !== hh) { mv.width = w; mv.height = hh; }
    const s = miniScale(), at = (x, y) => [w / 2 + (x - L.x) * s, hh / 2 + (y - L.y) * s]; mx.fillStyle = '#0b1210'; mx.fillRect(0, 0, w, hh);
    drawRegions(mx, w, hh, s);
    const dot = (x, y, c, r) => { const [a, b] = at(x, y).map((v, i) => Math.max(r * z, Math.min((i ? hh : w) - r * z, v))); mx.beginPath(); mx.arc(a, b, r * z, 0, 7); mx.fillStyle = c; mx.fill(); mx.lineWidth = z; mx.strokeStyle = '#000'; mx.stroke(); }, f = found();
    mx.strokeStyle = 'rgb(255 255 255/.8)'; mx.lineWidth = z; const [a, b] = at(L.x - cv.width / 2 / L.z, L.y - cv.height / 2 / L.z); if (!walking) mx.strokeRect(a, b, cv.width / L.z * s, cv.height / L.z * s);
    if (f) for (const c of foundHere()) { const [p, q] = at(c.x + 1, c.y + 1); if (p > 0 && q > 0 && p < w && q < hh) dot(c.x + 1, c.y + 1, '#ffc83c', 3); } if (L.dim === OVERWORLD) dot(g.spawnX, g.spawnY, '#f0b429', 2.5); for (const b_ of g.bosses) dot(b_.x, b_.y, '#ff4b3e', 5); for (const p of players_()) dot(p.x, p.y, nameColour(p.name), 4); if (walking) walk.arrow(mx, w / 2, hh / 2, z);
  }
  // Any button drags the map, a click jumps there and a click of the right button opens the same menu as the big view.
  let held = null; const miniAt = (e) => { const r = mv.getBoundingClientRect(), s = miniScale() * r.width / mv.width; return {s, x: L.x + (e.clientX - r.left - r.width / 2) / s, y: L.y + (e.clientY - r.top - r.height / 2) / s}; };
  mv.addEventListener('pointerdown', (e) => { e.preventDefault(); if (closedBy === e.timeStamp && e.button === 0) return; mv.setPointerCapture(e.pointerId); held = {x: e.clientX, y: e.clientY, button: e.button, moved: false}; });
  mv.addEventListener('pointermove', (e) => { if (!held) return; const dx = e.clientX - held.x, dy = e.clientY - held.y; if (!held.moved && Math.hypot(dx, dy) < 4) return; if (!held.moved) { held.moved = true; unfollow(); mini.classList.add('drag'); } const s = miniAt(e).s; if (!walking) { L.x -= dx / s; L.y -= dy / s; } held.x = e.clientX; held.y = e.clientY; clampView(); soon(); });
  mv.addEventListener('pointerup', (e) => { const d = held; held = null; mini.classList.remove('drag'); if (!d || d.moved) return; const p = miniAt(e), x = Math.floor(p.x), y = Math.floor(p.y); if (CARRY && d.button === 0) { const v = groundAt(x, y); act(() => putDown(x, y, L.dim, v ? v.h + 1 : undefined))(); } else if (d.button === 2) { const q = players_().find((o) => Math.hypot(o.x - p.x, o.y - p.y) * p.s < 8); if (q) popup(e, playerItems(q)); else menuOf(e, x, y, topAt(x, y)); } else if (walking) walk.jump(p.x, p.y); else { unfollow(); L.x = p.x; L.y = p.y; clampView(); soon(); } });
  mv.addEventListener('pointercancel', () => { held = null; mini.classList.remove('drag'); });
  mini.addEventListener('contextmenu', (e) => e.preventDefault());
  mv.addEventListener('wheel', (e) => { e.preventDefault(); L.miniZ = Math.max(0.1, Math.min(6, L.miniZ * Math.exp(-e.deltaY * (e.deltaMode ? 40 : 1) / 500))); }, {passive: false});

  /* bosses and the player who is followed */
  const bosses = h('div', {class: 'boss-bars'}), hud = h('div', {class: 'hud', hidden: true}); let hudOf = '', hudParts = null;
  const drawBosses = (g) => bosses.replaceChildren(...g.bosses.slice(0, 4).map((b) => h('button', {type: 'button', title: t('go_there'), onclick: () => watchAt(b.x, b.y, '', b.dim || L.dim, b.h)}, h('b', {}, b.name), lifeBar(b.life, b.lifeMax))));
  function drawHud(g) {
    const p = L.follow && g.players.find((x) => x.name === L.follow); hud.hidden = !p; if (!p) { hudOf = ''; return; }
    const now = () => game() && game().players.find((x) => x.name === hudOf);
    if (hudOf !== p.name) {
      hudOf = p.name; hudParts = {held: h('div', {class: 'hud-held'}), id: -1, bars: h('div', {class: 'hud-bars'}), place: h('div', {class: 'soft'})};
      const b = (name, label, fn, cls) => h('button', {type: 'button', class: 'icon ' + (cls || ''), title: label, 'aria-label': label, onclick: act(async () => { const x = now(); if (x) await fn(x); })}, icon(name));
      hud.replaceChildren(hudParts.held, h('div', {class: 'grow hud-who'}, h('b', {}, p.name), hudParts.bars, hudParts.place), h('div', {class: 'acts'}, b('box', t('inventory'), players.inventory), b('gift', t('give'), players.give), b('heart', t('heal'), (x) => doAction('heal', {...who(x), value: Math.max(1, x.lifeMax)}, 'healed')), b('chat', t('write'), async (x) => { of().chatTo = x.id + ':' + x.name; openPanel('chat'); }), more(() => { const x = now(); return x ? playerItems(x) : []; }), b('close', t('follow_stop'), stopFollow)));
    }
    hudParts.bars.replaceChildren(p.dead ? h('span', {class: 'tag bad'}, t('dead')) : lifeBar(p.life, p.lifeMax), p.manaMax ? lifeBar(p.mana, p.manaMax, 'mana') : '');
    hudParts.place.textContent = [heldName(p.held), `${Math.round(p.x)} ${Math.round(p.h)} ${Math.round(p.y)}`, placeText(p.x, p.y, g, p.dim)].filter(Boolean).join(' · ');
    if (p.held !== hudParts.id) { hudParts.id = p.held; hudParts.held.replaceChildren(p.held && library() ? slot({id: p.held, n: 1}, null) : ''); }
  }

  /* the bar above */
  const follow = h('select', {'aria-label': t('follow'), onchange: (e) => { L.follow = e.target.value; if (L.follow) { L.tool = 'hand'; drawTools(); } live(true); }}); let people = '';
  const unfollow = () => { if (!L.follow) return; L.follow = ''; follow.value = ''; hud.hidden = true; hudOf = ''; };
  const live = (force) => { const g = game(); if (!g || dead) return; drawBosses(g); drawHud(g); const l = g.players.map((p) => p.name).join('\n'); if (l === people && follow.options.length && !force) { if (follow.value !== L.follow) follow.value = L.follow; return; } people = l; follow.replaceChildren(h('option', {value: ''}, t('follow_none')), ...g.players.map((p) => h('option', {value: p.name}, p.name))); if (L.follow && !g.players.some((p) => p.name === L.follow)) unfollow(); follow.value = L.follow; };
  const goal = () => {
    if (!cv.width) return; if (L.goal && L.goal[2] !== L.dim) { L.dim = L.goal[2]; drawLive(); return; }
    if (L.goal) { const [x, y, , h_] = L.goal; L.goal = null; L.x = x; L.y = y; L.z = Math.max(L.z, 16 * k()); if (h_ !== undefined && L.cut !== null) setCut(Math.floor(h_) + 1); if (walking) walk.jump(x, y, h_); live(true); }
    if (!L.z) { const g = game() || g0, p = g.players.find((q) => q.dim === L.dim); L.z = 16 * k(); if (p) { L.x = p.x; L.y = p.y; } else if (L.dim === OVERWORLD) { L.x = g.spawnX; L.y = g.spawnY; } } clampView(); soon();
  };
  const which = h('select', {'aria-label': t('dimension'), onchange: (e) => { const was = L.dim; L.dim = e.target.value; L.follow = ''; L.cut = null; const f = {'minecraft:the_nether': 8}; const a = (f[was] || 1) / (f[L.dim] || 1); L.x *= a; L.y *= a; if (L.dim.includes('nether')) L.cut = 100; if (L.dim === 'minecraft:the_end') { L.x = L.y = 0; } drawLive(); }}, h('option', {value: L.dim}, dimName(L.dim)));
  const check = (key, text, then) => h('label', {class: 'row nowrap'}, h('input', {type: 'checkbox', checked: L[key], onchange: (e) => { L[key] = e.target.checked; keepLook(); if (then) then(); }}), t(text)), lightLabel = check('light', 'light_as_game', () => drawSide()), lightBox = lightLabel.querySelector('input'); lightLabel.title = t('light_help');
  const look = new ResizeObserver(() => { const z = k(); cv.width = Math.round(box.clientWidth * z); cv.height = Math.round(box.clientHeight * z); talkLines.scrollTop = talkLines.scrollHeight; goal(); }); look.observe(box);
  let wokeAt = 0; const wake = () => { wokeAt++; }; pen.done = drawTools;
  const reminder = h('div'), bar = h('div', {class: 'bar', id: 'live-bar'}, h('h2', {}, t('live')), which, h('label', {class: 'row nowrap'}, t('follow'), follow), h('div', {class: 'grow'}), button([icon('walk'), h('span', {}, t(walking ? 'walk_end' : 'walk_start'))], () => { if (walking) { L.walk = false; drawLive(); } else startWalk(Math.floor(L.x), Math.floor(L.y)); }, 'small with-icon ' + (walking ? '' : 'go')), check('names', 'names'), lightLabel, walking ? null : check('grid', 'grid'), button([icon('admins'), h('span', {}, t('pn_title'))], togglePanel, 'small with-icon', {title: 'Alt+Q'}), button(t('live_message'), act(liveMessage), 'small'), more(() => [t('live'), [t('live_save'), async () => { await sapi('worlds', {action: 'save'}); refresh(); toast(t('world_saved')); }], [t('live_reload'), reloadLive], [t('live_keys'), () => ask({title: t('live_keys'), ok: t('close'), only: true, fields: facts(walking ? walkHelp() : KEYS_HELP.map(([key, what]) => [key, t(what)]))})], [t('controls'), () => (walk ? walk.settings() : controlsWindow())]]));
  sizable(finder, 'finder', 'left bottom', [300, 200], t('resize')); sizable(talk, 'talk', 'right top', [240, 110], t('resize')); sizable(mini, 'mini', 'left top', [140, 90], t('resize'));
  const rooms = new ResizeObserver(() => { box.style.setProperty('--mini', mini.offsetWidth + 'px'); box.style.setProperty('--tools', tools.offsetHeight + 'px'); }); rooms.observe(mini); rooms.observe(tools);
  const legend = h('div', {class: 'heat-legend', hidden: true}), heat = () => { legend.hidden = !TK.show; legend.replaceChildren(...heatLegend(heat).filter(Boolean)); drawSide(); };
  box.append(cutBox, legend, side, finder, mini, talk, hud, bosses);
  const walk = walking ? new Walk({cv, box, land, pen, edit, note, menuOf, keepsThings, openData, heatSpot, openChest: (x, h_, y) => openChest(x, h_, y, L.dim), openSign, residentItems, say: () => { if (!L.chat) flip('chat'); talkInput.focus(); }, leave: () => { L.walk = false; drawLive(); }}) : null;
  PIC.wake.add(wake); L.page = {goal, live, found: drawFound, finder: showFinder, chat: hear, full: drawSide, heat}; live(); drawTools(); heat(); if (TK.show) loadTicks().then(() => { if (!dead) heat(); }).catch(() => {}); setCut(L.cut); if (found()) L.finder = true; showFinder(); fillTalk();
  loadLibrary().catch((e) => { toast(e.message, true); }).then(() => { if (dead) return; ready = true; for (const c of land.chunks.values()) c.dirty = true; reminder.replaceChildren(...[picturesNote()].filter(Boolean)); drawTools(); goal(); loadRegions(); loadTiles(); loadScene(); render(); });
  L.destroy = () => { dead = true; clearInterval(regionTimer); if (pen.wait.size) pen.send(); clearTimeout(tileTimer); cancelAnimationFrame(frameAsked); look.disconnect(); rooms.disconnect(); PIC.wake.delete(wake); if (walk) walk.close(); if (L.page && L.page.goal === goal) L.page = null; for (const c of land.chunks.values()) { c.cv = c.shineCv = null; c.px = 0; } };
  return [bar, reminder, box];
}
