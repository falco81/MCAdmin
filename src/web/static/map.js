'use strict';
/* The map: a picture of the whole world from above, with players, creatures, chests and bosses on top. Every
 * region of the world is one picture. The server draws it once and again only after the region has changed. */

const OVERWORLD = 'minecraft:overworld';
const dimName = (d) => ({'minecraft:overworld': t('dim_overworld'), 'minecraft:the_nether': t('dim_nether'), 'minecraft:the_end': t('dim_end')}[d] || tidy(d));
const M = {of: '', dim: OVERWORLD, meta: null, scale: 0, x: 0, y: 0, tiles: new Map(), names: true, people: true, homes: false, chests: false, claims: true, goal: null, mark: null, page: null, drawing: '', failure: ''};
try { M.claims = localStorage.getItem('claims') !== 'no'; } catch (e) { /* shown */ }
function showOnMap(x, y, dim) { M.goal = [x, y]; if (dim && dim !== M.dim) Object.assign(M, {dim, meta: null, scale: 0, tiles: new Map()}); if (S.view === 'map' && M.page && !dim) M.page.goal(); else if (S.view === 'map') drawView(); else go('map'); }

/* ---- moving of players and creatures by a click on a map ---- */
let CARRY = null;
function carryNow(b) {
  CARRY = b; document.body.classList.toggle('aiming', !!b); if (!b) return; if (panelCovers()) closePanel(); const live = S.view === 'live' || S.over;
  if (!live && S.view !== 'map') go('map'); else if (live && L.walk && !L.mini && L.page) { L.mini = true; L.page.full(); }
  toast(t(live && L.walk ? 'player_place_mini' : 'player_place_hint', b.name));
}
document.addEventListener('keydown', (e) => { if (e.key === 'Escape' && CARRY) { e.stopPropagation(); carryNow(null); } }, true);
/** Puts down who is carried. The height is of the feet, without it the game finds the ground. */
async function putDown(x, y, dim, h_) {
  const b = CARRY, at = {x: Math.floor(x), y: Math.floor(y), dim}; carryNow(null);
  if (b.kind === 'player') await doAction('teleport', {...who(b), ...at, ...(h_ === undefined ? {} : {h: h_})}, 'teleported');
  else { await sapi('world/edit', {action: 'npcmove', id: b.id, ...at, h: h_ === undefined ? 100 : h_}); toast(t('done')); }
}
/** Enters the world in the first person at a place. */
function walkTo(x, y, dim, h_) {
  if (L.of !== S.at) Object.assign(L, {of: S.at, z: 0, follow: ''}); const was = L.walk; L.walk = true; if (!was) L.walkAt = [Math.floor(x) + 0.5, h_ === undefined ? null : h_, Math.floor(y) + 0.5];
  watchAt(Math.floor(x) + 0.5, Math.floor(y) + 0.5, '', dim, h_); if (!was && (S.view === 'live' || S.over)) drawLive();
}

function mapItems(x, y, live, h_, dim = live ? L.dim : M.dim) {
  const g = game(), at = {x: Math.floor(x), y: Math.floor(y)}, items = [`${at.x} ${h_ === undefined ? '' : h_ + ' '}${at.y}`];
  items.push([t('go_here_3d'), () => walkTo(x, y, dim, h_ === undefined ? undefined : h_ + 1)]);
  for (const p of g.players) items.push([t('teleport_here', p.name), () => doAction('teleport', {...who(p), ...at, dim, ...(h_ === undefined ? {} : {h: h_ + 1})}, 'teleported')]);
  if (g.players.length) items.push(null);
  if (!live) items.push([t('watch_here'), () => watchAt(x, y, '', dim)]);
  if (dim === OVERWORLD && h_ !== undefined) items.push([t('set_spawn'), async () => { if (await ask({title: t('set_spawn'), help: t('set_spawn_help'), ok: t('set_spawn')})) await doAction('spawn', {...at, h: h_ + 1}); }]);
  items.push([t('copy_place'), () => copyText(`${at.x} ${h_ === undefined ? '~' : h_ + 1} ${at.y}`)]);
  return items;
}
/** Where a place lies from the spawn point. */
function placeText(x, y, g, dim = OVERWORLD) {
  if (dim !== OVERWORLD) return dimName(dim);
  const a = Math.round(x - g.spawnX), b = Math.round(y - g.spawnY), l = [a ? t(a < 0 ? 'far_west' : 'far_east', num(Math.abs(a))) : '', b ? t(b < 0 ? 'far_north' : 'far_south', num(Math.abs(b))) : ''].filter(Boolean); return l.length ? l.join(', ') : t('at_spawn');
}

PAGES.map = () => {
  const id = S.at, g = game(), o = of();
  if (M.of !== id) Object.assign(M, {of: id, dim: M.goal && M.dim || OVERWORLD, meta: null, scale: 0, tiles: new Map(), mark: null, drawing: '', failure: ''});
  if (!g) return [h('div', {class: 'map-off'}, header(t('map')), offlineNote())]; loadLibrary().catch(() => {});
  const cv = h('canvas', {tabindex: '0', 'aria-label': t('map')}), info = h('div', {class: 'coords', hidden: true}), label = h('span', {class: 'soft map-hint'}), wait = h('div', {class: 'gate', hidden: true});
  const zoomBy = (k) => () => zoom(k, [cv.width / 2, cv.height / 2]);
  const box = h('div', {class: 'map'}, cv, wait, info, h('div', {class: 'zoom'}, h('button', {type: 'button', 'aria-label': t('zoom_in'), title: t('zoom_in'), onclick: zoomBy(1.6)}, '+'), h('button', {type: 'button', 'aria-label': t('zoom_out'), title: t('zoom_out'), onclick: zoomBy(1 / 1.6)}, '−')));
  const ctx = cv.getContext('2d', {alpha: false}), k = () => devicePixelRatio || 1;
  let dead = false, asked = 0, timer = null;
  const X0 = () => M.meta.x, Y0 = () => M.meta.y, W = () => M.meta.w, H = () => M.meta.h, times = () => M.meta.times || (M.meta.times = new Map(M.meta.regions.map(([a, b, c]) => [a + '/' + b, c])));
  const fit = () => Math.min(k(), cv.width / W(), cv.height / H());
  const place = ([px, py]) => [M.x + (px - cv.width / 2) / M.scale, M.y + (py - cv.height / 2) / M.scale];
  const screen = (x, y) => [cv.width / 2 + (x - M.x) * M.scale, cv.height / 2 + (y - M.y) * M.scale];
  const point = (e) => { const r = cv.getBoundingClientRect(), z = cv.width / r.width; return [(e.clientX - r.left) * z, (e.clientY - r.top) * z]; };
  const paint = () => { if (!asked && !dead) asked = requestAnimationFrame(() => { asked = 0; render(); }); };
  function tile(x, y) {
    const key = `${x}/${y}`, now = times().get(key); if (!now) return null; const e = M.tiles.get(key);
    if (!e || e.id !== now && e.loading !== now) {
      const img = new Image(), entry = e || {}, dim = M.dim; entry.loading = now; M.tiles.set(key, entry);
      img.onload = () => { if (entry.loading === now) { entry.img = img; entry.id = now; } if (M.page) M.page.paint(); };
      img.src = `api/server/${id}/map/${x}/${y}?dim=${encodeURIComponent(dim)}&t=${now}`;
    }
    return e && e.img;
  }
  function render() {
    if (dead || !cv.width) return; if (!M.meta) { ctx.setTransform(1, 0, 0, 1, 0, 0); ctx.fillStyle = '#0b1210'; ctx.fillRect(0, 0, cv.width, cv.height); return; }
    if (!M.scale) { M.scale = Math.min(3 * k(), cv.width / W(), cv.height / H()); M.x = X0() + W() / 2; M.y = Y0() + H() / 2; }
    M.scale = Math.max(fit(), Math.min(16 * k(), M.scale));
    M.x = Math.max(X0(), Math.min(X0() + W(), M.x)); M.y = Math.max(Y0(), Math.min(Y0() + H(), M.y));
    ctx.setTransform(1, 0, 0, 1, 0, 0); ctx.fillStyle = '#0b1210'; ctx.fillRect(0, 0, cv.width, cv.height);
    if (!M.meta) return;
    ctx.imageSmoothingEnabled = M.scale < 1; ctx.imageSmoothingQuality = 'high';
    const n = M.meta.tile, [x0, y0] = place([0, 0]), [x1, y1] = place([cv.width, cv.height]);
    for (let y = Math.floor(y0 / n); y * n < y1; y++) for (let x = Math.floor(x0 / n); x * n < x1; x++) {
      const img = tile(x, y); if (!img) continue;
      const [ax, ay] = screen(x * n, y * n).map(Math.round), [bx, by] = screen(x * n + img.width, y * n + img.height).map(Math.round);
      ctx.drawImage(img, ax, ay, bx - ax, by - ay);
    }
    if (M.claims) drawClaims(ctx, M.dim, screen, k(), game() ? game().players : []); marks();
  }
  function marks() {
    const st = game(), z = k(), taken = []; if (!st) return;
    ctx.textBaseline = 'middle'; ctx.textAlign = 'center'; ctx.lineJoin = 'round';
    const dot = (x, y, fill, r, name, shape) => {
      const [sx, sy] = screen(x, y); if (sx < -200 || sy < -50 || sx > cv.width + 200 || sy > cv.height + 50) return;
      ctx.beginPath(); if (shape === 'square') ctx.rect(sx - r * z, sy - r * z, 2 * r * z, 2 * r * z); else if (shape === 'flag') { ctx.moveTo(sx, sy); ctx.lineTo(sx - r * z, sy - 2 * r * z); ctx.lineTo(sx + r * z, sy - 2 * r * z); ctx.closePath(); } else ctx.arc(sx, sy, r * z, 0, 7);
      ctx.fillStyle = fill; ctx.fill(); ctx.lineWidth = 2 * z; ctx.strokeStyle = '#0b1210'; ctx.stroke();
      if (!name || !M.names) return;
      ctx.font = `600 ${13 * z}px "Segoe UI",system-ui,sans-serif`;
      const w = ctx.measureText(name).width, b = [sx - w / 2, sy + (r + 3) * z, w, 15 * z];
      if (taken.some((c) => b[0] < c[0] + c[2] && c[0] < b[0] + b[2] && b[1] < c[1] + c[3] && c[1] < b[1] + b[3])) return;
      taken.push(b); ctx.lineWidth = 3.5 * z; ctx.strokeStyle = 'rgb(0 0 0/.8)'; ctx.strokeText(name, sx, sy + (r + 11) * z); ctx.fillStyle = '#fff'; ctx.fillText(name, sx, sy + (r + 11) * z);
    };
    if (M.people) st.players.filter((p) => p.dim === M.dim).forEach((p) => dot(p.x, p.y, nameColour(p.name), 6, p.name + (p.dead ? ' ✝' : '')));
    st.bosses.forEach((b) => dot(b.x, b.y, '#ff4b3e', 8, b.name));
    if (M.dim === OVERWORLD) dot(st.spawnX, st.spawnY, '#f0b429', 6, t('spawn_point'), 'flag');
    if (M.homes && o.residents && M.dim === OVERWORLD) o.residents.forEach((r) => dot(r.x, r.y, '#8fd3a8', 4, M.scale > 1.5 * z ? r.name : ''));
    if (M.chests && o.chests) o.chests.forEach((c) => { if (c.dim === M.dim) dot(c.x + 0.5, c.y + 0.5, '#d8a657', 3, M.scale > 4 * z ? c.name || '' : '', 'square'); });
    const f = found(); if (f && f.list) f.list.forEach((c, n) => c.dim === M.dim && dot(c.x + 0.5, c.y + 0.5, n === f.at ? '#ffffff' : '#ffc83c', n === f.at ? 7 : 5, M.scale > 0.8 * z || n === f.at ? (c.name ? c.name + ' ' : '') + (f.id ? '× ' + num(c.n) : '') : '', 'square'));
    if (M.mark) { const [sx, sy] = screen(...M.mark); ctx.beginPath(); ctx.arc(sx, sy, 13 * z, 0, 7); ctx.lineWidth = 3 * z; ctx.strokeStyle = '#fff'; ctx.stroke(); }
  }
  function zoom(f, at) {
    if (!M.scale) return;
    const [wx, wy] = place(at); M.scale = Math.max(fit(), Math.min(16 * k(), M.scale * f));
    M.x = wx - (at[0] - cv.width / 2) / M.scale; M.y = wy - (at[1] - cv.height / 2) / M.scale; paint();
  }
  const tell = ([x, y]) => { const st = game(); if (!st) { info.hidden = true; return; } info.hidden = false; info.textContent = `${Math.floor(x)} ${Math.floor(y)} · ${placeText(x, y, st, M.dim)}` + (M.claims ? claimText(M.dim, x, y) : ''); };
  const menuAt = (e, at) => { const [x, y] = place(at); if (game() && M.meta) { M.mark = [x, y]; paint(); popup(e, [...mapItems(x, y), ...(M.claims ? claimItems(x, y, M.dim) : [])]); } };
  const near = (at) => { const st = game(), z = 14 * k(); return st && st.players.find((p) => { if (p.dim !== M.dim) return false; const [sx, sy] = screen(p.x, p.y); return Math.hypot(sx - at[0], sy - at[1]) < z; }); };
  const ptr = new Map(); let gap = 0, moved = 0;
  cv.addEventListener('pointerdown', (e) => { if (e.button === 2) return; cv.setPointerCapture(e.pointerId); if (M.claims && CE.tool && e.button === 0 && !ptr.size && !CARRY && closedBy !== e.timeStamp && claimsNow() && !CE.busy) { CE.from = CE.to = chunkAt(...place(point(e))); paint(); } if (!ptr.size) moved = closedBy === e.timeStamp ? 99 : 0; ptr.set(e.pointerId, point(e)); box.classList.add('drag'); });
  cv.addEventListener('pointermove', (e) => {
    const p = point(e), old = ptr.get(e.pointerId);
    if (M.scale) tell(place(p));
    if (!old) return;
    if (ptr.size === 1 && CE.from) { CE.to = chunkAt(...place(p)); const b = claimBox(); info.textContent = `${b[2] - b[0] + 1} × ${b[3] - b[1] + 1}`; paint(); } else if (ptr.size === 1 && M.scale) { moved += Math.abs(p[0] - old[0]) + Math.abs(p[1] - old[1]); M.x -= (p[0] - old[0]) / M.scale; M.y -= (p[1] - old[1]) / M.scale; paint(); }
    ptr.set(e.pointerId, p);
    if (ptr.size === 2) { CE.from = CE.to = null; moved = 99; const [a, b] = [...ptr.values()], d = Math.hypot(a[0] - b[0], a[1] - b[1]); if (gap) zoom(d / gap, [(a[0] + b[0]) / 2, (a[1] + b[1]) / 2]); gap = d; }
  });
  const up = (e) => { const had = ptr.delete(e.pointerId); gap = 0; if (ptr.size) return; box.classList.remove('drag'); if (CE.from) { const b = claimBox(); if (e.type === 'pointerup' && had) act(async () => { try { await claimsDo(CE.tool, M.dim, b, CE.tool === 'claim' || CE.tool === 'load' ? CE.who : ''); } finally { CE.from = CE.to = null; paint(); } })(); else { CE.from = CE.to = null; paint(); } return; } if (!had || e.type !== 'pointerup' || moved >= 6) return; const at = point(e); if (CARRY) { act(() => putDown(...place(at), M.dim))(); return; } M.mark = null; paint(); if (e.pointerType !== 'touch') return; const p = near(at); if (p) popup(e, playerItems(p)); else menuAt(e, at); }; // the left button only moves the map
  cv.addEventListener('pointerup', up); cv.addEventListener('pointercancel', up);
  cv.addEventListener('wheel', (e) => { e.preventDefault(); zoom(Math.exp(-e.deltaY * (e.deltaMode ? 40 : 1) / 500), point(e)); }, {passive: false});
  cv.addEventListener('contextmenu', (e) => { e.preventDefault(); ptr.clear(); box.classList.remove('drag'); const at = point(e), p = near(at); if (p) popup(e, playerItems(p)); else menuAt(e, at); });
  cv.addEventListener('keydown', (e) => {
    const s = 120 / (M.scale || 1), d = {ArrowLeft: [-s, 0], ArrowRight: [s, 0], ArrowUp: [0, -s], ArrowDown: [0, s]}[e.key];
    if (d) { e.preventDefault(); M.x += d[0]; M.y += d[1]; paint(); } else if (e.key === '+' || e.key === '=') zoomBy(1.6)(); else if (e.key === '-') zoomBy(1 / 1.6)();
  });
  const step = () => {
    label.textContent = M.failure ? t('map_failed') + ' ' + M.failure : M.meta ? t('map_hint') : '';
    wait.hidden = !!M.meta; if (!M.meta) wait.replaceChildren(h('h1', {}, t(M.failure ? 'map_failed' : 'map_empty')), h('p', {}, M.failure || t('map_first')));
  };
  /** Asks which regions there are and which have changed. */
  const renew = async () => { clearTimeout(again); const dim = M.dim; try { const d = await sapi('map?dim=' + encodeURIComponent(dim)); if (dead || M.of !== id || M.dim !== dim) return; M.failure = ''; take(d); } catch (e) { M.failure = e.message; step(); } finally { if (!dead) again = setTimeout(renew, 20000); } };
  let again = null, dims = '';
  const take = (d) => { if (d.dims.join() !== dims) { dims = d.dims.join(); which.replaceChildren(...d.dims.map((x) => h('option', {value: x}, dimName(x)))); which.value = M.dim; } if (d.ready) M.meta = d; step(); goal(); paint(); };
  const which = h('select', {'aria-label': t('dimension'), 'data-focus': 'mapdim', onchange: (e) => { Object.assign(M, {dim: e.target.value, meta: null, scale: 0, tiles: new Map(), mark: null}); step(); paint(); renew(); if (M.claims && claimsNow()) claims.replaceChildren(claimsPanel(M.dim, redoClaims)); }});
  const goal = () => { if (!M.goal || !M.meta || !cv.width) return; const [x, y] = M.goal; M.goal = null; M.mark = [x, y]; M.x = x; M.y = y; M.scale = Math.max(M.scale, 2.5 * k()); paint(); };
  const people = async () => { clearTimeout(timer); try { if (M.homes) o.residents = await sapi('world/residents'); } catch (e) { /* the game may be just stopping */ } paint(); if (!dead) timer = setTimeout(people, 15000); };
  const look = new ResizeObserver(() => { const z = k(), whole = M.meta && M.scale && cv.width && Math.abs(M.scale - fit()) < 1e-6; cv.width = Math.round(box.clientWidth * z); cv.height = Math.round(box.clientHeight * z); if (whole) M.scale = 0; goal(); render(); });
  look.observe(box);
  const field_ = itemSearch({words: true, value: (found() || {name: ''}).name, pick: (q) => { seek(q).catch(report); }, clear: () => { if (found()) seek(null); }});
  const sum = h('div', {class: 'found-sum', hidden: true}), drawFound = () => { const f = found(); sum.hidden = !f; field_.say(f ? f.name : ''); if (f) sum.replaceChildren(...(foundList()[0] || h('span')).childNodes); paint(); };
  M.page = {paint, step, goal, live: paint, found: drawFound};
  const claims = h('div', {class: 'claims-box', hidden: true}); let claimsAt = null;
  const redoClaims = () => { claims.replaceChildren(claimsPanel(M.dim, redoClaims)); cv.style.cursor = CE.tool ? 'crosshair' : ''; paint(); }; M.page.claims = () => showClaims();
  const showClaims = async () => { clearTimeout(claimsAt); claims.hidden = !M.claims; if (!M.claims || dead) return; try { await loadClaims(); } finally { if (!dead && M.claims) claimsAt = setTimeout(() => showClaims().catch(() => {}), 25000); } if (dead) return; const l = claims.querySelector('.claims-list'), top = l ? l.scrollTop : 0; claims.replaceChildren(claimsPanel(M.dim, redoClaims)); const n = claims.querySelector('.claims-list'); if (n) n.scrollTop = top; paint(); };
  const layer = (key, text, then) => h('label', {class: 'row nowrap'}, h('input', {type: 'checkbox', checked: M[key], onchange: act(async (e) => { M[key] = e.target.checked; if (key === 'claims') try { localStorage.setItem('claims', M.claims ? 'yes' : 'no'); } catch (x) { /* optional */ } if (then && (M[key] || key === 'claims')) await then(); paint(); })}), t(text));
  step(); goal(); people(); drawFound(); box.append(h('div', {class: 'map-side'}, sum, claims)); showClaims().catch(report);
  renew();
  pageCleanup = () => { dead = true; CE.tool = ''; CE.from = CE.to = null; clearTimeout(timer); clearTimeout(again); clearTimeout(claimsAt); look.disconnect(); if (M.page && M.page.paint === paint) M.page = null; };
  return [h('div', {class: 'bar'}, h('h2', {}, t('map')), which, h('div', {class: 'grow'}, label), field_, layer('people', 'players'), layer('homes', 'residents', people), layer('chests', 'chests', async () => { o.chests = await sapi('world/chests?find='); }), layer('claims', 'claims_short', showClaims), layer('names', 'names'), button(t('map_refresh'), act(renew), 'small', {'data-focus': 'mapnew'})), box];
};
