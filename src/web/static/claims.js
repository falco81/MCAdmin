'use strict';
/* Claimed and permanently loaded chunks of the whole server, drawn over the map. */

const CL = {of: '', data: null, at: new Map(), side: true, timer: 0};
/* editing: what a dragged area does and for whom */
const CE = {tool: '', who: '', from: null, to: null, busy: false};
const claimBox = () => CE.from && CE.to ? [Math.min(CE.from[0], CE.to[0]), Math.min(CE.from[1], CE.to[1]), Math.max(CE.from[0], CE.to[0]), Math.max(CE.from[1], CE.to[1])] : null;
const chunkAt = (x, y) => [Math.floor(x) >> 4, Math.floor(y) >> 4];
/** Who chunks may be given to: teams of the mod and players of the server. */
const claimWho = () => { const d = claimsNow(); if (!d) return []; const teams = d.teams.filter((x) => x.kind === 'ftb'), names = new Set(teams.map((x) => x.name)); return [...teams.map((x) => ['t' + x.key, claimName(x)]), ...(d.names || []).filter((n) => !names.has(n)).map((n) => ['p' + n, n])]; };
const whoBody = (v) => (v[0] === 't' ? {team: v.slice(1)} : {who: v.slice(1)});
async function claimsDo(action, dim, box, who) {
  const d = claimsNow(), n = box ? (box[2] - box[0] + 1) * (box[3] - box[1] + 1) : 0; if (CE.busy) return; if (d && n > d.most) throw new ApiError(t('e_claims_many'));
  if (action === 'claim' && !who) throw new ApiError(t('claims_choose'));
  const gives = action === 'claim' || action === 'load' && !!who; if (box && (gives || action === 'release')) {
    const m = CL.at.get(dim), to = gives ? d.teams.findIndex((x) => who === 't' + x.key || who === 'p' + x.name) : -1, l = m ? [...m.values()].filter((c) => c.x >= box[0] && c.x <= box[2] && c.z >= box[1] && c.z <= box[3] && c.n !== to && d.teams[c.n].kind === 'ftb') : [];
    if (action === 'release' && !l.length) { toast(t('claims_nothing')); return; }
    if (gives && l.length || l.length > 1) { const names = [...new Set(l.map((c) => claimName(d.teams[c.n])))].join(', '); if (!await sure(t(gives ? 'claims_take' : 'claims_free', num(l.length)), t('claims_theirs', names), t(gives ? 'claims_t_claim' : 'claims_t_release'))) return; }
  }
  CE.busy = true; if (M.page) M.page.paint();
  try { const r = await sapi('world/claims', {action, dim, box: box || [0, 0, 0, 0], ...(who ? whoBody(who) : {})}); toast(r.refused ? t('claims_refused', num(r.refused)) : t('claims_done'), !!r.refused); } finally { CE.busy = false; if (M.page && M.page.claims) await M.page.claims(); else await loadClaims(); }
}
async function claimFor(x, y, dim) {
  const [cx, cz] = chunkAt(x, y), l = claimWho(); if (!l.length) throw new ApiError(t('claims_nobody')); keepWho(l); if (!CE.who) CE.who = l[0][0];
  const r = await ask({title: t('claims_give'), help: t('claims_limit_help'), ok: t('claims_t_claim'), fields: h('div', {class: 'pair'}, field(t('claims_owner'), choose(CE.who, l, () => {}, {name: 'who'})), field(t('claims_size'), choose(0, [0, 1, 2, 3, 4, 7].map((n) => [n, `${2 * n + 1} × ${2 * n + 1}`]), () => {}, {name: 'n'})), h('label', {class: 'row nowrap'}, h('input', {type: 'checkbox', name: 'load'}), t('claims_load_too')))});
  if (r) { CE.who = r.who; CE.name = (l.find(([q]) => q === r.who) || [])[1]; await claimsDo(r.load ? 'load' : 'claim', dim, [cx - +r.n, cz - +r.n, cx + +r.n, cz + +r.n], r.who); }
}
/** A player becomes a team with the first claim, and only a player again after the last one. */
function keepWho(l) { if (!CE.who || l.some(([v]) => v === CE.who)) return; const x = l.find(([, name]) => name === CE.name); CE.who = x ? x[0] : ''; }
/** Lines of the menu of a place on the map. */
function claimItems(x, y, dim) {
  const d = claimsNow(); if (!d) return []; const c = claimOn(dim, x, y), who = c && d.teams[c.n], [cx, cz] = chunkAt(x, y), box = [cx, cz, cx, cz], theirs = who && who.kind === 'ftb';
  return [null, t('claims_chunk', cx, cz) + (who ? ' · ' + claimName(who) : ''), d.ftb && [t(theirs ? 'claims_give_other' : 'claims_give') + '…', () => claimFor(x, y, dim)], d.ftb && who && who.kind !== 'mod' && who.kind !== 'opac' && claimArea(dim, c).length > 1 && [t('claims_give_area') + '…', () => claimsGive([[dim, claimArea(dim, c)]], 't' + who.key)], theirs && [t('claims_t_release'), () => claimsDo('release', dim, box)],
    c && c.on ? [t('claims_t_unload'), () => claimsDo('unload', dim, box), '', who.kind === 'mod'] : [t('claims_t_load'), () => claimsDo('load', dim, box)]].filter((i) => i || i === null);
}
async function claimsExtra(name) {
  const r = await ask({title: t('claims_extra_for', name), help: t('claims_extra_help'), ok: t('save'), fields: h('div', {class: 'pair'}, field(t('claims_extra_claim'), h('input', {name: 'claim', type: 'number', min: '0', max: '100000', value: '100', required: true})), field(t('claims_extra_load'), h('input', {name: 'load', type: 'number', min: '0', max: '100000', value: '25', required: true})))});
  if (!r) return; await sapi('world/claims', {action: 'extra', who: name, claim: +r.claim, load: +r.load}); toast(t('saved')); if (M.page && M.page.claims) await M.page.claims();
}
/** Chunks as few boxes as possible, the server takes boxes. */
function claimBoxes(cells) {
  const left = new Map(cells.map((c) => [c.x + '/' + c.z, c])), most = Math.min(16, Math.floor(Math.sqrt(claimsNow().most))), out = [], has = (x, z) => left.has(x + '/' + z);
  for (const c of cells.slice().sort((a, b) => a.z - b.z || a.x - b.x)) {
    if (!has(c.x, c.z)) continue; let w = 1, d = 1; while (w < most && has(c.x + w, c.z)) w++;
    const row = (z) => { for (let i = 0; i < w; i++) if (!has(c.x + i, z)) return false; return true; }; while (d < most && row(c.z + d)) d++;
    for (let i = 0; i < w; i++) for (let k = 0; k < d; k++) left.delete((c.x + i) + '/' + (c.z + k)); out.push([c.x, c.z, c.x + w - 1, c.z + d - 1]);
  } return out;
}
/** All chunks of a team by dimensions. */
const cellsOf = (x) => { const n = claimsNow().teams.findIndex((o) => o.key === x.key), out = []; for (const [dim, m] of CL.at) { const l = [...m.values()].filter((c) => c.n === n); if (l.length) out.push([dim, l]); } return out; };
/** The part that a chunk is connected with. */
function claimArea(dim, c) { const m = CL.at.get(dim), seen = new Set([c]); for (const q of seen) for (const [x, z] of [[1, 0], [-1, 0], [0, 1], [0, -1]]) { const o = m.get((q.x + x) + '/' + (q.z + z)); if (o && o.n === c.n) seen.add(o); } return [...seen]; }
/** Does one thing after another with many chunks: [action, dimension, chunks]. */
async function claimsMany(jobs, who) {
  if (CE.busy) return; CE.busy = true; let refused = 0; toast(t('claims_working'));
  try { for (const [action, dim, cells] of jobs) for (const box of claimBoxes(cells)) refused += (await sapi('world/claims', {action, dim, box, ...(who ? whoBody(who) : {})})).refused; toast(refused ? t('claims_refused', num(refused)) : t('claims_done'), !!refused); } finally { CE.busy = false; if (M.page && M.page.claims) await M.page.claims(); else await loadClaims(); }
}
/** Gives chunks to somebody, those that are loaded stay so. */
async function claimsGive(places, but) {
  const l = claimWho().filter(([v]) => v !== but), n = places.reduce((a, [, c]) => a + c.length, 0); if (!l.length) throw new ApiError(t('claims_nobody')); const r = await ask({title: t('claims_give_many', num(n)), help: t('claims_limit_help'), ok: t('claims_t_claim'), fields: field(t('claims_owner'), choose(l.some(([v]) => v === CE.who) ? CE.who : l[0][0], l, () => {}, {name: 'who'}))}); if (!r) return;
  CE.who = r.who; CE.name = (l.find(([q]) => q === r.who) || [])[1]; await claimsMany(places.flatMap(([dim, c]) => [['load', dim, c.filter((q) => q.on)], ['claim', dim, c.filter((q) => !q.on)]]), r.who);
}
const loadedOf = (x) => cellsOf(x).map(([dim, l]) => ['unload', dim, l.filter((c) => c.on)]).filter(([, , l]) => l.length);
function teamItems(x) {
  const d = claimsNow(), stop = [t(x.kind === 'game' ? 'claims_unload_game' : 'claims_unload_all'), async () => { if (await sure(t(x.kind === 'game' ? 'claims_unload_game' : 'claims_unload_all') + '?', claimName(x), t('claims_t_unload'))) await claimsMany(loadedOf(x)); }], give = [t('claims_give_all') + '…', () => claimsGive(cellsOf(x), 't' + x.key)];
  if (x.kind === 'game') return [claimName(x), d.ftb && give, stop].filter(Boolean);
  const all = [x.name, ...(x.members || [])], on = (game() ? game().players : []).filter((p) => all.includes(p.name)), draw = (tool) => () => { Object.assign(CE, {tool, who: 't' + x.key, name: claimName(x)}); if (M.page && M.page.claims) return M.page.claims(); };
  return [claimName(x), [t('claims_draw_for'), draw('claim')], [t('claims_draw_load'), draw('load')], ...on.map((p) => [t('claims_extra_for', p.name) + '…', () => claimsExtra(p.name)]), null,
    x.loaded < x.claimed && [t('claims_load_all'), async () => { if (await sure(t('claims_load_all') + '?', t('claims_load_help', num(x.claimed)), t('claims_t_load'))) await claimsMany(cellsOf(x).map(([dim, l]) => ['load', dim, l.filter((c) => !c.on)])); }], x.loaded && stop, give,
    [t('claims_release_all'), async () => { if (await sure(t('claims_release_all') + '?', t('claims_release_help', claimName(x), num(x.claimed)), t('claims_t_release'))) await claimsMany(cellsOf(x).map(([dim, l]) => ['release', dim, l])); }, 'bad']].filter((i) => i || i === null);
}
/** Tools: with one of them the left button draws an area of chunks. */
function claimTools(redo) {
  const d = claimsNow(), l = claimWho(), pick = (k) => { CE.tool = CE.tool === k ? '' : k; CE.from = CE.to = null; redo(); }; keepWho(l);
  const tool = (k) => h('button', {type: 'button', 'aria-pressed': String((CE.tool || 'move') === k), title: t('claims_t_' + k), 'aria-label': t('claims_t_' + k), 'data-focus': 'ce-' + k, onclick: () => pick(k === 'move' ? CE.tool : k)}, icon('claim_' + k));
  return h('div', {class: 'claims-tools'}, h('div', {class: 'claims-row'}, ['move', d.ftb && 'claim', d.ftb && 'release', 'load', 'unload'].filter(Boolean).map(tool)),
    h('div', {}, h('b', {}, t('claims_t_' + (CE.tool || 'move'))), h('div', {class: 'soft hint'}, t('claims_h_' + (CE.tool || 'move')), d.ftb || CE.tool ? '' : ' ' + t('claims_no_mod'))),
    CE.tool === 'claim' || CE.tool === 'load' && d.ftb ? choose(CE.who, [['', t(CE.tool === 'load' ? 'claims_no_owner' : 'claims_choose')], ...l], (v) => { CE.who = v; CE.name = (l.find(([q]) => q === v) || [])[1]; }, {'aria-label': t('claims_owner'), 'data-focus': 'ce-who'}) : null);
}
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
  ctx.setLineDash([]); const box = claimBox(); if (box) { const a = screen(box[0] * 16, box[1] * 16), b = screen(box[2] * 16 + 16, box[3] * 16 + 16); ctx.fillStyle = CE.tool === 'claim' || CE.tool === 'load' ? 'rgb(110 230 150/.35)' : 'rgb(255 90 80/.35)'; ctx.fillRect(a[0], a[1], b[0] - a[0], b[1] - a[1]); ctx.lineWidth = 2 * k; ctx.strokeStyle = '#fff'; ctx.strokeRect(a[0], a[1], b[0] - a[0], b[1] - a[1]); }
  ctx.restore();
}
/** The list of everybody who has claimed or loaded something. */
function claimsPanel(dim, redo) {
  const d = claimsNow(), box = h('div', {class: 'claims'}); if (!d) return box;
  const sum = (k) => d.teams.reduce((n, x) => n + x[k], 0), of = (n, most) => num(n) + (most ? ' / ' + num(most) : ''), l = d.teams.slice().sort((a, b) => b.claimed - a.claimed || b.loaded - a.loaded);
  const there = (x, k) => showOnMap(x.at[k][0], x.at[k][1], k);
  box.append(h('div', {class: 'claims-head'}, h('b', {class: 'grow'}, t('claims')), h('span', {}, t('claims_claimed'), ' ', h('b', {}, num(sum('claimed')))), h('span', {class: 'on'}, t('claims_forced'), ' ', h('b', {}, num(sum('loaded'))))), claimTools(redo),
    l.length ? h('div', {class: 'claims-list'}, l.map((x) => h('div', {class: 'claims-team'}, h('i', {style: {background: claimColour(x)}}), h('div', {class: 'grow'}, h('b', {}, claimName(x)), (x.members || []).length ? h('div', {class: 'soft'}, x.members.join(', ')) : null,
      h('div', {class: 'soft'}, x.claimed ? t('claims_claimed') + ' ' + of(x.claimed, x.most) + ' · ' : '', t('claims_forced') + ' ' + of(x.loaded, x.mostOn)),
      h('div', {class: 'chips'}, Object.entries(x.dims).map(([k, n]) => h('button', {type: 'button', class: 'chip', 'aria-pressed': String(k === dim), onclick: () => there(x, k)}, `${dimName(k)} ${num(n)}`)))), x.kind === 'ftb' || x.kind === 'game' ? more(() => teamItems(x)) : null))) : h('div', {class: 'claims-none soft'}, t('claims_none')),
    h('div', {class: 'claims-note soft'}, t('claims_note')));
  return box;
}
