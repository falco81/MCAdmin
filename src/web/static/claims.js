'use strict';
/* Claimed and permanently loaded chunks of the whole server, drawn over the map. */

const CL = {of: '', data: null, at: new Map(), side: true, timer: 0};
const claimColour = (x) => x.colour || (x.kind === 'game' ? '#9fb4c4' : nameColour(x.key));
const claimName = (x) => x.kind === 'game' ? t('claims_game') : x.kind === 'mod' ? t('claims_mod', x.name) : x.name;
async function loadClaims() {
  const id = S.at, d = await sapi('world/claims'); if (S.at !== id) return;
  CL.of = id; CL.data = d; CL.at = new Map();
  for (const [dim, l] of Object.entries(d.dims)) { const m = new Map(); for (const [x, z, n, on] of l) m.set(x + '/' + z, {x, z, n, on}); CL.at.set(dim, m); }
}
const claimsNow = () => (CL.of === S.at ? CL.data : null);
const claimOn = (dim, x, y) => { const m = claimsNow() && CL.at.get(dim); return m && m.get((Math.floor(x) >> 4) + '/' + (Math.floor(y) >> 4)); };
/** What a place on the map belongs to, as a text. */
function claimText(dim, x, y) {
  const c = claimOn(dim, x, y); if (!c) return ''; const x_ = CL.data.teams[c.n];
  return ' · ' + claimName(x_) + (c.on ? ' · ' + t('claims_loaded') : '');
}
let stripes = null;
function stripesFor(ctx, k) {
  if (stripes && stripes.k === k) return stripes.p; const n = Math.round(12 * k), c = h('canvas', {width: n, height: n}), x = c.getContext('2d'); x.strokeStyle = '#5cb8ff'; x.lineWidth = 1.6 * k;
  for (const d of [-n, 0, n]) { x.beginPath(); x.moveTo(d - 2, -2); x.lineTo(d + n + 2, n + 2); x.stroke(); } stripes = {k, p: ctx.createPattern(c, 'repeat')}; return stripes.p;
}
/** Draws claims into the canvas of the map. */
function drawClaims(ctx, dim, screen, k, players) {
  const d = claimsNow(), m = d && CL.at.get(dim), W = ctx.canvas.width, H = ctx.canvas.height; if (!d) return;
  const lines = new Map(), hatch = new Path2D(), fills = new Map(), of = (map, n) => { let p = map.get(n); if (!p) map.set(n, p = new Path2D()); return p; }; let some = false, small = false;
  if (m) for (const c of m.values()) {
    const [ax, ay] = screen(c.x * 16, c.z * 16).map(Math.round), [bx, by] = screen(c.x * 16 + 16, c.z * 16 + 16).map(Math.round); if (bx < 0 || by < 0 || ax > W || ay > H) continue;
    const w = Math.max(1, bx - ax), hh = Math.max(1, by - ay); small = w < 5 * k; of(fills, c.n).rect(ax, ay, w, hh); if (c.on) { hatch.rect(ax, ay, w, hh); some = true; }
    const l = of(lines, c.n), other = (x, z) => { const q = m.get(x + '/' + z); return !q || q.n !== c.n; };
    if (other(c.x, c.z - 1)) { l.moveTo(ax, ay); l.lineTo(bx, ay); } if (other(c.x, c.z + 1)) { l.moveTo(ax, by); l.lineTo(bx, by); } if (other(c.x - 1, c.z)) { l.moveTo(ax, ay); l.lineTo(ax, by); } if (other(c.x + 1, c.z)) { l.moveTo(bx, ay); l.lineTo(bx, by); }
  }
  ctx.save(); for (const [n, p] of fills) { ctx.globalAlpha = small ? 0.6 : 0.26; ctx.fillStyle = claimColour(d.teams[n]); ctx.fill(p); }
  ctx.globalAlpha = 1; if (some && !small) { ctx.fillStyle = stripesFor(ctx, k); ctx.fill(hatch); }
  ctx.lineCap = 'square'; for (const [n, p] of lines) { ctx.lineWidth = 2 * k; ctx.strokeStyle = claimColour(d.teams[n]); ctx.stroke(p); }
  ctx.setLineDash([6 * k, 5 * k]); ctx.lineWidth = 1.5 * k; ctx.strokeStyle = '#ffffffb0'; // around players the game loads chunks for a while
  if (d.around) for (const p of players) if (p.dim === dim) { const cx = Math.floor(p.x) >> 4, cz = Math.floor(p.y) >> 4, a = screen((cx - d.around) * 16, (cz - d.around) * 16), b = screen((cx + d.around + 1) * 16, (cz + d.around + 1) * 16); ctx.strokeRect(a[0], a[1], b[0] - a[0], b[1] - a[1]); }
  ctx.restore();
}
/** The list of everybody who has claimed or loaded something. */
function claimsPanel(dim) {
  const d = claimsNow(), box = h('div', {class: 'claims'}); if (!d) return box;
  const sum = (k) => d.teams.reduce((n, x) => n + x[k], 0), of = (n, most) => num(n) + (most ? ' / ' + num(most) : ''), l = d.teams.slice().sort((a, b) => b.claimed - a.claimed || b.loaded - a.loaded);
  const there = (x, k) => showOnMap(x.at[k][0], x.at[k][1], k);
  box.append(h('div', {class: 'claims-head'}, h('b', {class: 'grow'}, t('claims')), h('span', {}, t('claims_claimed'), ' ', h('b', {}, num(sum('claimed')))), h('span', {class: 'on'}, t('claims_forced'), ' ', h('b', {}, num(sum('loaded'))))),
    l.length ? h('div', {class: 'claims-list'}, l.map((x) => h('div', {class: 'claims-team'}, h('i', {style: {background: claimColour(x)}}), h('div', {class: 'grow'}, h('b', {}, claimName(x)), (x.members || []).length ? h('div', {class: 'soft'}, x.members.join(', ')) : null,
      h('div', {class: 'soft'}, x.claimed ? t('claims_claimed') + ' ' + of(x.claimed, x.most) + ' · ' : '', t('claims_forced') + ' ' + of(x.loaded, x.mostOn)),
      h('div', {class: 'chips'}, Object.entries(x.dims).map(([k, n]) => h('button', {type: 'button', class: 'chip', 'aria-pressed': String(k === dim), onclick: () => there(x, k)}, `${dimName(k)} ${num(n)}`))))))) : h('div', {class: 'claims-none soft'}, t('claims_none')),
    h('div', {class: 'claims-note soft'}, t('claims_note')));
  return box;
}
