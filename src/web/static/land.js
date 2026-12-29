'use strict';
/* The world in this browser: chunks with their blocks, shared by the view from above and the walk. */

/** All states of blocks that were seen: a text such as minecraft:oak_log[axis=y] gets a number. */
const STATES = {list: ['minecraft:air'], of: new Map([['minecraft:air', 0]]), look: [], lib: null};
function stateId(s) { let n = STATES.of.get(s); if (n === undefined) { n = STATES.list.length; STATES.list.push(s); STATES.of.set(s, n); } return n; }
const blockName = (s) => s.split('[')[0];
const propsOf = (s) => { const i = s.indexOf('['); return i < 0 ? {} : Object.fromEntries(s.slice(i + 1, -1).split(',').map((x) => x.split('='))); };
const withProps = (name, p) => { const l = Object.keys(p).sort().map((k) => k + '=' + p[k]); return name + (l.length ? '[' + l.join(',') + ']' : ''); };
const TINTS = {grass: '#79b84c', leaves: '#59a030', water: '#3f76e4'};
const NOTHING = new Set(['minecraft:air', 'minecraft:cave_air', 'minecraft:void_air', 'minecraft:light', 'minecraft:barrier', 'minecraft:structure_void', 'minecraft:moving_piston']);
const LIQUIDS = {'minecraft:water': 1, 'minecraft:lava': 2, 'minecraft:bubble_column': 1};
const FACES = {north: 0, south: 1, west: 2, east: 3};
/** Edges of a part of a block in sixteenths, turned from the north to another side. */
const turned = (b, facing) => { const [x0, y0, z0, x1, y1, z1] = b; return facing === 'south' ? [16 - x1, y0, 16 - z1, 16 - x0, y1, 16 - z0] : facing === 'west' ? [z0, y0, 16 - x1, z1, y1, 16 - x0] : facing === 'east' ? [16 - z1, y0, x0, 16 - z0, y1, x1] : b; };
/** Parts of blocks whose shape depends on their state. The library knows only one shape for each block. */
function partsOf(name, p) {
  if (/_slab$/.test(name) && p.type) return p.type === 'double' ? null : p.type === 'top' ? [[0, 8, 0, 16, 16, 16]] : [[0, 0, 0, 16, 8, 16]];
  if (/_stairs$/.test(name) && p.facing) {
    const up = p.half === 'top', y = up ? [0, 8] : [8, 16], out = [up ? [0, 8, 0, 16, 16, 16] : [0, 0, 0, 16, 8, 16]], corner = (b) => out.push(turned(b, p.facing));
    if (p.shape === 'outer_left') corner([0, y[0], 0, 8, y[1], 8]); else if (p.shape === 'outer_right') corner([8, y[0], 0, 16, y[1], 8]); else { corner([0, y[0], 0, 16, y[1], 8]); if (p.shape === 'inner_left') corner([0, y[0], 8, 8, y[1], 16]); if (p.shape === 'inner_right') corner([8, y[0], 8, 16, y[1], 16]); }
    return out;
  }
  if (name === 'minecraft:snow') return [[0, 0, 0, 16, 2 * (+p.layers || 1), 16]];
  if (/_carpet$/.test(name)) return [[0, 0, 0, 16, 1, 16]];
  if (/_door$/.test(name) && p.facing) { const way = p.open === 'true' ? {north: ['west', 'east'], south: ['east', 'west'], west: ['south', 'north'], east: ['north', 'south']}[p.facing][p.hinge === 'right' ? 0 : 1] : p.facing; return [turned([0, 0, 13, 16, 16, 16], way)]; }
  if (/_trapdoor$/.test(name) && p.facing) return p.open === 'true' ? [turned([0, 0, 13, 16, 16, 16], p.facing)] : [p.half === 'top' ? [0, 13, 0, 16, 16, 16] : [0, 0, 0, 16, 3, 16]];
  if (/_fence_gate$/.test(name) && p.facing) return p.open === 'true' ? [turned([0, 5, 7, 2, 16, 16], p.facing), turned([14, 5, 7, 16, 16, 16], p.facing)] : [turned([0, 5, 7, 16, 16, 9], p.facing)];
  if (/_(fence|wall|pane)$|:iron_bars$|:glass_pane$/.test(name) && p.north !== undefined) {
    const wall = /_wall$/.test(name), a = wall ? 5 : /_fence$/.test(name) ? 7 : 7, b = 16 - a, top = wall ? 14 : 16, on = (v) => v !== 'false' && v !== 'none', post = wall ? [4, 0, 4, 12, 16, 12] : /_fence$/.test(name) ? [6, 0, 6, 10, 16, 10] : [7, 0, 7, 9, 16, 9], out = wall && p.up === 'false' ? [] : [post];
    if (on(p.north)) out.push([a, 0, 0, b, top, 8]); if (on(p.south)) out.push([a, 0, 8, b, top, 16]); if (on(p.west)) out.push([0, 0, a, 8, top, b]); if (on(p.east)) out.push([8, 0, a, 16, top, b]); return out.length ? out : [post];
  }
  if (/^minecraft:(wall_torch|redstone_wall_torch|soul_wall_torch)$/.test(name) && p.facing) return [turned([7, 3, 12, 9, 13, 14], p.facing)];
  return undefined;
}
/** Everything about one state that drawing and walking need. */
function lookOf(id) {
  const l = library(); if (STATES.lib !== l) { STATES.lib = l; STATES.look = []; }
  let v = STATES.look[id]; if (v) return v;
  const s = STATES.list[id], name = blockName(s), p = propsOf(s), b = (l && l.blocks[name]) || null, liquid = LIQUIDS[name] || (b && b.k === 4 ? 1 : 0);
  v = {id, name, props: p, none: NOTHING.has(name) || !!b && b.k === 3 && !b.w, liquid, wet: liquid === 1 || p.waterlogged === 'true' || /^minecraft:(kelp|kelp_plant|seagrass|tall_seagrass)$/.test(name), plant: !!b && b.k === 1, clear: !!b && !!b.a || !!liquid, tiles: b ? b.t : [-1, -1, -1], colour: b ? b.c : guessed(name), side: b ? b.s || b.c : guessed(name), tint: b && b.i ? TINTS[b.i] : liquid === 1 ? TINTS.water : '', keeps: !!b && !!b.w, title: b ? b.n : name.replace(/^minecraft:/, '').replaceAll('_', ' '), parts: null, axis: p.axis || '', level: liquid && p.level && +p.level < 8 ? 14 - 1.75 * +p.level : 14};
  if (b && !v.none && !v.plant && !liquid) { const parts = partsOf(name, p); v.parts = parts === undefined ? (b.k === 2 && b.b ? [b.b] : null) : parts; }
  v.whole = !v.none && !v.plant && !v.liquid && !v.parts; v.solid = v.whole && !v.clear; v.walk = v.none || v.plant || !!v.liquid || /_(button|sign|banner|torch|rail|carpet|pressure_plate)$|:(rail|torch|redstone_wire|tripwire|ladder|vine|lever|snow)$/.test(name);
  if (/(_door|_fence_gate|_trapdoor)$/.test(name) && p.open === 'true') v.walk = true;
  STATES.look[id] = v; if (v.solid && typeof shapeOf === 'function') shapeOf(v); return v;
}
const guessed = (name) => { let n = 7; for (const c of name) n = (n * 31 + c.charCodeAt(0)) >>> 0; return hex(0x505050 + (n & 0x3f3f3f)); };

/** Chunks of one dimension of one instance. */
class Land {
  constructor(server, dim) { Object.assign(this, {server, dim, chunks: new Map(), busy: false, dead: false, waits: new Map(), next: 1, heard: new Set(), problem: '', old: false, workers: []}); }
  worker() {
    if (this.workers.length < Math.max(1, Math.min(4, (navigator.hardwareConcurrency || 4) - 2))) { const w = new Worker('chunkwork.js'); w.load = 0; w.onmessage = (e) => { w.load--; const f = this.waits.get(e.data.id); this.waits.delete(e.data.id); if (f) f(e.data); }; w.onerror = () => { for (const f of this.waits.values()) f({error: 'worker'}); this.waits.clear(); }; this.workers.push(w); return w; }
    return this.workers.reduce((a, b) => (b.load < a.load ? b : a));
  }
  key(cx, cz) { return (cx + 2097152) * 4194304 + cz + 2097152; }
  chunk(cx, cz) { return this.chunks.get(this.key(cx, cz)); }
  /** The number of the state of a block; -1 where nothing is known. */
  get(x, y, z) { const c = this.chunk(x >> 4, z >> 4); if (!c || !c.ready) return -1; const s = c.secs.get(y >> 4); if (!s) return 0; return s.at ? s.pal[s.at[(y & 15) << 8 | (z & 15) << 4 | x & 15]] : s.pal[0]; }
  /** Light of a place: from the sky and from lamps, 0 to 15. */
  sky(x, y, z) { const c = this.chunk(x >> 4, z >> 4); if (!c || !c.ready) return 15; const s = c.secs.get(y >> 4); if (!s || !s.sky) return y > c.dark ? 15 : 0; const i = (y & 15) << 8 | (z & 15) << 4 | x & 15, b = s.sky[i >> 1]; return i & 1 ? b >> 4 & 15 : b & 15; }
  lamp(x, y, z) { const c = this.chunk(x >> 4, z >> 4), s = c && c.ready && c.secs.get(y >> 4); if (!s || !s.lamp) return 0; const i = (y & 15) << 8 | (z & 15) << 4 | x & 15, b = s.lamp[i >> 1]; return i & 1 ? b >> 4 & 15 : b & 15; }
  /** Changes a block only here. The game gets it by its own way. */
  set(x, y, z, id) {
    const c = this.chunk(x >> 4, z >> 4); if (!c || !c.ready) return false; let s = c.secs.get(y >> 4);
    if (!s) { if (!id) return true; c.secs.set(y >> 4, s = {pal: [0], at: null, sky: null, lamp: null}); this.measure(c); }
    if (!s.at) { s.at = new Uint16Array(4096); s.pal = [s.pal[0]]; } let n = s.pal.indexOf(id); if (n < 0) { n = s.pal.length; s.pal.push(id); }
    s.at[(y & 15) << 8 | (z & 15) << 4 | x & 15] = n; this.changed(x >> 4, z >> 4, y >> 4, x & 15, z & 15); c.mine = performance.now(); return true;
  }
  /** Tells those who draw, neighbours too when the block lies at the edge. */
  changed(cx, cz, sy, ix = 0, iz = 0) { for (let i = -1; i < 2; i++) for (let j = -1; j < 2; j++) { if (i < 0 && ix > 1 || i > 0 && ix < 14 && ix !== 0 || j < 0 && iz > 1 || j > 0 && iz < 14 && iz !== 0) continue; const c = this.chunk(cx + i, cz + j); if (c) { c.rev++; c.dirty = true; } } for (const f of this.heard) f(cx, cz, sy); }
  measure(c) { let top = -99, low = 99, dark = -999; for (const [y, s] of c.secs) { if (s.at || s.pal[0]) { top = Math.max(top, y); low = Math.min(low, y); } if (s.sky) dark = Math.max(dark, y * 16 + 15); } if (dark === -999) dark = -2000; c.top = top * 16 + 15; c.low = low * 16; c.dark = dark; }
  async put(cx, cz, stamp, kind, data) {
    const k = this.key(cx, cz); let c = this.chunks.get(k); if (!c) this.chunks.set(k, c = {cx, cz, rev: 0, dirty: true, secs: new Map(), ready: false, stamp: 0, mine: 0, top: 0, low: 0, dark: 0, boxes: []});
    c.asked = performance.now(); if (!kind) { c.none = true; c.stamp = stamp; return; }
    const id = this.next++, w = this.worker(); w.load++; const r = await new Promise((ok) => { this.waits.set(id, ok); w.postMessage({id, kind, data}, [data]); });
    if (this.dead || r.error) return; if (c.mine && performance.now() - c.mine < 25000 && c.ready) return; // strokes of the user are newer than the file
    if (r.old) this.old = true;
    c.secs = new Map(r.list.map((s) => [s.y, {pal: s.names.map(stateId), at: s.at, sky: s.sky, lamp: s.lamp}])); c.boxes = r.boxes; c.ready = true; c.none = false; c.stamp = stamp; c.mine = 0; this.measure(c); this.changed(cx, cz, null);
  }
  /** Asks the server for chunks that are new or have changed since the last time. */
  async load(list, save) {
    if (this.busy || this.dead || !list.length || Date.now() < (this.rest || 0)) return false; this.busy = true;
    try {
      const r = await fetch(`api/server/${this.server}/world/chunks`, {method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify({dim: this.dim, save: !!save, chunks: list.map(([x, z]) => [x, z, (this.chunk(x, z) || {stamp: 0}).stamp])})});
      if (!r.ok) throw new ApiError(errorText(await r.json().catch(() => ({error: 'network'})))); const b = await r.arrayBuffer(), v = new DataView(b), works = [], got = new Set();
      for (let at = 0; at + 17 <= b.byteLength;) { const cx = v.getInt32(at, true), cz = v.getInt32(at + 4, true), stamp = v.getUint32(at + 8, true), n = v.getUint32(at + 12, true), kind = v.getUint8(at + 16); at += 17; got.add(cx + ',' + cz); works.push(this.put(cx, cz, stamp, kind, b.slice(at, at + n))); at += n; }
      for (const [x, z] of list) { const c = this.chunk(x, z); if (c) c.asked = performance.now(); }
      await Promise.all(works); this.problem = ''; return works.length > 0;
    } catch (e) { this.problem = e.message; this.rest = Date.now() + 3000; if (!(e instanceof ApiError)) console.error(e); return false; } finally { this.busy = false; }
  }
  /** Forgets chunks far from a place when there are too many. */
  thin(cx, cz, most) { if (this.chunks.size <= most) return; const l = [...this.chunks.entries()].map(([k, c]) => [Math.max(Math.abs(c.cx - cx), Math.abs(c.cz - cz)), k]).sort((a, b) => b[0] - a[0]); for (const [, k] of l.slice(0, this.chunks.size - Math.floor(most * 0.8))) this.chunks.delete(k); }
  /** The highest block of a column at or under a height, through everything that a view from above passes. */
  column(x, z, cut) {
    const c = this.chunk(x >> 4, z >> 4); if (!c || !c.ready) return null; const over = []; let y = Math.min(c.top, cut === null ? 9999 : cut);
    for (; y >= c.low; y--) {
      const s = c.secs.get(y >> 4); if (!s || !s.at && lookOf(s.pal[0]).none) { y = (y >> 4) * 16; continue; }
      const id = s.at ? s.pal[s.at[(y & 15) << 8 | (z & 15) << 4 | x & 15]] : s.pal[0], k = lookOf(id); if (k.none) continue;
      if (k.solid) return {y, id, over}; if (over.length < 24) over.push([y, id]);
    }
    return over.length ? {y: over.at(-1)[0], id: over.at(-1)[1], over: over.slice(0, -1)} : {y: c.low - 1, id: 0, over};
  }
  close() { this.dead = true; for (const w of this.workers) w.terminate(); this.waits.clear(); this.heard.clear(); }
}

/* ---- changes on their way to the game ---- */
/** Collects strokes, sends them and remembers how to take them back. */
class Pen {
  constructor(land) { Object.assign(this, {land, undo: [], redo: [], stroke: null, wait: new Map(), timer: 0, busy: null, done: () => {}}); }
  begin() { this.stroke = new Map(); }
  end() { const s = this.stroke; this.stroke = null; if (s && s.size) { this.undo.push(s); if (this.undo.length > 60) this.undo.shift(); this.redo = []; this.done(); } }
  /** Puts a state on a place. It is seen here at once. */
  put(x, y, z, state) {
    const was = this.land.get(x, y, z); if (was < 0) return false; const id = stateId(state); if (id === was) return false; const key = [x, y, z].join();
    if (this.stroke && !this.stroke.has(key)) this.stroke.set(key, STATES.list[was]); this.land.set(x, y, z, id); this.wait.set(key, state); if (!this.timer) this.timer = setTimeout(() => this.send(), 160); return true;
  }
  /** One change with its own way back. */
  one(x, y, z, state) { this.begin(); const ok = this.put(x, y, z, state); this.end(); return ok; }
  async send() {
    this.timer = 0; if (this.busy) { this.timer = setTimeout(() => this.send(), 100); return; } const list = [...this.wait]; this.wait = new Map(); if (!list.length) return;
    this.busy = (async () => {
      for (let i = 0; i < list.length; i += 8000) {
        const names = [], at = new Map(), c = list.slice(i, i + 8000).map(([k, s]) => { let n = at.get(s); if (n === undefined) { n = names.length; names.push(s); at.set(s, n); } return [...k.split(',').map(Number), n]; });
        await api(`server/${this.land.server}/world/edit`, {action: 'blocks', dim: this.land.dim, s: names, c});
      }
    })();
    try { await this.busy; } catch (e) { report(e); for (const [k] of list) { const [x, , z] = k.split(',').map(Number), c = this.land.chunk(x >> 4, z >> 4); if (c) { c.mine = 0; c.stamp = 1; } } } finally { this.busy = null; }
  }
  async settle() { for (let i = 0; i < 200 && (this.timer || this.busy); i++) await new Promise((r) => setTimeout(r, 50)); }
  async step(from, to) { await this.settle(); const s = from.pop(); if (!s) return; this.stroke = new Map(); for (const [k, v] of s) this.put(...k.split(',').map(Number), v); const back = this.stroke; this.stroke = null; if (back.size) to.push(back); this.done(); }
  back() { return this.step(this.undo, this.redo); }
  again() { return this.step(this.redo, this.undo); }
}
