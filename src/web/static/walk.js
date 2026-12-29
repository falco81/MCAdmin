'use strict';
/* The walk: the world in the first person, drawn by the graphics card of this computer. The administrator walks,
 * flies, digs and builds. Every change goes to the game by commands, players see it at once, and they see the
 * administrator too, as a figure with a name. */

const WALK = {bar: ['minecraft:stone', 'minecraft:oak_planks', 'minecraft:glass', 'minecraft:oak_log', 'minecraft:torch', 'minecraft:oak_stairs', 'minecraft:stone_slab', 'minecraft:chest', 'minecraft:water_bucket'], at: 0, far: 8, drops: false, seen: true};
try { const w = JSON.parse(localStorage.getItem('walk') || '{}'); if (Array.isArray(w.bar) && w.bar.length === 9 && w.bar.every((x) => typeof x === 'string')) WALK.bar = w.bar; if (w.far >= 3 && w.far <= 16) WALK.far = w.far; WALK.drops = !!w.drops; WALK.seen = w.seen !== false; } catch (e) { /* the usual things */ }
const keepWalk = () => { try { localStorage.setItem('walk', JSON.stringify({bar: WALK.bar, far: WALK.far, drops: WALK.drops, seen: WALK.seen})); } catch (e) { /* optional */ } };

const SHADER = {
  world: [`#version 300 es
precision highp float; in vec3 place; in uint tile; in vec4 more; in vec4 tone; uniform mat4 eye; uniform vec3 origin; uniform vec3 camera; out vec2 uv; flat out uint pic; out vec2 light; out vec4 colour; out float away;
void main() { vec3 p = place / 64.0 + origin; uv = more.xy / 240.0; pic = tile; light = more.zw / 255.0; colour = tone / 255.0; away = length(p.xz - camera.xz); gl_Position = eye * vec4(p, 1.0); }`,
  `#version 300 es
precision highp float; precision highp sampler2DArray; in vec2 uv; flat in uint pic; in vec2 light; in vec4 colour; in float away; uniform sampler2DArray pages; uniform float day; uniform vec4 sky; uniform float far; uniform float glassy; out vec4 result;
void main() {
  vec4 c = vec4(colour.rgb, 1.0);
  if (pic != 65535u) { uint n = pic % 4096u; vec2 corner = vec2(float(n % 64u), float(n / 64u)); c = textureGrad(pages, vec3((corner + clamp(uv, 0.002, 0.998)) / 64.0, float(pic / 4096u)), dFdx(uv) / 64.0, dFdy(uv) / 64.0) * vec4(colour.rgb, 1.0); }
  if (glassy > 0.5) { if (c.a < 0.02) discard; c.a = max(c.a, 0.25); } else { if (c.a < 0.4) discard; c.a = 1.0; }
  vec3 lamp = vec3(1.0, 0.86, 0.68) * pow(light.y, 1.3), sun = mix(vec3(0.55, 0.65, 1.0), vec3(1.0), day) * day * pow(light.x, 1.4); vec3 l = max(vec3(0.17), max(lamp, sun)) * colour.a;
  float f = smoothstep(far * 0.72, far, away); result = mix(vec4(c.rgb * l, c.a), vec4(sky.rgb, 1.0), f);
}`],
  plain: [`#version 300 es
precision highp float; in vec3 place; in vec4 tone; uniform mat4 eye; out vec4 colour; void main() { colour = tone / 255.0; gl_Position = eye * vec4(place, 1.0); }`,
  `#version 300 es
precision mediump float; in vec4 colour; uniform vec3 light; out vec4 result; void main() { result = vec4(colour.rgb * light, colour.a); }`]
};
const DIRS = [[0, 1, 0], [0, -1, 0], [0, 0, -1], [0, 0, 1], [-1, 0, 0], [1, 0, 0]], SHADES = [255, 128, 204, 204, 158, 158];
// Corners of the six faces of a cube and two directions along each, for the shade in corners of rooms.
const CORNERS = [[[0, 1, 0], [0, 1, 1], [1, 1, 1], [1, 1, 0]], [[0, 0, 1], [0, 0, 0], [1, 0, 0], [1, 0, 1]], [[1, 1, 0], [1, 0, 0], [0, 0, 0], [0, 1, 0]], [[0, 1, 1], [0, 0, 1], [1, 0, 1], [1, 1, 1]], [[0, 1, 0], [0, 0, 0], [0, 0, 1], [0, 1, 1]], [[1, 1, 1], [1, 0, 1], [1, 0, 0], [1, 1, 0]]];

/** Turns a chunk into triangles: 16 bytes for each corner. */
function chunkMesh(land, c) {
  const near = []; for (let i = -1; i < 2; i++) for (let j = -1; j < 2; j++) near.push(land.chunk(c.cx + i, c.cz + j));
  const X = c.cx * 16, Z = c.cz * 16; let lastC = null, lastY = null, lastS = null;
  const sec = (x, y, z) => { const n = near[((x >> 4) + 1) * 3 + (z >> 4) + 1]; if (n !== lastC || y >> 4 !== lastY) { lastC = n; lastY = y >> 4; lastS = n && n.ready ? n.secs.get(lastY) : undefined; } return lastS; };
  const at = (x, y, z) => { const s = sec(x, y, z); if (!s) return lastC && lastC.ready ? 0 : -1; return s.at ? s.pal[s.at[(y & 15) << 8 | (z & 15) << 4 | x & 15]] : s.pal[0]; };
  const light = (x, y, z) => { const s = sec(x, y, z), i = (y & 15) << 8 | (z & 15) << 4 | x & 15; let a = 15, b = 0; if (!lastC || !lastC.ready) return 0xf0; if (s && s.sky) a = i & 1 ? s.sky[i >> 1] >> 4 & 15 : s.sky[i >> 1] & 15; else a = y > lastC.dark ? 15 : 0; if (s && s.lamp) b = i & 1 ? s.lamp[i >> 1] >> 4 & 15 : s.lamp[i >> 1] & 15; return a << 4 | b; };
  const make = () => ({b: new ArrayBuffer(65536), n: 0}), thick = make(), clear = make(), views = (o) => { o.i = new Int16Array(o.b); o.u = new Uint16Array(o.b); o.c = new Uint8Array(o.b); }; views(thick); views(clear);
  const point = (o, x, y, z, tile, u, v, lit, tint, dark) => {
    if ((o.n + 1) * 16 > o.b.byteLength) { const b = new ArrayBuffer(o.b.byteLength * 2); new Uint8Array(b).set(o.c); o.b = b; views(o); }
    const p = o.n * 8, q = o.n * 16; o.i[p] = Math.round(x * 4); o.i[p + 1] = Math.round(y * 4); o.i[p + 2] = Math.round(z * 4); o.u[p + 3] = tile < 0 ? 65535 : tile; o.c[q + 8] = Math.max(0, Math.min(240, u * 15)); o.c[q + 9] = Math.max(0, Math.min(240, v * 15)); o.c[q + 10] = (lit >> 4) * 17; o.c[q + 11] = (lit & 15) * 17; o.c[q + 12] = tint >> 16; o.c[q + 13] = tint >> 8 & 255; o.c[q + 14] = tint & 255; o.c[q + 15] = dark; o.n++;
  };
  const colourOf = new Map(), number_ = (css) => { let n = colourOf.get(css); if (n === undefined) { const m = /^#([0-9a-f]{6})/i.exec(css || ''); n = m ? parseInt(m[1], 16) : 0x888888; colourOf.set(css, n); } return n; };
  const solidAt = (x, y, z) => { const i = at(x, y, z); return i > 0 && lookOf(i).solid; };
  const box = (o, k, b, x, y, z, f, ao) => {
    const d = DIRS[f], up = f < 2, tile = k.axis ? (k.axis === 'y' ? k.tiles[up ? 0 : 1] : (k.axis === 'x' ? f > 3 : f === 2 || f === 3) ? k.tiles[0] : k.tiles[1]) : k.tiles[f === 0 ? 0 : f === 1 ? 2 : 1], tinted = k.tint && !(f > 0 && /grass_block$/.test(k.name)), tint = tile < 0 ? number_(f === 0 ? k.colour : k.side) : tinted ? number_(k.tint) : 0xffffff;
    const edge = f === 0 ? b[4] === 16 : f === 1 ? b[1] === 0 : f === 2 ? b[2] === 0 : f === 3 ? b[5] === 16 : f === 4 ? b[0] === 0 : b[3] === 16, lit = edge ? light(x + d[0], y + d[1], z + d[2]) : light(x, y, z), glow = k.lit ? 15 : 0;
    for (const p of CORNERS[f]) {
      const px = p[0] ? b[3] : b[0], py = p[1] ? b[4] : b[1], pz = p[2] ? b[5] : b[2]; let dark = SHADES[f];
      if (ao) { const s = up ? [p[0] * 2 - 1, 0, 0] : [0, p[1] * 2 - 1, 0], r = f === 0 || f === 1 ? [0, 0, p[2] * 2 - 1] : f < 4 ? [p[0] * 2 - 1, 0, 0] : [0, 0, p[2] * 2 - 1], bx = x + d[0], by = y + d[1], bz = z + d[2], one = solidAt(bx + s[0], by + s[1], bz + s[2]), two = solidAt(bx + r[0], by + r[1], bz + r[2]), n = one && two ? 3 : (one ? 1 : 0) + (two ? 1 : 0) + (solidAt(bx + s[0] + r[0], by + s[1] + r[1], bz + s[2] + r[2]) ? 1 : 0); dark = Math.round(dark * (1 - n * 0.17)); }
      const u = up ? px : f < 4 ? (f === 2 ? 16 - px : px) : f === 4 ? pz : 16 - pz, v = up ? (f === 0 ? pz : 16 - pz) : 16 - py; point(o, (x) * 16 + px, y * 16 + py, z * 16 + pz, tile, u, v, Math.max(lit & 15, glow) | lit & 0xf0, tint, dark);
    }
  };
  const lack = new Set(), FULL = [0, 0, 0, 16, 16, 16], extra = (library() || {pages: 0}).pages * 4096, wetAt = (n) => n > 0 && (lookOf(n).liquid || lookOf(n).wet), water = lookOf(stateId('minecraft:water'));
  /** A block by its real model. */
  const real = (o, k, s, x, y, z) => {
    const tinted = k.name === 'minecraft:redstone_wire' ? WIRE(k.props) : k.tint ? number_(k.tint) : 0xffffff, same = k.clear && k.whole && !/leaves$/.test(k.name), here = light(x, y, z), glow = k.lit ? 15 : 0;
    for (const c of s) for (const f of chosen(c, X + x, y, Z + z)) {
      const d = SIDES[f.side]; if (f.cull >= 0) { const e = SIDES[f.cull], n = at(x + e[0], y + e[1], z + e[2]); if (n < 0) continue; if (n > 0) { const l = lookOf(n); if (l.solid || same && l.id === k.id) continue; } }
      const beside = light(x + d[0], y + d[1], z + d[2]), lit = f.edge ? beside : Math.max(here & 0xf0, beside & 0xf0) | Math.max(here & 15, beside & 15), up = f.side < 2;
      for (let i = 0; i < 4; i++) {
        const p = f.p[i]; let dark = f.shade; if (f.edge && !f.flat && !k.plant) { const a = p.map((v) => (v > 8 ? 1 : -1)), s1 = up ? [a[0], 0, 0] : [0, a[1], 0], s2 = up ? [0, 0, a[2]] : f.side < 4 ? [a[0], 0, 0] : [0, 0, a[2]], bx = x + d[0], by = y + d[1], bz = z + d[2], one = solidAt(bx + s1[0], by + s1[1], bz + s1[2]), two = solidAt(bx + s2[0], by + s2[1], bz + s2[2]), n = one && two ? 3 : (one ? 1 : 0) + (two ? 1 : 0) + (solidAt(bx + s1[0] + s2[0], by + s1[1] + s2[1], bz + s1[2] + s2[2]) ? 1 : 0); dark = Math.round(dark * (1 - n * 0.17)); }
        point(o, x * 16 + p[0], y * 16 + p[1], z * 16 + p[2], f.tile < 0 ? -1 : extra + f.tile, f.uv[i][0], f.uv[i][1], Math.max(lit & 15, glow) | lit & 0xf0, f.tile < 0 ? number_(k.colour) : f.tint < 0 ? 0xffffff : tinted, dark);
      }
    }
  };
  for (const [sy, s] of c.secs) {
    if (!s.at && lookOf(s.pal[0]).none) continue; const looks = s.pal.map(lookOf), Y = sy * 16; if (looks.every((k) => k.none)) continue;
    for (let i = 0; i < 4096; i++) {
      const k = looks[s.at ? s.at[i] : 0]; if (k.none) continue; const x = i & 15, z = i >> 4 & 15, y = Y + (i >> 8);
      if (k.wet && !k.liquid) { const top = wetAt(at(x, y + 1, z)) ? 16 : 14; for (let f = 0; f < 6; f++) { const n = at(x + DIRS[f][0], y + DIRS[f][1], z + DIRS[f][2]); if (n < 0 || wetAt(n) || n > 0 && lookOf(n).solid && !(f === 0 && top < 16)) continue; box(clear, water, [0, 0, 0, 16, top, 16], x, y, z, f, false); } }
      const see = /stained_glass|:ice$|slime_block|honey_block|tinted_glass|_portal$/.test(k.name) ? clear : thick;
      if (!k.liquid) { const s = shapeOf(k); if (k.shape === undefined) lack.add(k.name); if (s) { real(see, k, s, x, y, z); continue; } }
      if (k.plant) {
        const lit = light(x, y, z), tint = k.tiles[1] < 0 ? number_(k.colour) : k.tint ? number_(k.tint) : 0xffffff;
        for (const [a, b, e, f] of [[1, 1, 15, 15], [15, 1, 1, 15]]) { const q = [[a, 16, b, 0, 0], [a, 0, b, 0, 16], [e, 0, f, 16, 16], [e, 16, f, 16, 0]]; for (const l of [q, [q[3], q[2], q[1], q[0]]]) for (const p of l) point(thick, x * 16 + p[0], y * 16 + p[1], z * 16 + p[2], k.tiles[1], p[3], p[4], lit, tint, 240); }
        continue;
      }
      if (k.liquid) {
        const above = at(x, y + 1, z), top = above > 0 && lookOf(above).liquid ? 16 : k.level;
        for (let f = 0; f < 6; f++) { const n = at(x + DIRS[f][0], y + DIRS[f][1], z + DIRS[f][2]); if (n < 0) continue; const l = lookOf(n); if (l.liquid || l.wet || l.solid && !(f === 0 && top < 16)) continue; box(k.liquid === 1 ? clear : thick, k, [0, 0, 0, 16, top, 16], x, y, z, f, false); }
        continue;
      }
      if (k.parts) { for (const b of k.parts) for (let f = 0; f < 6; f++) { const edge = f === 0 ? b[4] >= 16 : f === 1 ? b[1] <= 0 : f === 2 ? b[2] <= 0 : f === 3 ? b[5] >= 16 : f === 4 ? b[0] <= 0 : b[3] >= 16; if (edge && solidAt(x + DIRS[f][0], y + DIRS[f][1], z + DIRS[f][2])) continue; box(thick, k, b, x, y, z, f, false); } continue; }
      for (let f = 0; f < 6; f++) { const n = at(x + DIRS[f][0], y + DIRS[f][1], z + DIRS[f][2]); if (n < 0) continue; if (n > 0) { const l = lookOf(n); if (l.solid || l.id === k.id && !/leaves$/.test(k.name)) continue; } box(see, k, FULL, x, y, z, f, true); }
    }
  }
  if (SH.want.size) askShapes();
  return {thick: new Uint8Array(thick.b, 0, thick.n * 16), clear: new Uint8Array(clear.b, 0, clear.n * 16), x: X, z: Z, lack: [...lack]};
}

const M4 = {
  times(a, b) { const o = new Float32Array(16); for (let i = 0; i < 4; i++) for (let j = 0; j < 4; j++) o[i * 4 + j] = a[j] * b[i * 4] + a[4 + j] * b[i * 4 + 1] + a[8 + j] * b[i * 4 + 2] + a[12 + j] * b[i * 4 + 3]; return o; },
  lens(fov, ratio, near, far) { const f = 1 / Math.tan(fov / 2), o = new Float32Array(16); o[0] = f / ratio; o[5] = f; o[10] = (far + near) / (near - far); o[11] = -1; o[14] = 2 * far * near / (near - far); return o; },
  /** The view of somebody who looks along yaw and pitch. The place is taken away before, large numbers would tremble. */
  look(yaw, pitch) { const cy = Math.cos(yaw), sy = Math.sin(yaw), cp = Math.cos(pitch), sp = Math.sin(pitch); return new Float32Array([-cy, -sy * sp, sy * cp, 0, 0, cp, sp, 0, -sy, cy * sp, -cy * cp, 0, 0, 0, 0, 1]); }
};

class Walk {
  constructor(o) {
    Object.assign(this, o, {yaw: 0, pitch: 0.12, v: [0, 0, 0], ground: false, fly: false, keys: new Set(), meshes: new Map(), pages: 0, last: 0, target: null, aimed: null, locked: false, dead: false, handAt: 0, spaceAt: 0, sentAt: 0, sent: '', shown: false, problem: false, list: [], people: []});
    const at = L.walkAt; L.walkAt = null; this.p = at ? [at[0], at[1], at[2]] : [L.x, null, L.y];
    const gl = this.gl = this.cv.getContext('webgl2', {antialias: true, alpha: false}); if (!gl) { this.problem = true; this.note.textContent = t('walk_no_gl'); this.note.hidden = false; }
    else { this.world = this.program(SHADER.world, ['place', 'tile', 'more', 'tone']); this.plain = this.program(SHADER.plain, ['place', 'tone']); this.index = gl.createBuffer(); this.indexed = 0; this.loose = gl.createBuffer(); gl.enable(gl.DEPTH_TEST); gl.enable(gl.CULL_FACE); gl.blendFunc(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA); }
    this.names = h('canvas', {class: 'walk-names', 'aria-hidden': 'true'}); this.bar = h('div', {class: 'hotbar', role: 'toolbar', 'aria-label': t('walk_bar')}); this.word = h('div', {class: 'walk-word'}); this.cross = h('div', {class: 'cross', 'aria-hidden': 'true'});
    loadControls(); this.hint = h('div', {class: 'walk-hint'}); this.drawHint(); this.look_ = h('div', {class: 'walk-look'});
    const opt = (key, text, then) => h('label', {class: 'row nowrap'}, h('input', {type: 'checkbox', checked: WALK[key], onchange: (e) => { WALK[key] = e.target.checked; keepWalk(); if (then) then(); }}), t(text));
    this.panel = h('div', {class: 'walk-opts'}, opt('drops', 'walk_drops'), opt('seen', 'walk_seen', () => { this.worn = null; if (!WALK.seen) this.vanish(); else this.wear(); }), h('label', {class: 'row nowrap'}, t('walk_far'), h('input', {type: 'range', min: '3', max: '16', value: String(WALK.far), oninput: (e) => { WALK.far = +e.target.value; keepWalk(); }})), h('button', {type: 'button', class: 'btn small', onclick: () => { this.free(); this.things(); }}, t('nei_title')), h('button', {type: 'button', class: 'btn small', 'data-focus': 'controls', onclick: () => this.settings()}, t('controls')));
    this.pad = h('div', {class: 'walk-pad'}, [['forward', '▲'], ['left', '◀'], ['right', '▶'], ['back', '▼'], ['jump', '⤒'], ['sneak', '⤓']].map(([c, s]) => h('button', {type: 'button', class: 'pad-' + c, 'aria-label': t('do_' + c), onpointerdown: (e) => { e.preventDefault(); if (c === 'jump') this.press(); this.keys.add('@' + c); }, onpointerup: () => this.keys.delete('@' + c), onpointerleave: () => this.keys.delete('@' + c), oncontextmenu: (e) => e.preventDefault()}, s)), h('button', {type: 'button', class: 'pad-dig', 'aria-label': t('key_dig'), onclick: () => this.dig()}, '⛏'), h('button', {type: 'button', class: 'pad-put', 'aria-label': t('key_put'), onclick: (e) => this.use(e)}, '◼'));
    this.box.append(this.names, this.cross, this.look_, this.word, this.bar, this.hint, this.panel, this.pad); this.drawBar(); this.listen(); loadBag().then(() => { if (!this.dead) { this.drawBar(); this.wear(); } }).catch(() => {});
  }
  program([a, b], names) {
    const gl = this.gl, p = gl.createProgram(); for (const [k, s] of [[gl.VERTEX_SHADER, a], [gl.FRAGMENT_SHADER, b]]) { const x = gl.createShader(k); gl.shaderSource(x, s); gl.compileShader(x); if (!gl.getShaderParameter(x, gl.COMPILE_STATUS)) throw new Error(gl.getShaderInfoLog(x)); gl.attachShader(p, x); }
    names.forEach((n, i) => gl.bindAttribLocation(p, i, n)); gl.linkProgram(p); if (!gl.getProgramParameter(p, gl.LINK_STATUS)) throw new Error(gl.getProgramInfoLog(p));
    const u = {}; for (let i = 0; i < gl.getProgramParameter(p, gl.ACTIVE_UNIFORMS); i++) { const n = gl.getActiveUniform(p, i).name; u[n] = gl.getUniformLocation(p, n); } return {p, u};
  }

  /* pointer and keys */
  listen() {
    const c = this.cv, on = this.offs = [], add = (e, n, f, o) => { e.addEventListener(n, f, o); on.push(() => e.removeEventListener(n, f, o)); }; let touch = null;
    add(document, 'pointerlockchange', () => { this.locked = document.pointerLockElement === c; this.hint.hidden = this.locked; if (!this.locked) this.keys.clear(); clearInterval(this.repeat); });
    add(c, 'pointerdown', (e) => { c.focus({preventScroll: true}); if (e.pointerType === 'touch') { touch = [e.clientX, e.clientY]; this.hint.hidden = true; } else if (!this.locked && e.button === 0) this.grab(); });
    add(window, 'contextmenu', (e) => { if (this.quiet) { e.preventDefault(); e.stopImmediatePropagation(); } }, true); // Windows sends it with the release of the button, when a window may be open already
    add(c, 'mousedown', (e) => { if (!this.locked) return; e.preventDefault(); if (e.button === 2) this.quiet = true; this.down('Mouse' + e.button, e); }); add(window, 'mouseup', (e) => { if (e.button === 2 && this.quiet) setTimeout(() => { this.quiet = false; }, 250); if (this.locked) e.preventDefault(); this.up('Mouse' + e.button); });
    add(window, 'pointerup', () => { touch = null; }); add(window, 'blur', () => { clearInterval(this.repeat); this.keys.clear(); });
    add(c, 'pointermove', (e) => { let dx, dy; if (this.locked) { if (Math.abs(e.movementX) > 400 || Math.abs(e.movementY) > 400) return; const k = CONTROLS.speed / 100; dx = e.movementX * k * (CONTROLS.flipX ? -1 : 1); dy = e.movementY * k * (CONTROLS.flipY ? -1 : 1); } else if (touch) { dx = (touch[0] - e.clientX) * -2; dy = (touch[1] - e.clientY) * -2; touch = [e.clientX, e.clientY]; } else return; this.turn(dx, dy); });
    add(c, 'contextmenu', (e) => e.preventDefault()); add(c, 'wheel', (e) => { e.preventDefault(); const d = e.deltaY || e.deltaX; if (d) this.hold((WALK.at + (d > 0 !== CONTROLS.flipWheel ? 1 : 8)) % 9); }, {passive: false});
    add(c, 'keydown', (e) => {
      if (e.altKey || e.metaKey) return; const k = e.key.toLowerCase(); if (e.ctrlKey && (k === 'z' || k === 'y')) { e.preventDefault(); act(() => (k === 'z' ? this.pen.back() : this.pen.again()))(); return; }
      if (deedOf(e.code)) { e.preventDefault(); if (!e.repeat) this.down(e.code, e); }
    });
    add(c, 'keyup', (e) => this.up(e.code));
  }
  on(...deeds) { return deeds.some((d) => this.keys.has('@' + d) || CONTROLS.keys[d].some((c) => this.keys.has(c))); }
  down(code, e) { const d = deedOf(code); if (!d) return; this.keys.add(code); this.deed(d, code, e); }
  up(code) { this.keys.delete(code); if (this.repeats === code) { clearInterval(this.repeat); this.repeats = ''; } }
  /** What a key or a button of the mouse does at once. Walking looks only at what is held. */
  deed(d, code, e) {
    if (d === 'jump') { this.press(); return; }
    if (d === 'dig' || d === 'use') { const work = () => { if (d === 'dig') this.dig(); else this.use(e); }; clearInterval(this.repeat); this.repeats = code; this.repeat = setInterval(work, d === 'dig' ? 260 : 230); work(); return; }
    if (d === 'pick') this.pick(); else if (d.startsWith('bar')) this.hold(+d[3] - 1); else if (d === 'next') this.hold((WALK.at + 1) % 9); else if (d === 'prev') this.hold((WALK.at + 8) % 9);
    else if (d === 'things') { this.free(); this.things(); } else if (d === 'fly') { this.fly = !this.fly; this.tell(t(this.fly ? 'walk_flying' : 'walk_walking')); } else if (d === 'chat') { this.free(); this.say(); } else if (d === 'leave') { this.free(); this.leave(); } else if (d === 'heat') showHeat(!TK.show);
    else if (d === 'cause') { const a = this.aim(24), s = a && this.heatSpot(a.at[0], a.at[2], a.at[1]); if (s) { this.free(); act(() => openCause(s, L.dim))(); } else this.tell(t('tk_no_spot')); }
    else if (d === 'data') { const a = this.aim(24), l = this.aimLiving(a ? a.far : 6); if (l || a) { this.free(); act(() => (l ? (l.kind === 'player' ? openPlayerData(l.n.name) : openCreatureData(l.n))  : this.openData(a.at[0], a.at[2], a.at[1], STATES.list[a.id])))(); } }
    else if (d === 'far_less' || d === 'far_more') { WALK.far = Math.max(3, Math.min(16, WALK.far + (d === 'far_more' ? 1 : -1))); keepWalk(); this.tell(t('walk_far') + ' ' + WALK.far); }
  }
  settings() { this.free(); controlsWindow().then(() => { this.drawHint(); this.cv.focus({preventScroll: true}); }); }
  drawHint() { const k = (...d) => d.map(firstKey).join(' '); this.hint.replaceChildren(h('b', {}, t('walk_click')), h('span', {}, t('walk_keys', k('forward', 'left', 'back', 'right'), k('jump'), k('dig'), k('use'), k('things'), k('chat'), k('data')))); }
  grab() { try { const r = this.cv.requestPointerLock(); if (r && r.catch) r.catch(() => {}); } catch (e) { /* turning works by dragging too */ } }
  free() { this.keys.clear(); clearInterval(this.repeat); if (document.pointerLockElement === this.cv) document.exitPointerLock(); }
  turn(dx, dy) { this.yaw = (this.yaw + dx * 0.0024) % (2 * Math.PI); this.pitch = Math.max(-1.55, Math.min(1.55, this.pitch + dy * 0.0024)); }
  press() { const n = performance.now(); if (n - this.spaceAt < 300) { this.fly = !this.fly; this.v[1] = 0; this.tell(t(this.fly ? 'walk_flying' : 'walk_walking')); this.spaceAt = 0; } else this.spaceAt = n; }
  tell(text) { this.word.textContent = text; this.word.classList.remove('on'); void this.word.offsetWidth; this.word.classList.add('on'); }
  hold(n) { WALK.at = n; keepWalk(); this.drawBar(); this.wear(); this.tell(WALK.bar[n] ? itemTitle(blockName(WALK.bar[n])) : ''); }
  drawBar() { this.bar.replaceChildren(...WALK.bar.map((s, i) => slot(s ? {id: blockName(s), n: (NEI.of === S.at && NEI.slots[i] || {n: 1}).n} : null, () => { if (i === WALK.at) this.things(); else this.hold(i); this.cv.focus({preventScroll: true}); }, {'aria-pressed': String(i === WALK.at)}))); }
  /** The whole bag and the browser of things. */
  async things() { if (this.nei) return; try { await Promise.all([loadLibrary(), loadBag()]); if (!this.dead && !this.nei) this.nei = new Nei(this); } catch (e) { report(e); } }
  /** Players see what the figure of the administrator has on and holds. */
  wear() { clearTimeout(this.wearAt); if (!WALK.seen || NEI.of !== S.at) return; this.wearAt = setTimeout(() => { const s = NEI.slots, l = [103, 102, 101, 100, WALK.at, 150].map((n) => (s[n] ? blockName(s[n].id) : '')), k = l.join(); if (this.dead || k === this.worn) return; this.worn = k; this.edit({action: 'avatarwear', s: l}).catch(() => { this.worn = null; }); }, 350); }

  /* where things are */
  forward() { return [-Math.sin(this.yaw) * Math.cos(this.pitch), -Math.sin(this.pitch), Math.cos(this.yaw) * Math.cos(this.pitch)]; }
  boxesAt(x, y, z) { const i = this.land.get(x, y, z); if (i < 0) return null; const k = lookOf(i); if (k.walk) return []; return k.parts ? k.parts.map((b) => [b[0] / 16, b[1] / 16, b[2] / 16, b[3] / 16, /_(fence|wall|fence_gate)$/.test(k.name) ? 1.5 : b[4] / 16, b[5] / 16]) : [[0, 0, 0, 1, 1, 1]]; }
  hits(px, py, pz) {
    const e = 1e-4; for (let x = Math.floor(px - 0.3 + e); x <= Math.floor(px + 0.3 - e); x++) for (let z = Math.floor(pz - 0.3 + e); z <= Math.floor(pz + 0.3 - e); z++) for (let y = Math.floor(py) - 1; y <= Math.floor(py + 1.8 - e); y++) { const l = this.boxesAt(x, y, z); if (l) for (const b of l) if (px + 0.3 - e > x + b[0] && px - 0.3 + e < x + b[3] && pz + 0.3 - e > z + b[2] && pz - 0.3 + e < z + b[5] && py + 1.8 - e > y + b[1] && py + e < y + b[4]) return y + b[4]; }
    return null;
  }
  /** The first block on the way of the eyes, with the face that was hit. */
  aim(reach = 7) {
    if (this.p[1] === null) return null; const d = this.forward(), o = [this.p[0], this.p[1] + 1.62, this.p[2]], c = o.map(Math.floor), step = d.map(Math.sign), next = d.map((v, i) => (v ? ((v > 0 ? c[i] + 1 : c[i]) - o[i]) / v : Infinity)), gap = d.map((v) => (v ? Math.abs(1 / v) : Infinity)); let face = null;
    for (let far = 0; far < reach;) {
      const i = this.land.get(...c), k = i > 0 ? lookOf(i) : null;
      if (k && !k.none && !k.liquid) { let best = null; for (const b of k.parts || (k.plant ? [[2, 0, 2, 14, 13, 14]] : [[0, 0, 0, 16, 16, 16]])) { let lo = 0, hi = reach, f = null; for (let a = 0; a < 3; a++) { const from = c[a] + b[a] / 16, to = c[a] + b[a + 3] / 16; if (!d[a]) { if (o[a] < from || o[a] > to) lo = Infinity; continue; } let p = (from - o[a]) / d[a], q = (to - o[a]) / d[a]; if (p > q) [p, q] = [q, p]; if (p > lo) { lo = p; f = a; } hi = Math.min(hi, q); } if (lo <= hi && (!best || lo < best.far)) best = {far: lo, axis: f}; } if (best) { const n = [0, 0, 0]; if (best.axis !== null) n[best.axis] = -step[best.axis]; else if (face) face.forEach((v, a) => { n[a] = v; }); return {at: c, id: i, n, far: best.far, hit: o.map((v, a) => v + d[a] * best.far - c[a])}; } }
      const a = next[0] < next[1] ? (next[0] < next[2] ? 0 : 2) : next[1] < next[2] ? 1 : 2; far = next[a]; next[a] += gap[a]; c[a] += step[a]; face = [0, 0, 0]; face[a] = -step[a];
    }
    return null;
  }
  /** A creature or a player on the way of the eyes, closer than a block. */
  aimLiving(most) { const d = this.forward(), o = [this.p[0], this.p[1] + 1.62, this.p[2]]; let best = null; for (const [kind, n, [x, z, y], w, hh] of this.list) { let lo = 0, hi = Math.min(6, most); for (const [a, from, to] of [[0, x - w, x + w], [1, y, y + hh], [2, z - w, z + w]]) { let p = (from - o[a]) / d[a], q = (to - o[a]) / d[a]; if (p > q) [p, q] = [q, p]; lo = Math.max(lo, p); hi = Math.min(hi, q); } if (lo <= hi && (!best || lo < best.far)) best = {far: lo, kind, n}; } return best; }

  /* hands */
  dig() {
    if (this.p[1] === null) return; const a = this.aim(), l = this.aimLiving(a ? a.far : 6); if (l) { if (l.kind === 'npc' && l.n.id) this.edit({action: 'hurt', id: l.n.id, n: 7}).catch(report); return; } if (!a) return; const s = STATES.list[a.id], k = lookOf(a.id), p = k.props, empty = k.wet ? 'minecraft:water' : 'minecraft:air', [x, y, z] = a.at;
    const sent = (fn) => { if (WALK.drops) { this.edit({action: 'dig', x, h: y, y: z}).catch(report); this.pen.begin(); this.pen.stroke.set(a.at.join(), s); this.land.set(x, y, z, stateId(empty)); this.pen.end(); } else fn(); };
    sent(() => { this.pen.begin(); this.pen.put(x, y, z, empty); if (p.half && /_door$|tall_|large_fern|sunflower|lilac|rose_bush|peony/.test(k.name)) { const o = y + (p.half === 'lower' ? 1 : -1); if (blockName(STATES.list[Math.max(0, this.land.get(x, o, z))]) === k.name) this.pen.put(x, o, z, 'minecraft:air'); } this.pen.end(); });
  }
  pick() { const a = this.aim(24); if (!a) return; const s = STATES.list[a.id].replace(/\[.*(waterlogged|half=(upper|lower)).*\]$/, ''), has = WALK.bar.indexOf(s); if (has >= 0) { this.hold(has); return; } WALK.bar[WALK.at] = s; if (NEI.of === S.at) { NEI.slots[WALK.at] = {id: blockName(s), n: 64, ...(s.includes('[') ? {state: s} : {})}; keepBag(); } keepWalk(); this.drawBar(); this.wear(); this.tell(lookOf(a.id).title); }
  use(e) {
    if (this.p[1] === null) return; const a = this.aim(), l = this.aimLiving(a ? a.far : 6), sneak = this.on('sneak'); const menu = (items) => { this.free(); popup({clientX: innerWidth / 2, clientY: innerHeight / 2}, items); };
    if (l) { menu(l.kind === 'player' ? playerItems(l.n) : this.residentItems(l.n)); return; } if (!a) return; const [x, y, z] = a.at, s = STATES.list[a.id], k = lookOf(a.id), p = {...k.props};
    if (!sneak) {
      if (/_sign$/.test(k.name)) { this.free(); act(() => this.openSign(x, y, z))(); return; } if (this.keepsThings(x, y, z)) { this.free(); act(() => this.openChest(x, y, z))(); return; }
      if (p.open !== undefined && !/iron_|barrel/.test(k.name)) { p.open = p.open === 'true' ? 'false' : 'true'; this.pen.begin(); this.pen.put(x, y, z, withProps(k.name, p)); if (/_door$/.test(k.name)) { const o = y + (p.half === 'lower' ? 1 : -1), i = this.land.get(x, o, z); if (i > 0 && lookOf(i).name === k.name) this.pen.put(x, o, z, withProps(k.name, {...lookOf(i).props, open: p.open})); } this.pen.end(); return; }
      if (k.name === 'minecraft:lever') { p.powered = p.powered === 'true' ? 'false' : 'true'; this.pen.one(x, y, z, withProps(k.name, p)); return; }
    }
    const soft = k.plant || /:(snow|water|lava|vine|fire)$/.test(k.name) && k.name !== 'minecraft:snow_block', to = soft ? a.at : a.at.map((v, i) => v + a.n[i]); if (!soft && !a.n.some(Boolean)) return; const id = WALK.bar[WALK.at]; if (!id) return; const name = blockName(id), egg = /^(.+)_spawn_egg$/.exec(name);
    if (egg) { this.edit({action: 'npcat', id: egg[1], x: to[0], h: to[1], y: to[2], n: 1}).catch(report); return; }
    const liquid = {'minecraft:water_bucket': 'minecraft:water', 'minecraft:lava_bucket': 'minecraft:lava', 'minecraft:flint_and_steel': 'minecraft:fire', 'minecraft:redstone': 'minecraft:redstone_wire', 'minecraft:string': 'minecraft:tripwire', 'minecraft:wheat_seeds': 'minecraft:wheat'}[name], i = itemById(name); if (!liquid && !(i ? i.b : library() && library().blocks[name]) && library()) { this.tell(t('walk_no_block', itemTitle(name))); return; }
    const states = liquid ? [[to, liquid]] : placedStates(id, a.n, a.hit, this.yaw, this.pitch, to), body = lookOf(stateId(states[0][1])), me = this.p; if (!body.walk && to[0] + 1 > me[0] - 0.3 && to[0] < me[0] + 0.3 && to[2] + 1 > me[2] - 0.3 && to[2] < me[2] + 0.3 && to[1] + 1 > me[1] + 0.01 && to[1] < me[1] + 1.8 && !body.parts) return;
    this.pen.begin(); for (const [q, st] of states) { const was = this.land.get(...q); if (was > 0 && !lookOf(was).liquid && !lookOf(was).plant && q === states[0][0] && !soft) break; this.pen.put(...q, st); } this.pen.end();
  }

  /* moving */
  wanted() { const cx = Math.floor(this.p[0] / 16), cz = Math.floor(this.p[2] / 16), r = WALK.far + 1, l = []; for (let x = -r; x <= r; x++) for (let z = -r; z <= r; z++) if (x * x + z * z <= (r + 0.5) ** 2) l.push([cx + x, cz + z]); return l; }
  jump(x, z, y) { this.p = [x, y === undefined ? null : y, z]; this.v = [0, 0, 0]; }
  stand() { const x = Math.floor(this.p[0]), z = Math.floor(this.p[2]), v = this.land.column(x, z, L.dim.includes('nether') ? 100 : null); if (!v) { const c = this.land.chunk(x >> 4, z >> 4); if (c && c.none) { this.p[1] = 100; this.fly = true; } return; } const o = v.over.find(([, i]) => !lookOf(i).walk); this.p[1] = (o ? o[0] : v.y) + 1; for (let i = 0; i < 60 && this.hits(...this.p) !== null; i++) this.p[1]++; }
  move(dt) {
    if (this.p[1] === null) { this.stand(); return; } const c = this.land.chunk(Math.floor(this.p[0]) >> 4, Math.floor(this.p[2]) >> 4); if (!c || !c.ready && !c.none) return;
    const on = (d) => this.on(d), f = (on('forward') ? 1 : 0) - (on('back') ? 1 : 0), s = (on('right') ? 1 : 0) - (on('left') ? 1 : 0), run = on('run'), sneak = on('sneak'), len = Math.hypot(f, s) || 1, inside = lookOf(Math.max(0, this.land.get(Math.floor(this.p[0]), Math.floor(this.p[1] + 0.4), Math.floor(this.p[2])))), wet = inside.liquid > 0, climbs = /:(ladder|vine|.*_vines.*|scaffolding)$/.test(inside.name);
    const speed = this.fly ? (run ? 26 : 11) : wet ? 3 : sneak ? 1.4 : run ? 5.8 : 4.4, dx = Math.sin(this.yaw), dz = Math.cos(this.yaw), wx = (-dx * f - dz * s) / len * speed, wz = (dz * f - dx * s) / len * speed, soft = Math.min(1, dt * (this.fly || this.ground ? 14 : 5));
    this.v[0] += (wx - this.v[0]) * soft; this.v[2] += (wz - this.v[2]) * soft;
    if (this.fly) this.v[1] += (((on('jump') ? 1 : 0) - (sneak ? 1 : 0)) * (run ? 18 : 9) - this.v[1]) * soft; else if (wet) this.v[1] += ((on('jump') ? 3.4 : -1.6) - this.v[1]) * Math.min(1, dt * 5); else if (climbs) this.v[1] = on('jump') || f > 0 ? 3 : sneak ? 0 : -2.4; else { this.v[1] = Math.max(-60, this.v[1] - 32 * dt); if (on('jump') && this.ground) { this.v[1] = 9; this.ground = false; } }
    const n = Math.max(1, Math.ceil(Math.max(...this.v.map(Math.abs)) * dt / 0.25));
    for (let i = 0; i < n; i++) {
      const q = dt / n, p = this.p; for (const a of [0, 2]) { const was = p[a]; p[a] += this.v[a] * q; const h_ = this.hits(...p); if (h_ !== null) { if ((this.ground || wet) && h_ - p[1] <= 0.6 && this.hits(p[0], h_ + 0.001, p[2]) === null) p[1] = h_ + 0.001; else { p[a] = was; this.v[a] = 0; } } }
      const was = p[1]; p[1] += this.v[1] * q; const h_ = this.hits(...p); this.ground = false; if (h_ !== null) { if (this.v[1] <= 0) { p[1] = h_ <= was + 0.01 ? h_ + 0.0005 : was; this.ground = true; if (this.fly) this.fly = false; } else p[1] = was; this.v[1] = 0; }
    }
    if (this.p[1] < -90 && !this.fly) { this.fly = true; this.v[1] = 0; }
  }
  /** Players see the administrator as a figure. */
  show(time) {
    if (!WALK.seen || this.p[1] === null || time - this.sentAt < 260 || document.hidden) return; const p = this.p, body = {action: 'avatar', x: Math.round(p[0] * 100), h: Math.round(p[1] * 100), y: Math.round(p[2] * 100), n: Math.round(this.yaw * 180 / Math.PI)}, key = JSON.stringify(body); if (key === this.sent && time - this.sentAt < 5000) return; this.sentAt = time + 1e6; this.sent = key; this.shown = true;
    this.edit(body).catch(() => {}).finally(() => { this.sentAt = performance.now(); });
  }
  vanish() { if (this.shown) { this.shown = false; this.edit({action: 'avatargone'}).catch(() => {}); } }

  /* drawing */
  loadPages() {
    const l = library(), gl = this.gl; if (!l || !l.pages) return; shapesFor(l); const more = Math.max(0, Math.min(EXTRA_TILES / 4096, 15 - l.pages, gl.getParameter(gl.MAX_ARRAY_TEXTURE_LAYERS) - l.pages)); if (this.pagesOf !== l.hash) { if (this.tex) gl.deleteTexture(this.tex); this.tex = gl.createTexture(); this.pagesOf = l.hash; this.have = new Set(); this.cut = 0; this.cutOf = SH.data; gl.bindTexture(gl.TEXTURE_2D_ARRAY, this.tex); gl.texStorage3D(gl.TEXTURE_2D_ARRAY, 5, gl.RGBA8, 1024, 1024, l.pages + more); gl.texParameteri(gl.TEXTURE_2D_ARRAY, gl.TEXTURE_MIN_FILTER, gl.NEAREST_MIPMAP_LINEAR); gl.texParameteri(gl.TEXTURE_2D_ARRAY, gl.TEXTURE_MAG_FILTER, gl.NEAREST); gl.texParameteri(gl.TEXTURE_2D_ARRAY, gl.TEXTURE_MAX_LEVEL, 4); }
    if (this.cutOf !== SH.data) { this.cut = 0; this.cutOf = SH.data; } const last = Math.min(SH.data.length, more * 4096); if (this.have.size >= l.pages && this.cut >= last) return; let fresh = false; gl.bindTexture(gl.TEXTURE_2D_ARRAY, this.tex);
    for (; this.cut < last; this.cut++) { const n = this.cut % 4096; gl.texSubImage3D(gl.TEXTURE_2D_ARRAY, 0, n % 64 * 16, (n >> 6) * 16, l.pages + (this.cut >> 12), 16, 16, 1, gl.RGBA, gl.UNSIGNED_BYTE, SH.data[this.cut]); fresh = true; }
    for (let i = 0; i < l.pages; i++) { if (this.have.has(i)) continue; const img = atlasPage(l, i); if (!img) continue; gl.pixelStorei(gl.UNPACK_PREMULTIPLY_ALPHA_WEBGL, false); gl.texSubImage3D(gl.TEXTURE_2D_ARRAY, 0, 0, 0, i, img.width, img.height, 1, gl.RGBA, gl.UNSIGNED_BYTE, img); this.have.add(i); fresh = true; } if (fresh) gl.generateMipmap(gl.TEXTURE_2D_ARRAY);
  }
  buffer(data) { const gl = this.gl; if (!data.length) return null; const quads = data.length / 64; this.need(quads); const v = gl.createVertexArray(), b = gl.createBuffer(); gl.bindVertexArray(v); gl.bindBuffer(gl.ARRAY_BUFFER, b); gl.bufferData(gl.ARRAY_BUFFER, data, gl.STATIC_DRAW); for (let i = 0; i < 4; i++) gl.enableVertexAttribArray(i); gl.vertexAttribPointer(0, 3, gl.SHORT, false, 16, 0); gl.vertexAttribIPointer(1, 1, gl.UNSIGNED_SHORT, 16, 6); gl.vertexAttribPointer(2, 4, gl.UNSIGNED_BYTE, false, 16, 8); gl.vertexAttribPointer(3, 4, gl.UNSIGNED_BYTE, false, 16, 12); gl.bindBuffer(gl.ELEMENT_ARRAY_BUFFER, this.index); gl.bindVertexArray(null); return {v, b, n: quads * 6}; }
  need(quads) { if (quads <= this.indexed) return; const gl = this.gl, n = this.indexed = Math.max(20000, quads * 2), a = new Uint32Array(n * 6); for (let i = 0, p = 0, q = 0; i < n; i++, q += 4) { a[p++] = q; a[p++] = q + 1; a[p++] = q + 2; a[p++] = q; a[p++] = q + 2; a[p++] = q + 3; } gl.bindVertexArray(null); gl.bindBuffer(gl.ELEMENT_ARRAY_BUFFER, this.index); gl.bufferData(gl.ELEMENT_ARRAY_BUFFER, a, gl.STATIC_DRAW); }
  drop(m) { const gl = this.gl; for (const x of [m.thick, m.clear]) if (x) { gl.deleteVertexArray(x.v); gl.deleteBuffer(x.b); } }
  frame(time, {g, day, creatures, items, players: people}) {
    const dt = Math.min(0.1, (time - (this.last || time)) / 1000); this.last = time; if (this.problem) return; const gl = this.gl, lib = library();
    const led = L.follow && people.find(([p]) => p.name === L.follow); if (led) { const [x, z, y] = led[1]; const f = this.forward(), back = 5; this.p = [x - f[0] * back, y + 1.4 - f[1] * back - 0.6, z - f[2] * back]; this.v = [0, 0, 0]; this.fly = true; } else { this.move(dt); this.show(time); } L.x = this.p[0]; L.y = this.p[2];
    if (gl.canvas.width !== this.w || gl.canvas.height !== this.hh) { this.w = gl.canvas.width; this.hh = gl.canvas.height; gl.viewport(0, 0, this.w, this.hh); }
    const nether = L.dim.includes('nether'), end = L.dim === 'minecraft:the_end', base = nether ? [0.2, 0.05, 0.04] : end ? [0.05, 0.03, 0.08] : [0.5, 0.71, 1], sky = nether || end ? base : base.map((v, i) => v * day + [0.02, 0.03, 0.09][i] * (1 - day)), sun = nether || end ? 0.45 : day; gl.clearColor(...sky, 1); gl.clear(gl.COLOR_BUFFER_BIT | gl.DEPTH_BUFFER_BIT); if (this.p[1] === null) return;
    this.loadPages(); const eye = [this.p[0], this.p[1] + 1.62, this.p[2]], far = WALK.far * 16, view = M4.times(M4.lens(1.25 * Math.min(1, 0.6 + this.w / this.hh * 0.25), this.w / this.hh, 0.08, far * 1.7 + 200), M4.look(this.yaw, this.pitch)), cx = Math.floor(eye[0] / 16), cz = Math.floor(eye[2] / 16);
    const order = []; for (const c of this.land.chunks.values()) if (c.ready) { const d = Math.hypot(c.cx + 0.5 - eye[0] / 16, c.cz + 0.5 - eye[2] / 16); if (d <= WALK.far + 1) order.push([d, c]); } order.sort((a, b) => a[0] - b[0]);
    const until = performance.now() + (this.meshes.size < 9 ? 40 : 9), look = lib ? lib.hash : ''; let made = 0; const keep = new Set();
    for (const [, c] of order) { const key = this.land.key(c.cx, c.cz); keep.add(key); let m = this.meshes.get(key); if (m && m.rev === c.rev && m.look === look && !(m.v !== SH.version && m.lack.some((n) => SH.blocks.has(n)))) { if (m) m.v = SH.version; continue; } if (performance.now() > until && made) continue; const four = [[1, 0], [-1, 0], [0, 1], [0, -1]].every(([a, b]) => { const n = this.land.chunk(c.cx + a, c.cz + b); return n && (n.ready || n.none) || Math.abs(c.cx + a - cx) > WALK.far || Math.abs(c.cz + b - cz) > WALK.far; }); if (!four && !m && order.length > 4) continue; const x = chunkMesh(this.land, c); if (m) this.drop(m); this.meshes.set(key, m = {rev: c.rev, look, v: SH.version, lack: x.lack, x: x.x, z: x.z, thick: this.buffer(x.thick), clear: this.buffer(x.clear)}); made++; }
    for (const [k, m] of this.meshes) if (!keep.has(k)) { this.drop(m); this.meshes.delete(k); }
    const w = this.world; gl.useProgram(w.p); gl.uniformMatrix4fv(w.u.eye, false, view); gl.uniform3f(w.u.camera, 0, 0, 0); gl.uniform1f(w.u.day, sun); gl.uniform4f(w.u.sky, ...sky, 1); gl.uniform1f(w.u.far, far); gl.activeTexture(gl.TEXTURE0); if (this.tex) gl.bindTexture(gl.TEXTURE_2D_ARRAY, this.tex); gl.uniform1i(w.u.pages, 0);
    const f = this.forward(), ahead = (m) => { const x = m.x + 8 - eye[0], z = m.z + 8 - eye[2]; return x * f[0] + z * f[2] > -24 - Math.abs(f[1]) * 200; }; const list = order.map(([, c]) => this.meshes.get(this.land.key(c.cx, c.cz))).filter((m) => m && ahead(m));
    const draw = (b) => { if (!b) return; gl.bindVertexArray(b.v); gl.drawElements(gl.TRIANGLES, b.n, gl.UNSIGNED_INT, 0); }; gl.disable(gl.BLEND); gl.uniform1f(w.u.glassy, 0); for (const m of list) { gl.uniform3f(w.u.origin, m.x - eye[0], -eye[1], m.z - eye[2]); draw(m.thick); }
    this.drawLiving(view, eye, creatures, items, people, Math.max(0.35, sun)); if (TK.show) walkHeat(this, view, eye); this.aimed = this.aim(); this.drawFrame(view, eye);
    gl.useProgram(w.p); gl.enable(gl.BLEND); gl.depthMask(false); gl.uniform1f(w.u.glassy, 1); for (const m of list.reverse()) { gl.uniform3f(w.u.origin, m.x - eye[0], -eye[1], m.z - eye[2]); draw(m.clear); } gl.depthMask(true); gl.disable(gl.BLEND); gl.bindVertexArray(null);
    this.drawNames(view, eye); const a = this.aimed; const text = a ? lookOf(a.id).title : ''; if (this.look_.textContent !== text) this.look_.textContent = text; this.box.classList.toggle('under', lookOf(Math.max(0, this.land.get(...eye.map(Math.floor)))).liquid > 0);
  }
  /** Coloured boxes: creatures, players, things on the ground. */
  drawLiving(view, eye, creatures, items, people, light) {
    const pts = [], col = []; this.list = []; const css = {}; const rgb_ = (c) => css[c] || (css[c] = (() => { const x = Walk.ink || (Walk.ink = h('canvas', {width: 1, height: 1}).getContext('2d', {willReadFrequently: true})); x.fillStyle = c; x.fillRect(0, 0, 1, 1); return [...x.getImageData(0, 0, 1, 1).data]; })());
    const cube = (x, y, z, w, hh, d, c, turn = 0) => { const cs = Math.cos(turn), sn = Math.sin(turn), [r, g, b] = rgb_(c); CORNERS.forEach((q, f) => { const s = SHADES[f] / 255, v = q.map((p) => { const a = (p[0] - 0.5) * w, e = (p[2] - 0.5) * d; return [x + a * cs + e * sn, y + p[1] * hh, z - a * sn + e * cs]; }); for (const i of [0, 1, 2, 0, 2, 3]) { pts.push(v[i][0] - eye[0], v[i][1] - eye[1], v[i][2] - eye[2]); col.push(r * s, g * s, b * s, 255); } }); };
    if (!this.figures) this.figures = new Figures(this); if (!this.lastAt) this.lastAt = new Map(); const seen = new Map();
    for (const [n, [x, z, y]] of creatures) { const q = n.name.toLowerCase(), big = /ghast|dragon|ravager|warden/.test(q), wide = big ? 1 : /cow|pig|sheep|horse|spider|hoglin|goat|camel|donkey|llama|polar/.test(q) ? 0.45 : /slime|magma/.test(q) ? 0.5 : /chicken|bat|rabbit|bee|cat|silverfish|parrot|allay|vex/.test(q) ? 0.2 : 0.3, hh = big ? 2.4 : wide === 0.45 ? 1.2 : wide === 0.5 ? 1 : wide === 0.2 ? 0.6 : 1.85, hot = TK.show ? heatOfCreature(n, L.dim) : null, c = hot ? hot.colour : FRIENDLY.test(n.name) ? '#5fa873' : nameColour(n.name); const was = this.lastAt.get(n.id), moving = was && Math.hypot(was[0] - x, was[1] - z) > 0.002; if (n.id) seen.set(n.id, [x, z, moving ? performance.now() : was ? was[2] : 0]); if (this.figures.creature(n, [x, y, z], n.way === undefined ? 0 : -n.way * Math.PI / 180, performance.now() - (seen.get(n.id) || [0, 0, 0])[2] < 250, eye, hot ? rgb_(c).map((v) => 0.35 + v / 255 * 0.65).slice(0, 3) : null)) { this.list.push(['npc', n, [x, z, y], wide, hh]); continue; } cube(x, y, z, wide * 2, hh * 0.72, wide * 1.6, c); cube(x, y + hh * 0.72, z, wide * 1.5, hh * 0.28, wide * 1.5, '#d9c7a8'); this.list.push(['npc', n, [x, z, y], wide, hh]); } this.lastAt = seen;
    const near = people.filter(([p]) => !p.dead).map(([p, [x, z, y]]) => ({p, away: Math.hypot(x - eye[0], y - eye[1], z - eye[2])})); lookAtClothes(near);
    for (const [p, [x, z, y, way, v]] of people) { if (p.dead) continue; if (this.figures.add(p.name, [x, y, z], way, v > 0.3, p.held, eye)) { this.list.push(['player', p, [x, z, y], 0.3, 1.85]); continue; } const c = nameColour(p.name), s = v > 0.3 ? Math.sin(performance.now() / 110) * 0.22 : 0, sn = Math.sin(way), cs = Math.cos(way); cube(x + sn * s, y, z + cs * s, 0.24, 0.72, 0.24, '#34406e', way); cube(x - sn * s, y, z - cs * s, 0.24, 0.72, 0.24, '#2c375f', way); cube(x, y + 0.72, z, 0.5, 0.68, 0.27, c, way); cube(x + cs * 0.36, y + 0.72, z - sn * 0.36, 0.2, 0.66, 0.2, '#c99a78', way); cube(x - cs * 0.36, y + 0.72, z + sn * 0.36, 0.2, 0.66, 0.2, '#c99a78', way); cube(x, y + 1.4, z, 0.48, 0.44, 0.48, '#d8ab88', way); cube(x, y + 1.72, z, 0.5, 0.14, 0.5, '#4a3320', way); this.list.push(['player', p, [x, z, y], 0.3, 1.85]); }
    for (const [n, [x, z, y]] of items) if (thingIds().has(n.name)) this.figures.lying(thingIds().get(n.name), [x, y, z], eye); else cube(x, y + 0.18 + Math.sin(performance.now() / 400) * 0.05, z, 0.22, 0.22, 0.22, '#f3dd9a', performance.now() / 700);
    if (pts.length) this.loosely(view, pts, col, this.gl.TRIANGLES, light); this.figures.draw(view, light);
  }
  drawFrame(view, eye) { const a = this.aimed; if (!a) return; const k = lookOf(a.id), pts = [], col = [], e = 0.003; for (const b of k.parts || (k.plant ? [[2, 0, 2, 14, 13, 14]] : [[0, 0, 0, 16, 16, 16]])) { const lo = [0, 1, 2].map((i) => a.at[i] + b[i] / 16 - e - eye[i]), hi = [0, 1, 2].map((i) => a.at[i] + b[i + 3] / 16 + e - eye[i]); for (const [p, q] of [[0, 1], [1, 3], [3, 2], [2, 0], [4, 5], [5, 7], [7, 6], [6, 4], [0, 4], [1, 5], [2, 6], [3, 7]]) for (const n of [p, q]) { pts.push(n & 1 ? hi[0] : lo[0], n & 4 ? hi[1] : lo[1], n & 2 ? hi[2] : lo[2]); col.push(10, 10, 10, 255); } } this.loosely(view, pts, col, this.gl.LINES, 1); }
  loosely(view, pts, col, kind, light) { const gl = this.gl, n = pts.length / 3, b = new ArrayBuffer(n * 16), f = new Float32Array(b), u = new Uint8Array(b); for (let i = 0; i < n; i++) { f[i * 4] = pts[i * 3]; f[i * 4 + 1] = pts[i * 3 + 1]; f[i * 4 + 2] = pts[i * 3 + 2]; u.set(col.slice(i * 4, i * 4 + 4), i * 16 + 12); } gl.useProgram(this.plain.p); gl.uniformMatrix4fv(this.plain.u.eye, false, view); gl.uniform3f(this.plain.u.light, light, light, light); gl.bindVertexArray(null); gl.bindBuffer(gl.ARRAY_BUFFER, this.loose); gl.bufferData(gl.ARRAY_BUFFER, b, gl.STREAM_DRAW); gl.enableVertexAttribArray(0); gl.enableVertexAttribArray(1); gl.disableVertexAttribArray(2); gl.disableVertexAttribArray(3); gl.vertexAttribPointer(0, 3, gl.FLOAT, false, 16, 0); gl.vertexAttribPointer(1, 4, gl.UNSIGNED_BYTE, false, 16, 12); gl.drawArrays(kind, 0, n); }
  drawNames(view, eye) {
    const cv = this.names, x = cv.getContext('2d'); if (cv.width !== this.w || cv.height !== this.hh) { cv.width = this.w; cv.height = this.hh; } x.clearRect(0, 0, cv.width, cv.height); const z = devicePixelRatio || 1; x.textAlign = 'center'; x.textBaseline = 'bottom'; x.lineJoin = 'round';
    const at = (px, py, pz) => { const v = [px - eye[0], py - eye[1], pz - eye[2], 1], o = [0, 1, 3].map((i) => view[i] * v[0] + view[4 + i] * v[1] + view[8 + i] * v[2] + view[12 + i]); return o[2] <= 0.1 ? null : [(o[0] / o[2] + 1) / 2 * this.w, (1 - o[1] / o[2]) / 2 * this.hh, o[2]]; };
    const put = (text, p, colour, size) => { if (!p) return; x.font = `600 ${size * z}px "Segoe UI",system-ui,sans-serif`; x.lineWidth = 3.5 * z; x.strokeStyle = 'rgb(0 0 0/.75)'; x.strokeText(text, p[0], p[1]); x.fillStyle = colour; x.fillText(text, p[0], p[1]); };
    if (L.names) for (const [kind, n, [a, c, b], , hh] of this.list) { const p = at(a, b + hh + 0.2, c); if (!p || p[2] > (kind === 'player' ? 160 : 18)) continue; put(n.name, p, kind === 'player' ? nameColour(n.name) : '#ffe3da', kind === 'player' ? 14 : 12); }
    if (TK.show) walkHeatWords(put, at, eye); const f = found(); if (f && f.list) for (const c of f.list) if (c.dim === L.dim) { const p = at(c.x + 0.5, c.h + 1.3, c.y + 0.5); if (p) put('▼ ' + (f.id ? '× ' + num(c.n) : c.name) + (p[2] > 6 ? ` (${Math.round(p[2])} m)` : ''), p, '#ffc83c', 13); }
  }
  /** On the small map an arrow shows where the eyes look. */
  arrow(c, x, y, z) { c.save(); c.translate(x, y); c.rotate(Math.atan2(this.forward()[2], this.forward()[0])); c.fillStyle = '#fff'; c.strokeStyle = '#000'; c.lineWidth = z; c.beginPath(); c.moveTo(8 * z, 0); c.lineTo(-5 * z, -5 * z); c.lineTo(-2 * z, 0); c.lineTo(-5 * z, 5 * z); c.closePath(); c.fill(); c.stroke(); c.restore(); }
  close() { if (this.nei) this.nei.close(false); this.dead = true; this.free(); clearTimeout(this.wearAt); sendBag(); clearInterval(this.repeat); for (const f of this.offs || []) f(); this.vanish(); if (this.gl) { for (const m of this.meshes.values()) this.drop(m); const x = this.gl.getExtension('WEBGL_lose_context'); if (x) x.loseContext(); } }
}

/** The state of a block that somebody places, as the game itself would choose it: [[place, state], …]. */
function placedStates(given, n, hit, yaw, pitch, to) {
  const name = blockName(given), p = propsOf(given); if (Object.keys(p).length) return [[to, given]]; const short = name.split(':')[1], sides = ['south', 'west', 'north', 'east'], look = sides[(Math.round(yaw / (Math.PI / 2)) % 4 + 4) % 4], back = {south: 'north', north: 'south', west: 'east', east: 'west'}, face = n[0] > 0 ? 'east' : n[0] < 0 ? 'west' : n[2] > 0 ? 'south' : n[2] < 0 ? 'north' : n[1] > 0 ? 'up' : 'down', wall = !n[1], high = n[1] < 0 || wall && hit[1] % 1 > 0.5, one = (o, s = name) => [[to, withProps(s, o)]], up = [to[0], to[1] + 1, to[2]];
  if (/(_log|_wood|_stem|_hyphae|_pillar|^basalt|_basalt|hay_block|bone_block|^chain|_chain|muddy_mangrove_roots|froglight|^deepslate)$/.test(short) && !/mushroom_stem|pumpkin_stem|melon_stem/.test(short)) return one({axis: n[0] ? 'x' : n[2] ? 'z' : 'y'});
  if (/_slab$/.test(short)) return one({type: high ? 'top' : 'bottom'}); if (/_stairs$/.test(short)) return one({facing: look, half: high ? 'top' : 'bottom'});
  if (/_door$/.test(short)) return [[to, withProps(name, {facing: look, half: 'lower'})], [up, withProps(name, {facing: look, half: 'upper'})]]; if (/_bed$/.test(short)) { const d = {south: [0, 1], north: [0, -1], east: [1, 0], west: [-1, 0]}[look]; return [[to, withProps(name, {facing: look, part: 'foot'})], [[to[0] + d[0], to[1], to[2] + d[1]], withProps(name, {facing: look, part: 'head'})]]; }
  if (/_trapdoor$/.test(short)) return one({facing: wall ? face : back[look], half: high ? 'top' : 'bottom'}); if (/_fence_gate$/.test(short)) return one({facing: look});
  if (/torch$/.test(short) && wall) return one({facing: face}, name.replace(/torch$/, 'wall_torch')); if (/^(ladder|tripwire_hook)$/.test(short)) return one({facing: wall ? face : back[look]});
  if (/_button$|^lever$/.test(short)) return one({face: wall ? 'wall' : n[1] > 0 ? 'floor' : 'ceiling', facing: wall ? face : look}); if (/_sign$/.test(short) && !/hanging/.test(short)) return wall ? one({facing: face}, name.replace(/_sign$/, '_wall_sign')) : one({rotation: String(Math.round((yaw + Math.PI) / (Math.PI / 8)) & 15)});
  if (/^(piston|sticky_piston|dispenser|dropper|barrel|command_block)$/.test(short)) return one({facing: pitch > 0.8 ? 'up' : pitch < -0.8 ? 'down' : back[look]}); if (short === 'observer') return one({facing: pitch > 0.8 ? 'down' : pitch < -0.8 ? 'up' : look}); if (short === 'hopper') return one({facing: wall ? back[face] : 'down'});
  if (/^(furnace|blast_furnace|smoker|chest|trapped_chest|ender_chest|carved_pumpkin|jack_o_lantern|loom|stonecutter|lectern|bee_nest|beehive|repeater|comparator|campfire|soul_campfire|chiseled_bookshelf|.*_glazed_terracotta)$/.test(short)) return one({facing: short.includes('campfire') ? look : back[look]}); if (/anvil$/.test(short)) return one({facing: {south: 'west', west: 'north', north: 'east', east: 'south'}[look]});
  return [[to, name]];
}
