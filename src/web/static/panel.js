'use strict';
/* ---- administration beside the live game ----
 * A panel with the same pages as the rest of the interface, so everything works here too. It starts
 * with a page of what is needed most often. While it is open, S.over is true and S.view is the page inside. */
const PANEL_GROUPS = [['quick', 'overview', 'world', 'map', 'ticks'], ['chat', 'messages', 'rules', 'mods', 'files', 'settings', 'access', 'worlds', 'console'], ['servers', 'players', 'status', 'backups', 'records', 'admins', 'updates']];
const PANEL_MIN = 400;
const panelWish = {width: 0, left: false, wide: false};
try { Object.assign(panelWish, JSON.parse(localStorage.getItem('panel') || '{}')); if (panelWish.width === 640) panelWish.width = 0; } catch (e) { /* the usual size */ }
const keepWish = () => { try { localStorage.setItem('panel', JSON.stringify(panelWish)); } catch (e) { /* optional */ } };
/** The element that scrolls the page. */
const scroller = () => $(S.over ? 'panel-body' : 'main');
const isFull = () => document.fullscreenElement === document.documentElement;
/** The whole interface goes full screen, so the panel, questions and notices stay reachable. */
async function toggleFull() {
  try {
    if (isFull()) { await document.exitFullscreen(); return; }
    await document.documentElement.requestFullscreen();
    // Esc closes questions and tools. Holding it still leaves full screen.
    if (navigator.keyboard && navigator.keyboard.lock) await navigator.keyboard.lock(['Escape']);
  } catch (e) { toast(t('full_refused'), true); }
  if (!S.over) focusGame();
}
const focusGame = () => { const c = document.querySelector('#live canvas'); if (c) c.focus({preventScroll: true}); };

function openPanel(view) {
  if (S.over) { if (view) go(view); return; }
  S.over = true; go(view || S.panelView || 'quick');
  const on = document.querySelector('#panel-rail [aria-current]'); if (on) on.focus({preventScroll: true});
}
function closePanel() { if (S.over) { go('live'); focusGame(); } }
const togglePanel = () => (S.over ? closePanel() : openPanel());
window.addEventListener('keydown', (e) => {
  if (e.code !== 'KeyQ' || !e.altKey || e.ctrlKey || e.metaKey || e.shiftKey || !S.me || !(S.over || S.view === 'live') || document.querySelector('dialog[open]')) return;
  e.preventDefault(); e.stopImmediatePropagation(); if (!e.repeat) togglePanel();
}, true);
document.addEventListener('fullscreenchange', () => {
  document.documentElement.classList.toggle('game-full', isFull());
  if (!S.me) return;
  if (isFull() && S.view !== 'live' && !S.over) openPanel(S.view);
  panelKey = ''; drawPanel(); if (L.page) L.page.full();
});

/** A window over the game that can be made larger by its corner. The browser remembers the size and small screens limit it. */
function sizable(el, name, corner, least, label) {
  const key = 'size-' + name, [across, down] = corner.split(' '); let size = null;
  try { size = JSON.parse(localStorage.getItem(key)); } catch (e) { /* the usual size */ }
  const apply = () => { for (const [i, v] of ['--w', '--h'].entries()) if (size) el.style.setProperty(v, size[i] + 'px'); else el.style.removeProperty(v); el.classList.toggle('sized', !!size); };
  const keep = () => { try { if (size) localStorage.setItem(key, JSON.stringify(size)); else localStorage.removeItem(key); } catch (e) { /* optional */ } };
  const set = (w, hh) => { const r = el.parentElement; size = [Math.round(Math.max(least[0], Math.min(r.clientWidth - 24, w))), Math.round(Math.max(least[1], Math.min(r.clientHeight - 24, hh)))]; apply(); };
  const g = h('div', {class: `corner at-${across} at-${down}`, role: 'separator', tabindex: '0', 'aria-label': label, title: label});
  g.onpointerdown = (e) => { e.preventDefault(); e.stopPropagation(); g.setPointerCapture(e.pointerId); const w = el.offsetWidth, hh = el.offsetHeight, x = e.clientX, y = e.clientY; g.onpointermove = (m) => set(w + (across === 'left' ? x - m.clientX : m.clientX - x), hh + (down === 'top' ? y - m.clientY : m.clientY - y)); };
  g.onpointerup = g.onpointercancel = () => { g.onpointermove = null; keep(); }; g.onclick = (e) => e.stopPropagation();
  g.ondblclick = (e) => { e.stopPropagation(); size = null; apply(); keep(); };
  g.onkeydown = (e) => { const d = {ArrowLeft: [across === 'left' ? 30 : -30, 0], ArrowRight: [across === 'left' ? -30 : 30, 0], ArrowUp: [0, down === 'top' ? 30 : -30], ArrowDown: [0, down === 'top' ? -30 : 30]}[e.key]; if (!d) return; e.preventDefault(); e.stopPropagation(); set(el.offsetWidth + d[0], el.offsetHeight + d[1]); keep(); };
  apply(); el.append(g);
}
function sizePanel() {
  const p = $('panel'), room = $('main').clientWidth, width = panelWish.wide || room < 760 ? room : Math.max(PANEL_MIN, Math.min(panelWish.width || Math.max(680, Math.min(1100, room * 0.5)), room)), bar = $('live-bar'), stage = $('live');
  p.style.setProperty('--panel', width + 'px'); p.style.top = (bar ? bar.offsetHeight : 0) + 'px'; // buttons of the bar stay in reach
  p.classList.toggle('left', panelWish.left);
  // The world moves aside, so that nothing of it is hidden.
  const free = S.over && room - width >= 240 ? width : 0; stage.style.setProperty('--left', (panelWish.left ? free : 0) + 'px'); stage.style.setProperty('--right', (panelWish.left ? 0 : free) + 'px');
}
/** The panel covers the whole view, so nothing of the world would be seen. */
const panelCovers = () => S.over && $('main').clientWidth - $('panel').offsetWidth < 240;
window.addEventListener('resize', () => { if ($('panel')) sizePanel(); });
function grip() {
  const move = (x) => { const r = $('main').getBoundingClientRect(); panelWish.wide = false; panelWish.width = Math.round(Math.max(PANEL_MIN, Math.min(r.width, panelWish.left ? x - r.left : r.right - x))); sizePanel(); };
  const g = h('div', {id: 'panel-grip', role: 'separator', tabindex: '0', 'aria-orientation': 'vertical', 'aria-label': t('pn_width'), title: t('pn_width')});
  g.onpointerdown = (e) => { e.preventDefault(); g.setPointerCapture(e.pointerId); g.onpointermove = (m) => move(m.clientX); };
  g.onpointerup = g.onpointercancel = () => { g.onpointermove = null; keepWish(); panelKey = ''; drawPanel(); };
  g.ondblclick = () => { panelWish.width = 0; panelWish.wide = false; keepWish(); panelKey = ''; drawPanel(); };
  g.onkeydown = (e) => { const d = {ArrowLeft: -40, ArrowRight: 40}[e.key]; if (!d) return; e.preventDefault(); const r = g.getBoundingClientRect(); move(r.left + r.width / 2 + d); keepWish(); };
  return g;
}
let panelKey = '';
/** The frame of the panel and the tab that opens it in full screen. */
function drawPanel() {
  const p = $('panel'); if (!p) return;
  const g = game(), s = srv(), badge = navBadges(), unread = S.unread[S.at] || 0, clockText = g ? gameClock(g) : '–:––', key = JSON.stringify([LANG, S.over, S.view, S.at, badge, unread, stateText(s), panelWish, isFull()]);
  if (key === panelKey && p.isConnected) { if ($('panel-clock')) $('panel-clock').textContent = clockText; return; }
  panelKey = key;
  p.classList.toggle('open', !!S.over); sizePanel();
  const tab = $('panel-tab'); tab.hidden = !!S.over || !isFull() || S.view !== 'live'; tab.title = t('pn_title') + ' (Alt+Q)'; tab.replaceChildren(icon('admins'), h('span', {}, t('pn_tab')), unread ? h('b', {}, unread) : '');
  if (!S.over) return;
  const focus = p.contains(document.activeElement) && document.activeElement.dataset.focus;
  const tool_ = (name, label, fn) => h('button', {class: 'icon', type: 'button', title: label, 'aria-label': label, 'data-focus': 'pn-' + name, onclick: fn}, icon(name));
  $('panel-head').replaceChildren(h('img', {src: 'favicon.svg', alt: ''}), h('b', {class: 'grow'}, isFull() && s ? s.name : t('pn_title')), isFull() && s ? lamp(s) : '', h('span', {class: 'clock', id: 'panel-clock', title: t('game_time')}, clockText),
    tool_('swap', t('pn_side'), () => { panelWish.left = !panelWish.left; keepWish(); drawPanel(); }),
    tool_(panelWish.wide ? 'narrow' : 'widen', t(panelWish.wide ? 'pn_narrow' : 'pn_wide'), () => { panelWish.wide = !panelWish.wide; keepWish(); drawPanel(); refreshView(); }),
    tool_(isFull() ? 'unfull' : 'full', t(isFull() ? 'pn_unfull' : 'fullscreen'), toggleFull), tool_('close', t('pn_close'), closePanel));
  $('panel-rail').replaceChildren(...PANEL_GROUPS.map((l) => h('div', {}, l.map((v) => h('button', {type: 'button', title: t(v), 'aria-label': t(v), 'aria-current': S.view === v ? 'page' : null, 'data-focus': 'pr-' + v, onclick: () => go(v)}, icon(v), h('span', {}, t(v)), badge[v] ? h('i', {class: 'badge'}, badge[v]) : null)))));
  if (focus && /^p[nr]-/.test(focus)) { const n = p.querySelector(`[data-focus="${focus}"]`); if (n) n.focus({preventScroll: true}); }
}
const panelParts = () => [h('button', {id: 'panel-tab', type: 'button', hidden: true, onclick: () => openPanel()}),
  h('div', {id: 'panel'}, grip(), h('header', {id: 'panel-head'}), h('div', {id: 'panel-rail', role: 'navigation', 'aria-label': t('pn_title')}), h('div', {id: 'panel-body'}, h('div', {id: 'view'})))];

/* ---- the first page ---- */
async function liveMessage() {
  const r = await askUntil({title: t('live_message'), help: t('live_message_help'), ok: t('send'), first: 'input', fields: h('label', {class: 'field'}, t('message'), h('input', {name: 'text', required: true, maxlength: '400', autocomplete: 'off'}))}, (d) => sapi('chat', {text: d.text.trim()}));
  if (r) toast(t('msg_sent'));
}
PAGES.quick = () => {
  const s = srv(), g = game(); if (!s) return [];
  const tile = (name, label, fn, off, cls) => h('button', {type: 'button', class: 'do ' + (cls || ''), 'data-focus': 'do-' + name + label, disabled: !!off, onclick: act(fn)}, icon(name), h('span', {}, label));
  const tool_ = (name, label, fn, id, cls, on) => h('button', {type: 'button', class: 'icon ' + (cls || ''), title: label, 'aria-label': label, 'aria-pressed': on === undefined ? null : String(on), 'data-focus': 'q' + name + id, onclick: act(fn)}, icon(name));
  const player = (p) => h('li', {oncontextmenu: contextMenu(() => playerItems(p))}, h('i', {class: 'livery', style: {background: nameColour(p.name)}}),
    h('div', {class: 'who'}, h('b', {}, p.name), h('span', {class: 'soft'}, p.dead ? t('dead') : [placeText(p.x, p.y, g, p.dim), heldName(p.held)].filter(Boolean).join(' · ')), lifeBar(p.life, p.lifeMax)),
    h('div', {class: 'acts'}, tool_('eye', t(L.follow === p.name ? 'follow_stop' : 'follow'), () => (L.follow === p.name ? stopFollow() : watchAt(p.x, p.y, p.name, p.dim, p.h)), p.id, '', L.follow === p.name), tool_('box', t('inventory'), () => players.inventory(p), p.id), tool_('gift', t('give'), () => players.give(p), p.id), tool_('chat', t('write'), () => players.write(p), p.id), more(() => playerItems(p), 'qp' + p.id)));
  return [offlineNote(), h('div', {class: 'quick'},
    h('div', {class: 'dos'}, tile('chat', t('live_message'), liveMessage, !g), tile('search', t('find_thing'), openFinder, !g), tile('worlds', t('save_now'), async () => { await sapi('worlds', {action: 'save'}); toast(t('world_saved')); }, !g), tile('world', t('worlds'), () => go('worlds')), tile('backups', t('backups'), () => go('backups')), s.status === 'stopped' ? tile('play', t('start'), () => service(s, 'start'), s.busy) : tile('restart', t('restart'), () => service(s, 'restart'), s.busy, 'bad')),
    g ? panel([t('players'), h('span', {class: 'soft'}, `${g.players.length} / ${g.max}`)], g.players.length ? h('ul', {class: 'rows'}, g.players.map(player)) : h('div', {class: 'empty'}, t('no_players'))) : null,
    g ? panel([t('world'), h('span', {class: 'clock small'}, gameClock(g)), button(t('pn_events'), () => { S.worldTab = 'now'; go('world'); }, 'small', {'data-focus': 'q-world'})], h('div', {class: 'pad stack tight'},
      h('div', {class: 'row'}, timeButtons('q-', 'small'), h('span', {class: 'grow'}), button(t('butcher'), act(async () => { const r = await doAction('butcher', {}, null); toast(t('done_n', r.result)); }), 'small', {'data-focus': 'q-butcher'})),
      g.events.length ? h('div', {}, h('span', {class: 'soft'}, t('happening') + ': '), g.events.map((e) => t('ev_' + e)).join(', ')) : null, g.bosses.map((b) => h('div', {class: 'row'}, h('b', {class: 'grow'}, b.name), lifeBar(b.life, b.lifeMax))))) : null,
    panel([t('chat')], chatBox()))];
};
