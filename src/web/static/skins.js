'use strict';
/* Players as they look in the game: their skins, their clothes and what they hold. */

const SKINS = {pics: new Map(), worn: new Map(), asked: 0, busy: false};
/** A picture that comes once. `ok` is set after it has arrived, `none` when there is no such picture. */
function skinPicture(address) {
  let p = SKINS.pics.get(address); if (p && !(p.none && Date.now() - p.at > 300000)) return p;
  SKINS.pics.set(address, p = {ok: false, none: false, at: Date.now(), img: new Image()});
  p.img.onload = () => {
    const c = h('canvas', {width: p.img.width, height: p.img.height}), x = c.getContext('2d', {willReadFrequently: true}); x.drawImage(p.img, 0, 0);
    p.slim = p.img.height === p.img.width && x.getImageData(Math.floor(54 / 64 * p.img.width), Math.floor(24 / 64 * p.img.height), 1, 1).data[3] === 0; p.ok = true; wakePictures();
  };
  p.img.onerror = () => { p.none = true; }; p.img.src = address; return p;
}
const skinOf = (name) => skinPicture(`api/server/${S.at}/world/skin?name=${encodeURIComponent(name)}`);
/** The picture of a piece of clothes. Trousers have another layer than the rest. */
function clothesOf(id, slot_) {
  const m = /^([^:]+):(.+?)_(helmet|chestplate|leggings|boots|cap|tunic|pants|hood|robe)$/.exec(id || ''); if (!m) return null; const s = {golden: 'gold'}[m[2]] || m[2];
  const l = library(), p = skinPicture(`api/server/${S.at}/world/clothes/${m[1]}+${s}+${slot_ === 101 ? 2 : 1}?${l ? l.hash : ''}`); return p.ok ? p : null;
}
/** Clothes of players near by. They are asked one after another, each at most every six seconds. */
function lookAtClothes(people, most = 48) {
  const now = Date.now(); if (SKINS.busy || now - SKINS.asked < 1200 || document.hidden) return; SKINS.asked = now; const id = S.at;
  const p = people.filter((x) => x.away < most).map((x) => [x.p, SKINS.worn.get(id + '/' + x.p.name)]).filter(([, w]) => !w || now - w.at > 6000).sort((a, b) => (a[1] ? a[1].at : 0) - (b[1] ? b[1].at : 0))[0]; if (!p) return;
  SKINS.busy = true; sapi(`world/inventory?id=${p[0].id}&name=${encodeURIComponent(p[0].name)}`).then((d) => { const s = {}; for (const i of d.items) if (i.slot >= 100) s[i.slot] = i; SKINS.worn.set(id + '/' + p[0].name, {at: Date.now(), s}); }).catch(() => { SKINS.worn.set(id + '/' + p[0].name, {at: Date.now(), s: (p[1] || {}).s || {}}); }).finally(() => { SKINS.busy = false; });
}
const wornBy = (name) => (SKINS.worn.get(S.at + '/' + name) || {s: {}}).s;

/** Parts of a body: place in the picture, size, corner in the model in sixteenths, joint and which way it swings. */
function bodyParts(slim) {
  const a = slim ? 3 : 4; return {
    head: {uv: [0, 0], over: [32, 0], size: [8, 8, 8], at: [-4, 24, -4], joint: 24}, body: {uv: [16, 16], over: [16, 32], size: [8, 12, 4], at: [-4, 12, -2], joint: 24},
    armR: {uv: [40, 16], over: [40, 32], size: [a, 12, 4], at: [4, 12, -2], joint: 22, swing: -1}, armL: {uv: [32, 48], over: [48, 48], old: [40, 16], size: [a, 12, 4], at: [-4 - a, 12, -2], joint: 22, swing: 1, left: true},
    legR: {uv: [0, 16], over: [0, 32], size: [4, 12, 4], at: [0, 0, -2], joint: 12, swing: 1}, legL: {uv: [16, 48], over: [0, 48], old: [0, 16], size: [4, 12, 4], at: [-4, 0, -2], joint: 12, swing: -1, left: true}
  };
}
const CLOTHES = {103: ['head'], 102: ['body', 'armR', 'armL'], 101: ['body', 'legR', 'legL'], 100: ['legR', 'legL']};
const LEATHER = [0.63, 0.4, 0.25];

/** Triangles of one part: place, place in the picture, shade. In the model right is +, up is + and ahead is +. */
function bodyBox(out, [w, hh, d], [x0, y0, z0], [u, v], grow, mirror, tall, pose) {
  const x1 = x0 + w + grow, y1 = y0 + hh + grow, z1 = z0 + d + grow; x0 -= grow; y0 -= grow; z0 -= grow; const T = (q) => q / 64, V = (q) => q / tall;
  const face = (c, [a, b, cw, ch], tone) => { let l = T(a), r = T(a + cw); const top = V(b), low = V(b + ch); if (mirror) [l, r] = [r, l]; const t_ = [[l, top], [l, low], [r, low], [r, top]]; for (const i of [0, 1, 2, 0, 2, 3]) out.push(...pose(...c[i]), t_[i][0], t_[i][1], tone); };
  let R = x1, L_ = x0; const right = [u, v + d, d, hh], left = [u + d + w, v + d, d, hh];
  face([[R, y1, z1], [R, y0, z1], [L_, y0, z1], [L_, y1, z1]], [u + d, v + d, w, hh], 0.92); face([[L_, y1, z0], [L_, y0, z0], [R, y0, z0], [R, y1, z0]], [u + 2 * d + w, v + d, w, hh], 0.8);
  face([[R, y1, z0], [R, y0, z0], [R, y0, z1], [R, y1, z1]], mirror ? left : right, 0.68); face([[L_, y1, z1], [L_, y0, z1], [L_, y0, z0], [L_, y1, z0]], mirror ? right : left, 0.68);
  face([[R, y1, z0], [R, y1, z1], [L_, y1, z1], [L_, y1, z0]], [u + d, v, w, d], 1); face([[R, y0, z0], [R, y0, z1], [L_, y0, z1], [L_, y0, z0]], [u + d + w, v, w, d], 0.5);
}

const SKIN_SHADER = [`#version 300 es
precision highp float; in vec3 place; in vec2 at; in float tone; uniform mat4 eye; out vec2 uv; out float shade; void main() { uv = at; shade = tone; gl_Position = eye * vec4(place, 1.0); }`,
`#version 300 es
precision mediump float; in vec2 uv; in float shade; uniform sampler2D skin; uniform vec3 light; out vec4 result; void main() { vec4 c = texture(skin, uv); if (c.a < 0.1) discard; result = vec4(c.rgb * light * shade, 1.0); }`];

const CREATURE_MODELS = {of: '', models: new Map()};
/** Triangles of boxes of one part: place, place in the picture, shade. Corners go as in the game. */
function figureBoxes(l, w, hh) {
  const out = []; for (const b of l || []) {
    const g = b.g || [0, 0, 0], [W, H, D] = b.s, [u, v] = b.t; let x0 = b.a[0] - g[0], x1 = b.a[0] + W + g[0]; const y0 = b.a[1] - g[1], y1 = b.a[1] + H + g[1], z0 = b.a[2] - g[2], z1 = b.a[2] + D + g[2]; if (b.m) [x0, x1] = [x1, x0];
    const c = [[x1, y0, z0], [x1, y1, z0], [x0, y1, z0], [x0, y0, z1], [x1, y0, z1], [x1, y1, z1], [x0, y1, z1], [x0, y0, z0]];
    for (const [name, n, tone, a, e, r, s] of [['up', [4, 3, 7, 0], 1, u + D, v, u + D + W, v + D], ['down', [1, 2, 6, 5], 0.5, u + D + W, v + D, u + D + 2 * W, v], ['east', [7, 3, 6, 2], 0.68, u, v + D, u + D, v + D + H], ['north', [0, 7, 2, 1], 0.92, u + D, v + D, u + D + W, v + D + H], ['west', [4, 0, 1, 5], 0.68, u + D + W, v + D, u + 2 * D + W, v + D + H], ['south', [3, 4, 5, 6], 0.8, u + 2 * D + W, v + D, u + 2 * D + 2 * W, v + D + H]]) {
      let q = [a, e, r, s]; if (b.f) { const f = b.f[name]; if (!f) continue; q = name === 'up' || name === 'down' ? [f[0] + f[2], f[1] + f[3], f[0], f[1]] : [f[0], f[1], f[0] + f[2], f[1] + f[3]]; }
      const t_ = [[q[2], q[1]], [q[0], q[1]], [q[0], q[3]], [q[2], q[3]]]; for (const i of [0, 1, 2, 0, 2, 3]) out.push(...c[n[i]], t_[i][0] / w, t_[i][1] / hh, tone);
    }
  } return out;
}
function creatureModel(kind) {
  const l = library(), of = S.at + '/' + (l ? l.hash : ''); if (CREATURE_MODELS.of !== of) { CREATURE_MODELS.of = of; CREATURE_MODELS.models = new Map(); } if (CREATURE_MODELS.models.has(kind)) return CREATURE_MODELS.models.get(kind); CREATURE_MODELS.models.set(kind, null); if (!l) return null;
  const ready = (f) => { const each = (p) => { p.g = figureBoxes(p.b, f.w, f.h); const n = (p.n || '').toLowerCase(); p.sway = /leg|foot/.test(n) && !/upper|lower|_tip/.test(n) ? (/(right.*hind|hind.*right|back.*right|right.*back|left.*front|front.*left)/.test(n) ? 1 : /hind|front|back/.test(n) ? -1 : /right|leg[03]$/.test(n) ? 1 : -1) : /arm/.test(n) && !/armor|lower/.test(n) ? (/right/.test(n) ? -0.7 : 0.7) : 0; (p.k || []).forEach(each); }; f.parts.forEach(each); if (f.more) ready(f.more); return f; };
  fetch(`api/server/${S.at}/world/creature/${kind.replace(':', '+')}.json?${l.hash}`).then((r) => (r.ok ? r.json() : null)).then((f) => { if (f && CREATURE_MODELS.of === of) CREATURE_MODELS.models.set(kind, ready(f)); }).catch(() => { setTimeout(() => CREATURE_MODELS.models.delete(kind), 5000); }); return null;
}
/** The kind of a creature that is drawn, also of a villager who is called by the profession. */
const modelKind = (n) => { const l = library(); return kindOfCreature(n) || (l && l.folk && l.folk[n.name] ? 'minecraft:villager' : ''); };
/** Pictures of a villager one over another: the body, clothes of the land and of the profession. */
function folkClothes(n, l, who_, pics) {
  const path = (id, what) => { const [space, name] = id.includes(':') ? id.split(':') : ['minecraft', id]; return `${space}+entity~${who_}~${what}~${name.replace(/\//g, '~')}.png`; }, work = n.job || (l.folk && l.folk[n.name] || '').replace('.', ':'), out = pics.slice(0, 1);
  out.push(n.land ? path(n.land, 'type') : pics[1]); if (work && !/(^|:)none$/.test(work)) out.push(path(work, 'profession')); return out.filter(Boolean);
}
const picsOf = (n, l, kind, f) => (/^minecraft:(zombie_)?villager$/.test(kind) ? folkClothes(n, l, kind.slice(10), f.pics) : f.pics);
/** The face of a creature as a small picture: the front of its head in the model. 'egg' when only its egg has a picture,
 * null when there is nothing (yet). */
function creatureFace(n) {
  const l = library(), kind = l && modelKind(n); if (!kind) return null; const f = creatureModel(kind), egg = () => (itemById(kind) ? 'item' : itemById(kind + '_spawn_egg') ? 'egg' : null); if (!f) return egg();
  const pics = picsOf(n, l, kind, f).map((p) => skinPicture(`api/server/${S.at}/world/creature/${p}?${l.hash}`)), key = [kind, n.job, n.land].join('|'), done = pics.filter((p) => p.ok).length, faces = f.faces || (f.faces = new Map()), was = faces.get(key); if (was && was.done === done) return was.c || egg(); if (!done) return egg();
  let head = null; const boxes = [], find = (p) => { if (!head && /^(real_?)?head$|(^|_)head$/i.test(p.n || '') && count(p)) head = p; (p.k || []).forEach(find); }, count = (p) => (p.b || []).length + (p.k || []).reduce((s, q) => s + count(q), 0); f.parts.forEach(find);
  const take = (p, x, y, z, top) => { const a = top ? [0, 0, 0] : p.p; for (const b of p.b || []) boxes.push([b, x + a[0] + b.a[0], y + a[1] + b.a[1], z + a[2] + b.a[2]]); if (!(p.n === 'hat_rim' && head)) (p.k || []).forEach((q) => take(q, x + a[0], y + a[1], z + a[2])); }; if (head) take(head, 0, 0, 0, true); else f.parts.forEach((p) => take(p, 0, 0, 0));
  const span = (i, j) => Math.max(...boxes.map((b) => b[i] + b[0].s[j])) - Math.min(...boxes.map((b) => b[i])), side = !head && span(3, 2) > 1.6 * span(1, 0), at = side ? 3 : 1, wide = side ? 2 : 0; if (!boxes.length) return egg();
  if (head) { const main = boxes.reduce((a, b) => (b[0].s[0] * b[0].s[1] > a[0].s[0] * a[0].s[1] ? b : a)); for (let i = boxes.length - 1; i >= 0; i--) if (boxes[i][0].s[0] > main[0].s[0] * 1.9) boxes.splice(i, 1); }
  const x0 = Math.min(...boxes.map((b) => b[at])), y0 = Math.min(...boxes.map((b) => b[2])), w = span(at, wide), hh = span(2, 1), k = 64 / Math.max(w, hh, 1), c = h('canvas', {width: 64, height: 64}), x = c.getContext('2d'); x.imageSmoothingEnabled = false;
  boxes.sort((a, b) => (side ? a[1] - b[1] : b[3] - a[3])); let drawn = false; for (const p of pics) if (p.ok) for (const [b, bx, by, bz] of boxes) {
    const [W, H, D] = b.s, [u, v] = b.t, q = b.f ? b.f[side ? 'east' : 'north'] : side ? [u, v + D, D, H] : [u + D, v + D, W, H]; if (!q || !q[2] || !q[3]) continue; const a = p.img.width / f.w, e = p.img.height / f.h, sx = Math.min(q[0], q[0] + q[2]), sy = Math.min(q[1], q[1] + q[3]), to = [((side ? bz : bx) - x0) * k + (64 - w * k) / 2, (by - y0) * k + (64 - hh * k) / 2, (side ? D : W) * k, H * k];
    x.save(); if (b.m) { x.translate(2 * to[0] + to[2], 0); x.scale(-1, 1); } x.drawImage(p.img, sx * a, sy * e, Math.abs(q[2]) * a, Math.abs(q[3]) * e, ...to); x.restore(); drawn = true;
  }
  faces.set(key, {done, c: drawn ? c : null}); return drawn ? c : egg();
}
const thingIds = () => { const l = library(); if (!l) return new Map(); if (!l.byName) l.byName = new Map(l.items.map((i) => [i.n, i.id])); return l.byName; };

/** Draws players into the world of the walk. */
class Figures {
  constructor(walk) { this.walk = walk; this.gl = walk.gl; this.look = walk.program(SKIN_SHADER, ['place', 'at', 'tone']); this.tex = new Map(); this.buffer = this.gl.createBuffer(); this.jobs = []; }
  texture(source, key, fresh) {
    let x = this.tex.get(key); const gl = this.gl; if (x && !fresh) return x; if (!x) this.tex.set(key, x = gl.createTexture()); gl.bindTexture(gl.TEXTURE_2D, x); gl.pixelStorei(gl.UNPACK_PREMULTIPLY_ALPHA_WEBGL, false); gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, gl.RGBA, gl.UNSIGNED_BYTE, source);
    for (const [k, v] of [[gl.TEXTURE_MIN_FILTER, gl.NEAREST], [gl.TEXTURE_MAG_FILTER, gl.NEAREST], [gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE], [gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE]]) gl.texParameteri(gl.TEXTURE_2D, k, v); return x;
  }
  /** Adds a player. False when the skin is not here yet. */
  add(name, [x, y, z], way, moving, held, eye) {
    const skin = skinOf(name); if (!skin.ok) return false; const tall = skin.img.height / skin.img.width * 64, old = tall < 64, parts = bodyParts(skin.slim), k = 0.9375 / 16, sn = Math.sin(way), cs = Math.cos(way), swing = moving ? Math.sin(performance.now() / 115) * 0.75 : Math.sin(performance.now() / 900) * 0.03;
    const pose = (p) => { const a = (p.swing || 0) * swing, ca = Math.cos(a), sa = Math.sin(a); return (r, up, ahead) => { const b = up - p.joint, y_ = p.joint + b * ca + ahead * sa, f = ahead * ca - b * sa; return [x - r * k * cs + f * k * sn - eye[0], y + y_ * k - eye[1], z + r * k * sn + f * k * cs - eye[2]]; }; };
    const body = [], put = (out, p, uv, grow, mirror, h_) => bodyBox(out, p.size, p.at, uv, grow, mirror, h_, pose(p));
    for (const p of Object.values(parts)) { put(body, p, old && p.old || p.uv, 0, old && p.left, tall); if (!old || p === parts.head) put(body, p, p.over, p === parts.head ? 0.5 : 0.25, false, tall); } this.jobs.push([this.texture(skin.img, skin.img.src), body, null]);
    const worn = wornBy(name), full = bodyParts(false); for (const [slot_, names] of Object.entries(CLOTHES)) { const v = worn[slot_], pic = v && clothesOf(v.id, +slot_); if (!pic) continue; const out = [], h_ = pic.img.height / pic.img.width * 64; for (const n of names) { const p = full[n]; put(out, p, p.old || p.uv, +slot_ === 101 ? 0.5 : +slot_ === 100 ? 0.9 : 1, p.left, h_); } this.jobs.push([this.texture(pic.img, pic.img.src), out, /:leather_/.test(v.id) ? LEATHER : null]); }
    for (const [id, p] of [[held, parts.armR], [(worn[150] || {}).id, parts.armL]]) if (id && itemById(blockName(id))) {
      const q = pose(p), r = p.at[0] + p.size[0] / 2, out = [], c = [[r, 17, 0], [r, 7, 0], [r, 7, 11], [r, 17, 11]], t_ = [[1, 0], [1, 1], [0, 1], [0, 0]]; for (const n of [0, 1, 2, 0, 2, 3]) out.push(...q(...c[n]), ...t_[n], 0.95); this.jobs.push([this.thing(blockName(id)), out, null]);
    }
    return true;
  }
  /** The picture of a thing, drawn again until all its parts have come. */
  thing(id) {
    const key = 'item:' + id, kept = this.items || (this.items = new Map()), i = kept.get(key) || {n: 0, at: 0}, now = performance.now(); if (!i.n || i.n < 4 && now - i.at > 900) { const c = h('canvas', {width: 32, height: 32}); drawItem(c.getContext('2d'), id, 0, 0, 32); this.texture(c, key, true); i.n++; i.at = now; kept.set(key, i); } return this.tex.get(key);
  }
  /** A thing on the ground turns around. */
  lying(id, [x, y, z], eye) { const a = performance.now() / 900, c = Math.cos(a) * 0.22, s = Math.sin(a) * 0.22, out = [], q = [[-1, 0.5], [-1, 0.06], [1, 0.06], [1, 0.5]], t_ = [[0, 0], [0, 1], [1, 1], [1, 0]]; for (const n of [0, 1, 2, 0, 2, 3]) out.push(x + q[n][0] * c - eye[0], y + q[n][1] - eye[1], z + q[n][0] * s - eye[2], ...t_[n], 0.95); this.jobs.push([this.thing(id), out, null]); }
  /** A creature by its real model. False when there is none, or not yet. */
  creature(n, [x, y, z], way, moving, eye, tint) {
    const l = library(), kind = modelKind(n); if (!kind) return false; const f = creatureModel(kind); if (!f) return false; const sn = Math.sin(way), cs = Math.cos(way), swing = moving ? Math.sin(performance.now() / 130) * 0.6 : 0;
    const layer = (m, pics) => {
      const k = m.scale / 16, ready = pics.map((p) => skinPicture(`api/server/${S.at}/world/creature/${p}?${l.hash}`)).filter((p) => p.ok); if (!ready.length) return false; const out = [];
      const part = (p, M) => {
        const a = p.p, s = p.s || [1, 1, 1]; let [rx, ry, rz] = p.r || [0, 0, 0]; if (swing && p.sway) rx += p.sway * swing; let R = M; const T = [M[0] * a[0] + M[1] * a[1] + M[2] * a[2] + M[3], M[4] * a[0] + M[5] * a[1] + M[6] * a[2] + M[7], M[8] * a[0] + M[9] * a[1] + M[10] * a[2] + M[11]];
        const sx = Math.sin(rx), cx = Math.cos(rx), sy = Math.sin(ry), cy = Math.cos(ry), sz = Math.sin(rz), cz = Math.cos(rz), Q = [cz * cy, cz * sy * sx - sz * cx, cz * sy * cx + sz * sx, sz * cy, sz * sy * sx + cz * cx, sz * sy * cx - cz * sx, -sy, cy * sx, cy * cx]; R = []; for (let i = 0; i < 3; i++) { for (let j = 0; j < 3; j++) R.push((M[i * 4] * Q[j] + M[i * 4 + 1] * Q[3 + j] + M[i * 4 + 2] * Q[6 + j]) * s[j]); R.push(T[i]); }
        const g = p.g; for (let i = 0; i < g.length; i += 6) out.push(R[0] * g[i] + R[1] * g[i + 1] + R[2] * g[i + 2] + R[3], R[4] * g[i] + R[5] * g[i + 1] + R[6] * g[i + 2] + R[7], R[8] * g[i] + R[9] * g[i + 1] + R[10] * g[i + 2] + R[11], g[i + 3], g[i + 4], g[i + 5]); for (const q of p.k || []) part(q, R);
      };
      // In the model x goes to the left of who looks at it, y down and the face looks against z.
      const M = [cs * k, 0, -sn * k, x - eye[0], 0, -k, 0, y + 24.016 * k - eye[1], -sn * k, 0, -cs * k, z - eye[2]]; for (const p of m.parts) part(p, M); for (const p of ready) this.jobs.push([this.texture(p.img, p.img.src), out, tint]); return true;
    };
    if (!layer(f, picsOf(n, l, kind, f))) return false; if (f.more) layer(f.more, f.more.pics); return true;
  }
  draw(view, light) {
    if (!this.jobs.length) return; const gl = this.gl; gl.useProgram(this.look.p); gl.uniformMatrix4fv(this.look.u.eye, false, view); gl.uniform1i(this.look.u.skin, 1); gl.activeTexture(gl.TEXTURE1); gl.disable(gl.CULL_FACE); gl.depthFunc(gl.LEQUAL); gl.bindVertexArray(null); gl.bindBuffer(gl.ARRAY_BUFFER, this.buffer);
    for (let i = 0; i < 3; i++) gl.enableVertexAttribArray(i); gl.disableVertexAttribArray(3); gl.vertexAttribPointer(0, 3, gl.FLOAT, false, 24, 0); gl.vertexAttribPointer(1, 2, gl.FLOAT, false, 24, 12); gl.vertexAttribPointer(2, 1, gl.FLOAT, false, 24, 20);
    for (const [tex, pts, tint] of this.jobs) { gl.bindTexture(gl.TEXTURE_2D, tex); gl.uniform3f(this.look.u.light, ...(tint || [1, 1, 1]).map((v) => v * light)); gl.bufferData(gl.ARRAY_BUFFER, new Float32Array(pts), gl.STREAM_DRAW); gl.drawArrays(gl.TRIANGLES, 0, pts.length / 6); }
    gl.bindTexture(gl.TEXTURE_2D, null); gl.activeTexture(gl.TEXTURE0); gl.enable(gl.CULL_FACE); gl.depthFunc(gl.LESS); this.jobs = [];
  }
}

/** The front of a figure for the window with the bag: `s` are places as the game counts them. */
function drawFigure(x, name, s, held, [left, top, k]) {
  const skin = skinOf(name); if (!skin.ok) return false; const old = skin.img.height < skin.img.width, parts = bodyParts(skin.slim); x.imageSmoothingEnabled = false;
  const put = (img, p, uv, grow, mirror, tint) => {
    const z = img.width / 64, [w, hh, d] = p.size, c = [left + (16 - (p.at[0] + w) - grow) * k, top + (32 - p.at[1] - hh - grow) * k, (w + 2 * grow) * k, (hh + 2 * grow) * k], from = [(uv[0] + d) * z, (uv[1] + d) * z, w * z, hh * z]; let src = img;
    if (tint) { const t_ = h('canvas', {width: img.width, height: img.height}), q = t_.getContext('2d'); q.drawImage(img, 0, 0); q.globalCompositeOperation = 'multiply'; q.fillStyle = tint; q.fillRect(0, 0, t_.width, t_.height); q.globalCompositeOperation = 'destination-in'; q.drawImage(img, 0, 0); src = t_; }
    x.save(); if (mirror) { x.translate(2 * c[0] + c[2], 0); x.scale(-1, 1); } x.drawImage(src, ...from, ...c); x.restore();
  };
  for (const p of Object.values(parts)) { put(skin.img, p, old && p.old || p.uv, 0, old && p.left); if (!old || p === parts.head) put(skin.img, p, p.over, p === parts.head ? 0.5 : 0.25, false); }
  const full = bodyParts(false); for (const n of [101, 100, 102, 103]) { const v = s[n], pic = v && clothesOf(v.id, n); if (pic) for (const q of CLOTHES[n]) { const p = full[q]; put(pic.img, p, p.old || p.uv, n === 101 ? 0.5 : 1, p.left, /:leather_/.test(v.id) ? '#a06540' : ''); } }
  if (held) drawItem(x, held, left + 2 * k, top + 16 * k, 9 * k); if (s[150]) drawItem(x, itemOf(s[150]), left + 21 * k, top + 16 * k, 9 * k); return true;
}
