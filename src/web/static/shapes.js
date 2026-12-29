'use strict';
/* Real models of blocks: the server reads them from the game and mods, here they are turned by the state of the block. */

const SH = {of: '', blocks: new Map(), models: [], tiles: new Map(), data: [], want: new Set(), busy: false, pause: 0, version: 0};
const SIDES = [[0, 1, 0], [0, -1, 0], [0, 0, -1], [0, 0, 1], [-1, 0, 0], [1, 0, 0]], sideOf = (v) => { let best = 0, far = -9; SIDES.forEach((d, i) => { const n = d[0] * v[0] + d[1] * v[1] + d[2] * v[2]; if (n > far + 1e-6) { far = n; best = i; } }); return best; };
const EXTRA_TILES = 4 * 4096;

function shapesFor(l) { const k = S.at + '/' + (l ? l.hash : ''); if (SH.of !== k) Object.assign(SH, {of: k, blocks: new Map(), models: [], tiles: new Map(), data: [], want: new Set(), pause: 0}); return SH; }
/** Asks for models of blocks that were met, more at once. */
function askShapes() {
  if (SH.busy || !SH.want.size || Date.now() < SH.pause) return; SH.busy = true; const of = SH.of, names = [...SH.want].slice(0, 200);
  (async () => {
    const d = await sapi('world/shapes', {blocks: names}); if (SH.of !== of) return; const first = SH.models.length, fresh = d.tiles.filter((n) => !SH.tiles.has(n)).slice(0, Math.max(0, EXTRA_TILES - SH.data.length));
    for (let i = 0; i < fresh.length; i += 1000) { const part = fresh.slice(i, i + 1000), x = await sapi('world/shapes', {tiles: part}); if (SH.of !== of) return; const b = atob(x.tiles); part.forEach((n, j) => { const a = new Uint8Array(1024); for (let q = 0; q < 1024; q++) a[q] = b.charCodeAt(j * 1024 + q); SH.tiles.set(n, SH.data.length); SH.data.push(a); }); }
    for (const m of d.models) SH.models.push(m.map((q) => ({p: [0, 3, 6, 9].map((i) => [q[i], q[i + 1], q[i + 2]]), uv: [12, 14, 16, 18].map((i) => [q[i], q[i + 1]]), tile: SH.tiles.has(d.tiles[q[20]]) ? SH.tiles.get(d.tiles[q[20]]) : -1, cull: q[21], tint: q[22], flat: !!q[23]})));
    const move = (l) => l.map((x) => ({...x, m: x.m + first})); for (const n of names) { const b = d.blocks[n]; SH.blocks.set(n, b ? {turn: b.turn, v: (b.v || []).map(([k, l]) => [k ? k.split(',').map((x) => x.split('=')) : [], move(l)]), m: (b.m || []).map(([w, l]) => [w, move(l)]), p: (b.p || []).map(([k, m]) => [k ? [k.split('=')] : [], m + first])} : null); SH.want.delete(n); }
    STATES.look = []; SH.version++;
  })().catch((e) => { SH.pause = Date.now() + 5000; console.error(e); }).finally(() => { SH.busy = false; if (SH.want.size) setTimeout(askShapes, Math.max(20, SH.pause - Date.now())); });
}

const holdsWhen = (w, p) => { if (!w) return true; if (w.OR) return w.OR.some((x) => holdsWhen(x, p)); if (w.AND) return w.AND.every((x) => holdsWhen(x, p)); return Object.entries(w).every(([k, v]) => String(v).split('|').some((x) => (x[0] === '!' ? p[k] !== x.slice(1) : p[k] === x))); };
const BAKED = new Map();
/** A model turned around its middle. The game turns by x first and then by y, both against the clock. */
function bakeShape({m, x = 0, y = 0, l = false}) {
  const model = SH.models[m], key = `${x},${y},${l}`; if (!model) return []; const kept = BAKED.get(model) || new Map(); BAKED.set(model, kept); if (kept.has(key)) return kept.get(key);
  const sx = Math.sin(-x * Math.PI / 180), cx = Math.cos(-x * Math.PI / 180), sy = Math.sin(-y * Math.PI / 180), cy = Math.cos(-y * Math.PI / 180), spin = ([a, b, c]) => { const q = b * cx - c * sx, r = b * sx + c * cx; return [a * cy + r * sy, q, -a * sy + r * cy]; }, near = (v) => (Math.abs(v - Math.round(v)) < 1e-4 ? Math.round(v) : v);
  const out = model.map((q) => {
    const p = q.p.map((c) => spin(c.map((v) => v - 8)).map((v) => near(v + 8))), a = p[1].map((v, i) => v - p[0][i]), b = p[2].map((v, i) => v - p[0][i]), n = [a[1] * b[2] - a[2] * b[1], a[2] * b[0] - a[0] * b[2], a[0] * b[1] - a[1] * b[0]], len = Math.hypot(...n) || 1, side = sideOf(n), cull = q.cull < 0 ? -1 : sideOf(spin(SIDES[q.cull])), axis = side < 2 ? 1 : side < 4 ? 2 : 0, rim = side === 0 || side === 3 || side === 5 ? 16 : 0, edge = p.every((c) => Math.abs(c[axis] - rim) < 0.01), straight = Math.abs(n[axis]) / len > 0.999;
    const uv = l && straight ? p.map(([u, v, w]) => (side === 0 ? [u, w] : side === 1 ? [u, 16 - w] : side === 2 ? [16 - u, 16 - v] : side === 3 ? [u, 16 - v] : side === 4 ? [w, 16 - v] : [16 - w, 16 - v])) : q.uv;
    return {p, uv, tile: q.tile, tint: q.tint, cull, side, edge, flat: q.flat, shade: q.flat ? 255 : SHADES[side]};
  });
  kept.set(key, out); return out;
}
/** What to draw for a state: lists of choices, from each one is taken. Null when nothing is known. */
function shapeOf(k) {
  if (k.shape !== undefined) return k.shape; const l = library(); if (!l) return null; shapesFor(l); const b = SH.blocks.get(k.name); if (b === undefined) { SH.want.add(k.name); return null; } if (!b) return k.shape = null;
  const p = k.props, fits = (c) => c.every(([n, v]) => p[n] === undefined || p[n] === v); let out = [];
  if (b.p.length) { const x = b.p.find(([c]) => c.length && c.every(([n, v]) => p[n] === v)) || b.p.find(([c]) => !c.length); if (x) { const f = {south: 0, west: 90, north: 180, east: 270}[p.facing] || 0; out = [[{m: x[1], ...(b.turn === 'facing' ? {y: f} : b.turn === 'rotation' ? {y: (+p.rotation || 0) * 22.5} : p.facing === 'down' ? {x: 180} : p.facing && p.facing !== 'up' ? {x: 90, y: (f + 180) % 360} : {})}]]; } }
  else if (b.m.length) out = b.m.filter(([w]) => holdsWhen(w, p)).map(([, l_]) => l_); else { const x = b.v.find(([c]) => fits(c)); if (x) out = [x[1]]; }
  const s = out.map((c) => { let all = 0; return c.map((x) => { all += x.w || 1; return {to: all, faces: bakeShape(x)}; }); }); if (k.solid && s.length) { const full = new Set(); for (const c of s) for (const f of c[0].faces) { const a = f.side < 2 ? [0, 2] : f.side < 4 ? [0, 1] : [1, 2]; if (f.edge && a.every((i) => { const v = f.p.map((q) => q[i]); return Math.min(...v) < 0.01 && Math.max(...v) > 15.99; })) full.add(f.side); } if (full.size < 6) k.solid = false; }
  return k.shape = s.length ? s : null;
}
const chosen = (c, x, y, z) => { if (c.length === 1) return c[0].faces; let n = Math.imul(x, 3129871) ^ Math.imul(z, 116129781) ^ y; n = Math.imul(n, Math.imul(n, 42317861) + 11); const at = (n >>> 16) % c[c.length - 1].to; return c.find((q) => at < q.to).faces; };
const WIRE = (p) => { const n = (+p.power || 0) / 15; return Math.round((n * 0.6 + (n > 0 ? 0.4 : 0.3)) * 255) << 16 | Math.round(Math.max(0, n * n * 0.7 - 0.5) * 255) << 8; };
