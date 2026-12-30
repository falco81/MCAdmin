'use strict';
/* MCAdmin web interface. Plain JavaScript without external dependencies. */

const S = {
  me: null, view: 'servers', at: '', online: true, servers: null, jobs: [], types: [], port: 25565, memory: 0,
  of: {}, drafts: {}, unread: {}, consoleHistory: [], hours: 24, sorts: {}, shown: {}, find: '', cat: 'server',
  admins: null, audit: null, log: null, recordTab: 'actions', update: null, busy: false
};
/** What is known about one server. It is dropped when the server is deleted. */
const fresh = () => ({chat: [], chatEnd: false, chatTo: '', console: [], settings: null, worlds: null, rules: null, messages: null, residents: null, chests: null, map: null});
const of = (id = S.at) => S.of[id] || (S.of[id] = fresh());
const serverById = (id) => (S.servers || []).find((s) => s.id === id);
const serverName = (id) => (serverById(id) || {name: id}).name;
/** The chosen server and what its game says, or null when it does not run. */
const srv = () => serverById(S.at);
const game = () => { const s = srv(); return s && s.status === 'running' ? s.state : null; };
const here = () => { const g = game(); return g ? g.players : []; };
const ICONS = {
  claim_move: 'M8 11V6a1.500 1.500 0 0 1 3 0v4V4.500a1.500 1.500 0 0 1 3 0V10V6a1.500 1.500 0 0 1 3 0v8c0 4-2 6-5.500 6S7 18 5 14.500l-1.200-2.200c-.6-1.300 1-2.300 2-1.200z', claim_claim: 'M5 21V4M5 4h13l-3 4.500 3 4.500H5', claim_release: 'M5 21V5M8 4h10l-3 4.500 3 4.500H16.500M5 13h7M3 3l18 18', claim_load: 'M13 2 5 14h6l-1 8 8-12h-6z', claim_unload: 'M10.500 5.500 13 2l-.7 6M15.500 10H18l-1.800 2.700M14 16l-4 6 1-8H5l3-4.500M3 3l18 18',
  servers: 'M4 4h16v6H4zM4 14h16v6H4zM8 7h.01M8 17h.01M12 7h5M12 17h5',
  rules: 'M6 3h12v18H6zM9 8h6M9 12h6M9 16h3', messages: 'M3 5h15v14H5a2 2 0 0 1-2-2zM18 9h3v8a2 2 0 0 1-2 2M6 8h9v4H6zM6 15h9', status: 'M3 12h4l3-7 4 14 3-7h4', backups: 'M3 4h18v5H3zM5 9v11h14V9M10 13h4', trash: 'M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13M10 11v5M14 11v5', close: 'M6 6l12 12M18 6L6 18', folder: 'M3 6h6l2 2h10v11H3z', network: 'M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM3 12h18M12 3c3 3 3 15 0 18M12 3c-3 3-3 15 0 18',
  lock: 'M5 11h14v9H5zM8 11V8a4 4 0 0 1 8 0v3', terminal: 'M3 5h18v14H3zM7 9.500l3 2.5-3 2.500M12.5 15H17', share: 'M4 5h16v10H4zM9 19h6M12 15v4',
  box: 'M4 11V8a3 3 0 0 1 3-3h10a3 3 0 0 1 3 3v3zM4 11h16v8H4zM10.500 10h3v4h-3z', search: 'M10.500 17a6.500 6.500 0 1 0 0-13 6.500 6.500 0 0 0 0 13zM15.500 15.500 20 20', left: 'M15 5l-7 7 7 7', right: 'M9 5l7 7-7 7', gift: 'M4 10h16v10H4zM3 7h18v3H3zM12 7v13M12 7C9 2 5 4 8 7M12 7c3-5 7-3 4 0', target: 'M12 5a7 7 0 1 0 0 14 7 7 0 0 0 0-14zM12 2v5M12 17v5M2 12h5M17 12h5', bulb: 'M9 17h6M10 20h4M12 3a6 6 0 0 0-3.500 10.900V15h7v-1.100A6 6 0 0 0 12 3z',
  copy: 'M9 9h11v11H9zM5 15H4V4h11v1', check: 'M5 12.500l4.500 4.500L19 7.500',
  overview: 'M4 13h6V4H4zM14 20h6v-9h-6zM4 20h6v-3H4zM14 7h6V4h-6z', live: 'M4 5h16v11H4zM9 20h6M10.5 8.5v4l3.5-2z', map: 'M9 4 3 6.5v13L9 17l6 3 6-2.5v-13L15 7zM9 4v13M15 7v13',
  players: 'M9 11a3.5 3.5 0 1 0 0-7 3.5 3.5 0 0 0 0 7zM2.5 20c0-4 3-6 6.5-6s6.5 2 6.5 6M16 4.500a3.5 3.5 0 0 1 0 6.500M18.5 14.500c2 .8 3 2.7 3 5.5', companies: 'M4 20V9l6-4v15M10 20V9h10v11M3 20h18M14 13h2M14 16.500h2',
  world: 'M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM3 12h18M12 3c3 3 3 15 0 18M12 3c-3 3-3 15 0 18', eye: 'M2 12s3.500-6 10-6 10 6 10 6-3.500 6-10 6S2 12 2 12zM12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6z', eyeoff: 'M3 3l18 18M10 6.200A9.500 9.500 0 0 1 12 6c6.500 0 10 6 10 6a17 17 0 0 1-3 3.600M6.500 7.500C3.500 9.300 2 12 2 12s3.500 6 10 6c1.700 0 3.200-.4 4.500-1', more: 'M5 12h.01M12 12h.01M19 12h.01', pause: 'M8 5v14M16 5v14', play: 'M7 5l12 7-12 7z',
  chat: 'M4 5h16v11H10l-5 4v-4H4z', settings: 'M4 7h9M17 7h3M4 17h3M11 17h9M15 4.500v5M9 14.500v5', worlds: 'M5 4h11l3 3v13H5zM8 4v5h7V4M8 20v-6h8v6', console: 'M3 5h18v14H3zM7 9.500l3 2.5-3 2.500M12.5 15H17',
  files: 'M4 4h7l2 3h7v13H4zM8 12h8M8 16h5', quick: 'M13 3 5 14h6l-1 7 8-11h-6z', access: 'M6 11h12v9H6zM8.500 11V8a3.500 3.500 0 0 1 7 0v3M12 14v3', lock: 'M6 11h12v9H6zM8.500 11V8a3.500 3.500 0 0 1 7 0v3', unlock: 'M6 11h12v9H6zM8.500 11V7.500a3.500 3.500 0 0 1 6.800-1.200', restart: 'M19 12a7 7 0 1 1-2.200-5.100M19 4v4.500h-4.500', close: 'M6 6l12 12M18 6 6 18', swap: 'M4 8h15M15 4l4 4-4 4M20 16H5M9 12l-4 4 4 4', widen: 'M9 6l-6 6 6 6M15 6l6 6-6 6', narrow: 'M4 6l6 6-6 6M20 6l-6 6 6 6', full: 'M4 9V4h5M15 4h5v5M20 15v5h-5M9 20H4v-5', unfull: 'M9 4v5H4M20 9h-5V4M15 20v-5h5M4 15h5v5',
  mods: 'M12 3l8 4.500v9L12 21l-8-4.500v-9zM4 7.500l8 4.500 8-4.500M12 12v9', up: 'M12 19V6M6.500 11.500 12 6l5.500 5.500', down: 'M12 5v13M6.500 12.500 12 18l5.500-5.500',
  records: 'M6 3h9l4 4v14H6zM9 11h7M9 14.500h7M9 18h4', admins: 'M12 3l7 3v5c0 5-3 8-7 10-4-2-7-5-7-10V6zM9 12l2 2 4-4', updates: 'M12 4v11M7.500 10.500 12 15l4.500-4.500M4 19h16', menu: 'M4 7h16M4 12h16M4 17h16', theme: 'M20 14.500A8.5 8.5 0 0 1 9.5 4a8.5 8.5 0 1 0 10.5 10.500z', out: 'M14 4h5v16h-5M10 8l-4 4 4 4M6 12h9'
};
// Pages of the whole application, and pages of the chosen server.
const COMMON = ['servers', 'players', 'status', 'backups', 'records', 'admins', 'updates'];
const OWN = ['overview', 'live', 'map', 'world', 'ticks', 'chat', 'messages', 'rules', 'mods', 'files', 'settings', 'access', 'worlds', 'console'];
const VIEWS = [...COMMON, ...OWN];

/* ---- helpers ---- */
function h(tag, props, ...kids) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(props || {})) {
    if (v == null || v === false) continue;
    if (k.startsWith('on')) e.addEventListener(k.slice(2), v);
    else if (k === 'class') e.className = v;
    else if (k === 'style') for (const [a, b] of Object.entries(v)) { if (a.startsWith('--')) e.style.setProperty(a, b); else e.style[a] = b ?? ''; }
    else if (k in e && k !== 'list' && typeof v !== 'string') e[k] = v;
    else e.setAttribute(k, v === true ? '' : v);
  }
  e.append(...kids.flat(9).filter((x) => x != null && x !== false));
  return e;
}
function svg(tag, attrs, ...kids) {
  const e = document.createElementNS('http://www.w3.org/2000/svg', tag);
  for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, v);
  e.append(...kids);
  return e;
}
const icon = (n) => { const s = svg('svg', {viewBox: '0 0 24 24', 'aria-hidden': 'true'}, svg('path', {d: ICONS[n]})); return s; };
const $ = (id) => document.getElementById(id);
const num = (n) => new Intl.NumberFormat(locale()).format(n);
const bytes = (n) => new Intl.NumberFormat(locale(), {maximumFractionDigits: 1}).format(n / 1048576) + ' MB';
const when = (d) => new Date(d).toLocaleString(locale(), {dateStyle: 'medium', timeStyle: 'short'});
const clock = (d) => new Date(d).toLocaleTimeString(locale(), {hour: '2-digit', minute: '2-digit'});
function duration(sec) {
  const d = Math.floor(sec / 86400), hr = Math.floor(sec % 86400 / 3600), m = Math.floor(sec % 3600 / 60);
  return d ? `${d} d ${hr} h` : hr ? `${hr} h ${m} min` : `${m} min`;
}
const total = (a) => a.reduce((x, y) => x + y, 0);
function toast(text, bad) {
  const e = h('div', {class: 'toast' + (bad ? ' bad' : '')}, text);
  $('toasts').append(e);
  setTimeout(() => e.remove(), bad ? 9000 : 3500);
}
class ApiError extends Error {}
function errorText(d) {
  if (d.error === 'bak_field') return t('e_bak_field', t('bf_' + d.detail));
  return (TEXT['e_' + d.error] ? t('e_' + d.error) : d.error) + (d.detail ? ' ' + d.detail.replace(/\b(?:bak|update|game|java|mod|source|pack)_\w+/g, (c) => (TEXT['e_' + c] ? t('e_' + c) : c)) : ''); // a detail may name another reason
}
async function api(path, body, opt) {
  let r, d = null;
  try {
    r = await fetch('api/' + path, body === undefined ? opt : {method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify(body)});
    d = await r.json();
  } catch (e) { if (!r || r.ok) throw new ApiError(t('e_network')); d = {error: 'network'}; }
  if (r.ok) return d;
  if (r.status === 401 && S.me) { S.me = null; closeSocket(); draw(); }
  const err = new ApiError(errorText(d)); err.code = d.error;
  throw err;
}
const report = (e) => { if (!(e instanceof ApiError)) console.error(e); toast(e.message, true); };
/** Runs an action with a button that is disabled meanwhile. */
function act(fn, done) {
  return async (ev) => {
    const b = ev && ev.currentTarget && ev.currentTarget.tagName === 'BUTTON' ? ev.currentTarget : null;
    if (ev) ev.preventDefault();
    if (b) b.disabled = true;
    try { await fn(ev); if (done) toast(typeof done === 'function' ? done() : t(done)); } catch (e) { report(e); } finally { if (b) b.disabled = false; }
  };
}
function ask({title, help, ok, bad, fields, check, wide, huge, only, wrong: problemText, first: focus}) {
  return new Promise((resolve) => {
    // A question may be asked over another dialog.
    const own = $('dialog').open, d = own ? h('dialog') : $('dialog'), id = own ? 'dialog-title-2' : 'dialog-title';
    if (own) document.body.append(d);
    if (d.onclose) d.onclose(); // the last question has been left just now, its event is still on the way
    let result = null;
    const problem = h('div', {class: 'note bad', role: 'alert', hidden: !problemText}, problemText || '');
    const form = h('form', {method: 'dialog', onsubmit: (e) => {
      const data = Object.fromEntries(new FormData(form)), wrong = check && check(data);
      if (wrong) { e.preventDefault(); problem.textContent = wrong; problem.hidden = false; return; }
      result = data;
    }}, h('h2', {id}, title), help && h('p', {class: 'soft'}, help), problem, fields,
      h('div', {class: 'row'}, only ? null : h('button', {class: 'btn', type: 'button', onclick: () => d.close()}, t('cancel')), h('button', {class: 'btn go' + (bad ? ' bad' : '')}, ok)));
    d.className = huge ? 'wide huge' : wide ? 'wide' : '';
    d.replaceChildren(form);
    d.setAttribute('aria-labelledby', id);
    d.onclose = (e) => { if (e && d.open) return; d.onclose = null; d.replaceChildren(); if (own) d.remove(); resolve(result); };
    d.showModal();
    const first = form.querySelector(focus || 'input:not([type=checkbox]):not([type=radio]),select,textarea'); if (first) first.focus();
  });
}

/** Asks again with everything filled in until the action succeeds. Returns null when it was given up. */
async function askUntil(question, run) {
  for (let wrong = '';;) {
    const r = await ask({...question, wrong});
    if (!r) return null;
    try { return [await run(r)]; } catch (e) { if (!(e instanceof ApiError)) throw e; wrong = e.message; }
  }
}
const sure = (title, help, ok, more) => ask({title, help, ok, bad: true, ...more});
const field = (label, control, help) => h('label', {class: 'field'}, h('b', {}, label), control, help ? h('span', {class: 'soft hint'}, help) : null);
const toggle = (on, label, change, focus) => h('span', {class: 'switch'}, h('input', {type: 'checkbox', checked: !!on, 'aria-label': label, 'data-focus': focus, onchange: (e) => change(e.target.checked)}), h('span'));
const choose = (value, items, change, more) => { const s = h('select', {onchange: (e) => change(e.target.value), ...more}, items.map(([v, l]) => h('option', {value: String(v)}, l))); s.value = String(value); return s; };
const panel = (title, ...kids) => h('section', {class: 'sheet'}, title ? h('div', {class: 'title'}, h('h2', {class: 'grow'}, title[0]), title.slice(1)) : null, kids);
const facts = (list) => h('dl', {class: 'facts'}, list.filter(Boolean).map(([k, v]) => [h('dt', {}, k), h('dd', {}, v)]));

/* ---- popup menus ---- */
let closePopup = null, closedBy = -1; // the press that closed a menu does nothing else

/** Items: a text is a heading, null a line, false nothing, otherwise [label, action, style, disabled]. */
function popup(ev, items) {
  if (closePopup) closePopup();
  const last = document.activeElement, at = ev && ev.clientX !== undefined && (ev.clientX || ev.clientY) ? [ev.clientX, ev.clientY] : (() => { const r = (last || document.body).getBoundingClientRect(); return [r.left, r.bottom]; })();
  const run = (fn) => { close(); act(() => fn({clientX: at[0], clientY: at[1]}))(); };
  const menu = h('div', {class: 'popup', role: 'menu', tabindex: '-1', oncontextmenu: (e) => e.preventDefault()}, items.filter((i) => i !== false).filter((i, n, l) => i !== null || n > 1 && n < l.length - 1 && l[n - 1] !== null && l.slice(n).some((q) => q)).map((i) => (i === null ? h('hr') : typeof i === 'string' ? h('div', {class: 'name'}, i) : h('button', {type: 'button', role: 'menuitem', class: i[2] || null, disabled: !!i[3], onclick: () => run(i[1])}, i[0]))));
  const outside = (e) => { if (!menu.contains(e.target)) { closedBy = e.timeStamp; close(); } };
  const keys = (e) => {
    const all = [...menu.querySelectorAll('button:not(:disabled)')], n = all.indexOf(document.activeElement);
    const to = {ArrowDown: n + 1, ArrowUp: n < 0 ? -1 : n - 1, Home: 0, End: -1}[e.key];
    if (to !== undefined) { e.preventDefault(); e.stopPropagation(); (all.at(to >= all.length ? 0 : to) || menu).focus(); } else if (e.key === 'Escape' || e.key === 'Tab') { e.preventDefault(); e.stopPropagation(); close(); if (last && last.isConnected) last.focus({preventScroll: true}); }
  };
  function close() { menu.remove(); document.removeEventListener('pointerdown', outside, true); document.removeEventListener('keydown', keys, true); window.removeEventListener('blur', close); window.removeEventListener('resize', close); if (closePopup === close) closePopup = null; }
  closePopup = close;
  document.body.append(menu);
  menu.style.left = Math.max(4, Math.min(at[0], innerWidth - menu.offsetWidth - 4)) + 'px';
  menu.style.top = Math.max(4, at[1] + menu.offsetHeight > innerHeight - 4 ? Math.max(4, Math.min(at[1], innerHeight - 4) - menu.offsetHeight) : at[1]) + 'px';
  menu.focus({preventScroll: true});
  document.addEventListener('pointerdown', outside, true); document.addEventListener('keydown', keys, true);
  window.addEventListener('blur', close); window.addEventListener('resize', close);
}
const contextMenu = (items) => (e) => { if (e.shiftKey) return; e.preventDefault(); e.stopPropagation(); popup({clientX: e.clientX, clientY: e.clientY}, items()); };
const more = (items, focus) => h('button', {class: 'icon more', type: 'button', title: t('operations'), 'aria-label': t('operations'), 'aria-haspopup': 'menu', 'data-focus': focus, onclick: (e) => { e.stopPropagation(); const r = e.currentTarget.getBoundingClientRect(); popup({clientX: r.left, clientY: r.bottom + 2}, items()); }}, icon('more'));
async function copyText(text) { try { await navigator.clipboard.writeText(text); toast(t('copied')); } catch (e) { await ask({title: t('copy'), ok: t('ok'), fields: h('input', {value: text, readOnly: true})}); } }

/* ---- hidden values ---- */
function passwordField(name, label, props) {
  const i = h('input', {name, type: 'password', autocomplete: 'off', ...props});
  const b = h('button', {class: 'icon', type: 'button', title: t('show_value'), 'aria-label': t('show_value'), 'aria-pressed': 'false', onclick: () => { const on = i.type === 'password'; i.type = on ? 'text' : 'password'; b.replaceChildren(icon(on ? 'eyeoff' : 'eye')); b.setAttribute('aria-pressed', String(on)); i.focus(); }}, icon('eye'));
  return h('label', {class: 'field'}, t(label), h('span', {class: 'secret'}, i, b));
}
const samePasswords = (d) => (d.repeat === (d.new === undefined ? d.password : d.new) ? null : t('e_passwords_differ'));
/** A stored value behind an eye; get() may load it from the server. */
function secretText(key, get) {
  const out = h('code', {class: 'hidden-value'}), b = h('button', {class: 'icon', type: 'button', 'data-focus': 'eye-' + key});
  const show = () => { const v = S.shown[key], on = v !== undefined; out.textContent = on ? v || t('not_set') : '••••••••'; b.replaceChildren(icon(on ? 'eyeoff' : 'eye')); b.title = t(on ? 'hide_value' : 'show_value'); b.setAttribute('aria-label', b.title); b.setAttribute('aria-pressed', String(on)); };
  b.onclick = async () => { try { if (S.shown[key] !== undefined) delete S.shown[key]; else { S.shown[key] = await get(); setTimeout(() => { delete S.shown[key]; if (out.isConnected) show(); }, 60000); } show(); } catch (e) { report(e); } };
  show();
  return h('span', {class: 'secret grow'}, out, b, copyButton(async () => { const v = S.shown[key] !== undefined ? S.shown[key] : await get(); if (!v) throw new ApiError(t('nothing_to_copy')); return v; }, 'copy-' + key));
}
function copyButton(get, focus, label = 'copy') {
  return h('button', {class: 'icon', type: 'button', title: t(label), 'aria-label': t(label), 'data-focus': focus, onclick: (e) => { e.stopPropagation(); act(async () => copyText(await get()))(); }}, icon('copy'));
}
/** A sortable table. Columns: [key, label, text|num|node, value, show]. */
function dataTable(id, rows, cols, items, none) {
  if (!rows.length) return h('div', {class: 'empty'}, t(none));
  const [key, dir] = S.sorts[id] || [cols[0][0], 1], col = cols.find((c) => c[0] === key) || cols[0], limit = S.shown['rows-' + id] || 150;
  const list = [...rows].sort((a, b) => { const x = col[3](a), y = col[3](b); return (typeof x === 'string' ? x.localeCompare(y, locale(), {numeric: true}) : x - y) * dir; });
  return h('div', {}, h('div', {class: 'table'}, h('table', {}, h('thead', {}, h('tr', {}, cols.map(([k, label, kind]) => h('th', {class: kind === 'num' ? 'num' : null, 'aria-sort': k === key ? (dir > 0 ? 'ascending' : 'descending') : null}, h('button', {type: 'button', 'data-on': k === key ? '1' : null, 'data-focus': id + k, onclick: () => { S.sorts[id] = [k, k === key ? -dir : kind === 'num' ? -1 : 1]; drawView(); }}, t(label)))), h('th', {}, h('span', {class: 'sr'}, t('action'))))),
    h('tbody', {}, list.slice(0, limit).map((o) => h('tr', {'data-pick': '1', oncontextmenu: contextMenu(() => items(o)), onclick: (e) => { if (!e.target.closest('button')) popup(e, items(o)); }}, cols.map(([, , kind, get, show]) => h('td', {class: kind === 'num' ? 'num' : null}, show ? show(kind === 'node' ? o : get(o)) : get(o))), h('td', {class: 'num'}, more(() => items(o), id + 'm' + o.i))))))),
  list.length > limit ? h('div', {class: 'empty'}, button(t('show_all', num(list.length)), () => { S.shown['rows-' + id] = 1e9; drawView(); }, 'small')) : null);
}
const plainText = (s) => s.toLowerCase().normalize('NFD').replace(/\p{M}/gu, '');
const button = (label, onclick, cls, more) => h('button', {class: 'btn ' + (cls || ''), type: 'button', onclick, ...more}, label);
const segment = (value, items, pick) => h('div', {class: 'seg plain'}, items.map(([v, label]) => h('button', {type: 'button', 'aria-pressed': String(v === value), onclick: () => pick(v)}, label)));
const header = (title, ...kids) => h('div', {class: 'head'}, h('h1', {class: 'grow'}, title), kids);
const draft = (key, props) => h('input', {type: 'text', value: S.drafts[key] || '', oninput: (e) => { S.drafts[key] = e.target.value; }, ...props});

/** A request about the chosen server. */
const sapi = (path, body, opt) => api(`server/${S.at}/${path}`, body, opt);
const doAction = (action, more, done = 'done') => sapi('action', {action, ...more}).then((r) => { if (done) toast(t(done)); return r; });

/* ---- live connection ---- */
let socket = null, retry = 0;
function closeSocket() { if (socket) { socket.onclose = null; socket.close(); socket = null; } }
function openSocket() {
  closeSocket();
  const ws = socket = new WebSocket((location.protocol === 'https:' ? 'wss://' : 'ws://') + location.host + '/ws/events');
  ws.onopen = () => {
    if (retry && S.at) Promise.all([loadChat(), loadConsole()]).then(() => { if (['chat', 'console'].includes(S.view)) refreshView(); }).catch(() => {});
    retry = 0; if (!S.online) { S.online = true; draw(); }
  };
  ws.onmessage = (m) => { const e = JSON.parse(m.data); (EVENTS[e.type] || (() => {}))(e.data); };
  ws.onclose = async () => {
    if (!S.me) return;
    S.online = false; refreshTop();
    await new Promise((r) => setTimeout(r, Math.min(1000 * 2 ** retry++, 15000)));
    if (!S.me || socket !== ws) return;
    try { if ((await api('me')).version !== S.me.version) { location.reload(); return; } } catch (e) { /* signed out is handled by api() */ }
    if (S.me) openSocket();
  };
}
/** Takes a new state of all servers. */
function takeServers(d) {
  const was = srv() ? srv().status : '', people = (l) => JSON.stringify((l || []).map((s) => [s.id, s.state && s.state.players.map((p) => p.name)])), other = people(S.servers) !== people(d.servers);
  Object.assign(S, d);
  for (const id of Object.keys(S.of)) if (!serverById(id)) delete S.of[id]; else if (serverById(id).status !== 'running') delete S.of[id].waits;
  if (!srv()) {
    S.at = S.servers.length ? S.servers[0].id : '';
    if (isOwn(S.view)) { go('servers'); return; }
  }
  if (!$('main')) return;
  refreshTop();
  if (other) peopleChanged();
  if (S.view === 'live' || S.over) drawLive();
  if (isOwn(S.view) && was !== srv().status) { loadView().catch(() => {}); drawView(); return; }
  if (S.view === 'map') { if (M.page) M.page.live(); return; }
  if (['servers', 'overview', 'world', 'quick'].includes(S.view)) refreshView();
}
const EVENTS = {
  state: (servers) => takeServers({servers}),
  backups() { loadBackups().then(() => { if (S.view === 'backups') refreshView(); }).catch(() => {}); },
  jobs(l) { const was = S.jobs; S.jobs = l || []; takeJobs(was); },
  // The page follows the loading by itself, it only has to learn that one has begun.
  sync() { if (S.update && !syncRunning()) EVENTS.updates(); },
  updates() { loadUpdate().then(() => { if (S.view === 'updates') refreshView(); }).catch(() => {}); },
  chat(m) {
    peopleChanged();
    const o = of(m.server); o.chat.push(m); if (o.chat.length > 2000) o.chat.shift();
    if (m.server === S.at && L.page) L.page.chat(m);
    if (m.server === S.at && ['chat', 'quick'].includes(S.view)) appendChat(m);
    else if (['chat', 'command'].includes(m.kind)) { S.unread[m.server] = (S.unread[m.server] || 0) + 1; refreshTop(); }
  },
  console(d) { pushConsole(d.server, d.line.text, null, d.line.n); }
};
function pushConsole(id, text, cls, n) {
  const list = of(id).console;
  if (n && list.some((l) => l[2] === n)) return;
  list.push([text, cls, n]);
  if (list.length > 1000) list.shift();
  const box = id === S.at && S.view === 'console' && $('console-lines');
  if (box) { const end = box.scrollTop + box.clientHeight > box.scrollHeight - 30, none = box.querySelector('.none'); if (none) none.remove(); box.append(h('div', {class: cls}, text)); if (end) box.scrollTop = box.scrollHeight; }
}

/* ---- frame ---- */
async function setLang(l) {
  LANG = l;
  document.documentElement.lang = l;
  try { localStorage.setItem('lang', l); } catch (e) { /* optional */ }
  draw();
  if (S.me) { S.me.lang = l; api('profile', {lang: l}).catch(() => {}); }
}
const langSwitch = () => h('div', {class: 'seg', role: 'group', 'aria-label': t('language')}, [['en', 'EN', 'English'], ['cs', 'CZ', 'Čeština']].map(([v, l, full]) => h('button', {type: 'button', title: full, 'aria-label': full, 'aria-pressed': String(LANG === v), onclick: () => setLang(v)}, l)));
function toggleTheme() {
  const r = document.documentElement;
  r.dataset.theme = r.dataset.theme === 'dark' ? 'light' : 'dark';
  try { localStorage.setItem('theme', r.dataset.theme); } catch (e) { /* optional */ }
}
/** A length of time in words: 1 day, 6 hours. */
const spell = (n, unit) => new Intl.NumberFormat(locale(), {style: 'unit', unit, unitDisplay: 'long'}).format(n);
const address = (view = S.over ? 'live' : S.view) => '#' + (OWN.includes(view) ? S.at + '/' : '') + view;
/** Reads the page from the address: #players or #server/map. */
function fromAddress() {
  const [a, b] = decodeURIComponent(location.hash.slice(1)).split('/');
  if (b && serverById(a) && OWN.includes(b)) return [b, a];
  return COMMON.includes(a) ? [a, S.at] : null;
}
/** Pages that need a chosen server. The quick page lives only in the panel beside the live game. */
const isOwn = (view) => OWN.includes(view) || view === 'quick';
function go(view, id = S.at) {
  if (isOwn(view) && !serverById(id)) view = 'servers';
  if (view === 'live' || !serverById(id)) S.over = false; else if (view === 'quick' || isFull()) S.over = true; // without the menu there is only the panel
  if (S.over) S.panelView = view;
  S.view = view; S.at = id;
  if (['chat', 'quick'].includes(view)) S.unread[id] = 0;
  try { if (id) localStorage.setItem('server', id); } catch (e) { /* optional */ }
  if (location.hash !== address()) history.pushState(null, '', address());
  const f = document.querySelector('.frame'); if (f) f.classList.remove('open');
  refreshTop(); drawView();
  loadView().catch(report);
}
/** Another server on the same page, when the page belongs to a server. */
const pickServer = (id) => go(OWN.includes(S.view) ? S.view : 'overview', id);
function draw() {
  if (!S.me) { $('app').replaceChildren(loginPage()); return; }
  topKey = panelKey = '';
  if (!$('main')) $('app').replaceChildren(h('div', {class: 'frame'}, h('header', {class: 'top', id: 'top'}), h('nav', {id: 'nav'}), h('main', {id: 'main'}, h('div', {id: 'live', hidden: true}), panelParts())));
  refreshTop(); drawView();
}
/** The clock of the game: a day has 24000 ticks and begins at 6:00. */
const gameMinutes = (g) => Math.floor(360 + g.time * 0.06) % 1440;
function gameClock(g) { const m = gameMinutes(g); return `${Math.floor(m / 60)}:${String(m % 60).padStart(2, '0')}`; }
const lampOf = (s) => (!S.online || !s || s.status === 'stopped' ? 'off' : s.status === 'running' && !s.busy ? '' : 'paused');
const stateText = (s) => (!S.online ? t('offline') : !s ? '' : s.busy ? t('busy_' + s.busy) : t('sv_' + s.status) + (s.progress ? ' ' + (s.progress.match(/[\d.,]+\s*%/) || [''])[0] : ''));
const lamp = (s) => h('div', {class: 'lamp ' + lampOf(s), title: stateText(s)}, h('i'), h('span', {}, stateText(s)));
let topKey = '';
/** Numbers beside pages in the menus. */
function navBadges() {
  const g = game(), all = total((S.servers || []).map((x) => (x.state ? x.state.players.length : 0)));
  return {chat: S.unread[S.at] || 0, overview: g ? g.players.length : 0, players: all, updates: updatesFound(), servers: S.jobs.filter(jobRuns).length, mods: srv() ? newerMods(S.at) : 0, backups: S.backups && S.backups.problem ? '!' : 0};
}
function refreshTop() {
  const top = $('top');
  if (!top) return;
  const s = srv(), g = game();
  const badge = navBadges(); drawPanel();
  const key = JSON.stringify([LANG, S.view, S.at, badge, (S.servers || []).map((x) => [x.id, x.name, stateText(x)])]);
  if (key === topKey && top.firstChild) { if ($('clock')) $('clock').textContent = g ? gameClock(g) : '–:––'; return; }
  if (top.contains(document.activeElement) && document.activeElement.tagName === 'SELECT' && top.firstChild) return; // the list of servers is open
  topKey = key;
  top.replaceChildren(...[
    h('button', {class: 'icon menu', type: 'button', 'aria-label': t('menu'), onclick: () => document.querySelector('.frame').classList.toggle('open')}, icon('menu')),
    h('div', {class: 'brand'}, h('img', {src: 'favicon.svg', alt: ''}), h('span', {}, 'MCAdmin')),
    h('div', {class: 'server grow'}, S.servers && S.servers.length ? choose(S.at, S.servers.map((x) => [x.id, x.name + (x.status === 'running' ? '' : ` (${stateText(x)})`)]), (id) => { document.activeElement.blur(); pickServer(id); }, {class: 'server-pick', 'aria-label': t('server')}) : null),
    s ? lamp(s) : null,
    s ? h('div', {class: 'clock', id: 'clock', title: t('game_time')}, g ? gameClock(g) : '–:––') : null,
    langSwitch(),
    h('button', {class: 'icon', type: 'button', title: t('theme'), 'aria-label': t('theme'), onclick: toggleTheme}, icon('theme')),
    h('button', {class: 'icon', type: 'button', title: `${t('logout')} (${S.me.name})`, 'aria-label': t('logout'), onclick: async () => { try { await api('logout', {}); } catch (e) { /* the session is dropped anyway */ } closeSocket(); location.reload(); }}, icon('out'))].filter(Boolean));
  const item = (v) => h('button', {type: 'button', 'aria-current': S.view === v ? 'page' : null, onclick: () => go(v)}, icon(v), t(v), badge[v] ? h('span', {class: 'badge'}, badge[v]) : null);
  $('nav').replaceChildren(...(s ? [h('div', {class: 'nav-title'}, s.name), ...OWN.map(item)] : []), h('div', {class: 'nav-title'}, t('all_servers')), ...COMMON.map(item));
}
const PAGES = {};
let pageCleanup = null;
function drawView() {
  const v = $('view');
  if (!v) return;
  drawPanel();
  const main = $('main'), full = ['map', 'live'].includes(S.view), mark = S.at + '/' + S.view + !!S.over, scroll = main.dataset.view === mark ? scroller().scrollTop : 0;
  if (pageCleanup) { pageCleanup(); pageCleanup = null; }
  main.className = S.over || full ? 'full' : ''; $('panel-body').className = S.over && full ? 'full' : '';
  main.dataset.view = mark;
  $('live').hidden = S.view !== 'live' && !S.over; drawLive();
  let page;
  try { page = !S.servers ? [h('div', {class: 'empty'}, t('loading'))] : S.view === 'live' ? [] : [PAGES[S.view]()].flat(9).filter(Boolean); } catch (e) { console.error(e); page = [header(t(S.view)), h('div', {class: 'note bad'}, t('page_failed') + ' ' + e.message)]; }
  v.replaceChildren(...page);
  scroller().scrollTop = scroll;
}
/** Redraws live data unless the user is just typing or choosing something. */
let pressed = 0, waitsForRelease = 0;
addEventListener('pointerdown', () => { pressed = Date.now(); }, true);
for (const e of ['pointerup', 'pointercancel']) addEventListener(e, () => { pressed = 0; }, true);
function refreshView() {
  // A click is lost when its button is replaced between pressing and releasing.
  if (pressed && Date.now() - pressed < 5000) { clearTimeout(waitsForRelease); waitsForRelease = setTimeout(refreshView, 150); return; }
  const a = document.activeElement;
  if (a && $('view') && $('view').contains(a) && ['INPUT', 'SELECT', 'TEXTAREA'].includes(a.tagName) && a.type !== 'checkbox') return;
  if (document.querySelector('.chart:hover,.popup')) return; // keep the tooltip readable
  const mark = a && a.dataset ? a.dataset.focus : null;
  drawView();
  if (mark) { const n = document.querySelector(`[data-focus="${CSS.escape(mark)}"]`); if (n) n.focus({preventScroll: true}); }
}
async function loadView() {
  const v = S.view, at = S.at, need = {
    servers: loadServers, world: loadWorld, map: null, live: null, players: loadPlayers, access: loadPlayers, settings: loadSettings, chat: loadChat, quick: loadChat, console: loadConsole, worlds: loadWorlds, ticks: () => Promise.all([loadTicks(), loadOptimize(), loadMods().catch(() => {}), loadLibrary().catch(() => {})]), overview: loadSettings, mods: loadMods, files: loadFiles,
    admins: async () => { S.admins = await api('admins'); }, records: loadRecords, updates: loadUpdate, backups: loadBackups, status: loadStatus, messages: loadMessages, rules: loadRules
  }[v];
  if (v !== 'players' && v !== 'access') loadAccess().catch(() => {}); // menus of players tell who is an operator
  if (!need) return;
  await need();
  if (S.view === v && S.at === at) refreshView();
}
async function loadServers() { takeServers(await api('servers')); }
const offlineNote = () => {
  const s = srv();
  if (!S.online) return h('div', {class: 'note space'}, t('reconnecting'));
  if (s.trouble) return h('div', {class: 'note bad space'}, t('bridge_trouble') + ' ' + s.trouble);
  if (s.status !== 'running') return h('div', {class: 'note space'}, s.status === 'starting' ? t('starting_help') + (s.progress ? ' ' + s.progress : '') : t(s.status === 'stopping' ? 'stopping_help' : 'offline_help'));
  if (!s.bridge) return h('div', {class: 'note space'}, t('plain_help'));
  return s.waits || s.behind ? h('div', {class: 'note row space'}, h('span', {class: 'grow'}, t(s.waits ? 'mods_wait' : 'bridge_old')), button(t('restart'), act(() => service(s, 'restart')), 'small', {disabled: !!s.busy, 'data-focus': 'waits'})) : null;
};

/* ---- sign in ---- */
function loginPage() {
  const err = h('div', {class: 'note bad', role: 'alert', hidden: true});
  const form = h('form', {onsubmit: async (e) => {
    e.preventDefault();
    const b = form.querySelector('.go'); b.disabled = true; err.hidden = true;
    try { const lang = LANG; await api('login', Object.fromEntries(new FormData(form))); await start(); if (LANG !== lang) setLang(lang); } catch (x) { err.textContent = x.message; err.hidden = false; form.password.value = ''; form.password.focus(); } finally { b.disabled = false; }
  }}, h('h1', {}, 'MCAdmin'), err,
    h('label', {class: 'field'}, t('user_name'), h('input', {name: 'name', autocomplete: 'username', autocapitalize: 'none', required: true, autofocus: true, value: S.drafts.user || '', oninput: (e) => { S.drafts.user = e.target.value; }})),
    passwordField('password', 'password', {autocomplete: 'current-password', required: true}),
    h('button', {class: 'btn go'}, t('sign_in')));
  return h('div', {class: 'login'}, h('div', {class: 'art', 'aria-hidden': 'true'}, landArt()), h('div', {class: 'side'}, langSwitch(), form));
}
/** A cut through a world made of blocks: hills, caves, ores and the underworld. */
function landArt() {
  const n = 30, a = 900 / n, s = svg('svg', {viewBox: '0 0 900 900', preserveAspectRatio: 'xMidYMid slice'});
  let seed = 7; const rnd = () => (seed = seed * 16807 % 2147483647) / 2147483647;
  const box = (x, y, fill, w = 1, k = 1) => s.append(svg('rect', {x: x * a, y: y * a, width: w * a + 0.6, height: k * a + 0.6, fill}));
  s.append(svg('rect', {width: 900, height: 900, fill: '#103529'}));
  for (let i = 0; i < 26; i++) s.append(svg('rect', {x: Math.floor(rnd() * 150) * 6, y: Math.floor(rnd() * 34) * 6, width: 6, height: 6, fill: '#eef5f0', opacity: 0.25 + rnd() * 0.5}));
  box(22, 2, '#f0b429', 3, 3); box(23, 3, '#103529', 2, 1);
  const top = (x) => Math.round(9 + 2.2 * Math.sin(x / 4.2) + 1.3 * Math.sin(x / 1.9 + 2));
  const cave = (x, y) => Math.sin(x / 2.6 + y / 3.1) + Math.cos(y / 1.7 - x / 4.4) > 1.05 && y > top(x) + 3;
  for (let x = 0; x < n; x++) for (let y = top(x); y < n; y++) {
    if (cave(x, y)) { box(x, y, y > 25 ? '#c85f12' : '#0c2a21'); continue; }
    const r = rnd();
    box(x, y, y === top(x) ? '#4c9c24' : y > 26 ? (r < 0.3 ? '#5b2a22' : '#6d352a') : y > top(x) + 6 ? (r < 0.05 ? '#f0b429' : r < 0.1 ? '#3c9cd8' : r < 0.4 ? '#5d6b66' : '#677670') : r < 0.06 ? '#c98a55' : r < 0.45 ? '#7a5236' : '#86603f');
  }
  for (const x of [4, 12, 19, 27]) { const y = top(x), k = 3 + (x % 3); box(x, y - k, '#6b472d', 1, k); box(x - 1, y - k - 2, '#4c9c24', 3, 2); box(x, y - k - 3, '#5cb32e', 1, 1); }
  return s;
}

/* ---- a server ---- */
async function service(s, action) {
  const n = s.state ? s.state.players.length : 0;
  if (action !== 'start' && !await ask({title: t(action + '_ask', s.name), help: t(action + '_help') + (n && action !== 'kill' ? ' ' + t('players_here', n) : ''), ok: t(action), bad: action !== 'restart'})) return;
  if (action === 'start' && !await readyToStart(s)) return;
  const other = action === 'start' && S.servers.find((x) => x.id !== s.id && x.status !== 'stopped');
  if (other && !await ask({title: t('switch_ask', s.name), help: t('switch_help', other.name) + (other.state && other.state.players.length ? ' ' + t('players_here', other.state.players.length) : ''), ok: t('switch_do'), bad: true})) return;
  await api(`server/${s.id}/service`, {action, switch: !!other}); toast(t('done_' + action));
}
const serviceButtons = (s, small) => {
  const b = (action, cls) => button(t(action), act(() => service(s, action)), `${cls} ${small || ''}`, {disabled: !!s.busy, 'data-focus': action + s.id});
  return s.status === 'stopped' ? b('start', 'go') : s.status === 'running' ? [b('restart', ''), b('stop', 'bad')] : s.status === 'starting' ? b('stop', 'bad') : b('kill', 'bad');
};
const joinAddress = (s) => location.hostname + ':' + s.port;
const GAME_MODES = [0, 1, 2, 3];
const heldName = (id) => (id ? itemTitle(id) : '');
const lifeBar = (now, max, cls = '') => h('span', {class: 'life ' + cls, title: `${num(now)} / ${num(max)}`}, h('i', {style: {width: Math.max(0, Math.min(100, now / (max || 1) * 100)) + '%'}}), h('b', {}, `${num(now)} / ${num(max)}`));
function onlineTable() {
  const g = game();
  if (!g || !g.players.length) return h('div', {class: 'empty'}, t('no_players'));
  return dataTable('online', g.players.map((p) => ({...p, i: p.id})), [
    ['name', 'name', 'node', (p) => p.name, (p) => h('span', {class: 'co'}, h('i', {class: 'livery', style: {background: nameColour(p.name)}}), h('b', {}, p.name), p.dead ? h('span', {class: 'tag bad'}, t('dead')) : null, p.mode ? h('span', {class: 'tag'}, t('gm_' + p.mode)) : null)],
    ['life', 'life', 'node', (p) => p.life, (p) => lifeBar(p.life, p.lifeMax)], ['mana', 'mana', 'node', (p) => p.mana, (p) => lifeBar(p.mana, p.manaMax, 'mana')],
    ['level', 'level', 'num', (p) => p.level], ['dim', 'dimension', 'text', (p) => dimName(p.dim)], ['held', 'held', 'text', (p) => heldName(p.held) || '–'], ['since', 'here_since', 'node', (p) => p.since || 0, (p) => (p.since ? duration(Math.max(0, Date.now() / 1000 - since(p.since))) : '–')]], playerItems, 'no_players');
}
/** Times come in seconds or in the form of JSON. */
const since = (v) => (typeof v === 'number' ? (v > 1e11 ? v / 1000 : v) : new Date(v) / 1000);
PAGES.overview = () => {
  const s = srv(), g = game();
  const quick = draft('quick' + s.id, {placeholder: t('message'), 'aria-label': t('message'), maxlength: '400', autocomplete: 'off'});
  return [header(s.name, button([icon('settings'), h('span', {}, t('sv_edit'))], act(() => editServer(s)), 'with-icon', {'data-focus': 'edit'})), offlineNote(), startNotes(s), h('div', {class: 'split'},
    h('div', {class: 'stack'}, panel([t('here_now'), g ? h('span', {class: 'soft'}, `${g.players.length} / ${g.max}`) : null], onlineTable(),
      g ? h('form', {class: 'send', onsubmit: act(async () => { const text = quick.value.trim(); if (!text) return; await sapi('chat', {text}); quick.value = S.drafts['quick' + s.id] = ''; }, 'msg_sent')}, quick, h('button', {class: 'btn go'}, t('send'))) : null),
    g && g.bosses.length ? panel([t('bosses_now')], h('div', {class: 'pad stack tight'}, g.bosses.map((b) => h('div', {class: 'row'}, h('b', {class: 'grow'}, b.name), lifeBar(b.life, b.lifeMax))))) : null,
    g ? panel([t('world'), button(t('open'), () => go('world'), 'small', {'data-focus': 'openworld'})], h('div', {class: 'pad'}, worldFacts(g))) : null),
    h('div', {class: 'stack'},
      panel([t('server')], h('div', {class: 'pad stack', style: {gap: '14px'}},
        facts([[t('service_state'), stateText(s)], s.status !== 'stopped' && s.since ? [t('uptime'), duration(Date.now() / 1000 - s.since)] : null, [t('version'), s.version], s.pack && s.pack.name ? [t('modpack'), s.pack.name + (s.pack.version ? ' · ' + s.pack.version : '')] : null, [t('memory'), gigs(s.memory)], ['Java', s.java || s.javaWant],
          g ? [t('speed'), t('ticks', fixed(g.rate, 1)) + (g.mspt ? ` · ${fixed(g.mspt, 1)} ms` : '')] : null, [t('autostart'), t(s.auto ? 'yes' : 'no')]]),
        h('div', {class: 'row'}, serviceButtons(s), g ? button(t('save_now'), act(async () => { await sapi('worlds', {action: 'save'}); toast(t('world_saved')); }), '', {'data-focus': 'savenow'}) : null))),
      panel([t('connection')], h('dl', {class: 'pad secrets'},
        h('dt', {}, t('address')), h('dd', {class: 'row'}, h('code', {class: 'grow'}, joinAddress(s)), copyButton(() => joinAddress(s), 'addr')), h('dt', {}, t('join_with')), h('dd', {}, t(s.loader === 'vanilla' ? 'join_vanilla' : 'join_modded', s.mc, s.pack && s.pack.name ? s.pack.name : s.version)))),
      panel([t('worlds'), button(t('open'), () => go('worlds'), 'small', {'data-focus': 'openworlds'})], h('div', {class: 'pad'}, facts([[t('file'), s.world || '–'], [t('last_copy'), s.snapshot ? when(s.snapshot) : '–']])))))];
};
/* ---- the players who are here ---- */
const reasonField = () => h('label', {class: 'field'}, t('reason'), h('input', {name: 'text', maxlength: '150'}));
const who = (p) => ({id: p.id, name: p.name});
const gigs = (mb) => new Intl.NumberFormat(locale(), {maximumFractionDigits: 1}).format(mb / 1024) + ' GB';
/** Creatures and effects of the game and its mods for a choice: [id, name]. */
const pairs = (o) => Object.entries(o).map(([id, n]) => [id, n || tidy(id)]);
const USUAL_CREATURES = () => 'zombie skeleton creeper spider enderman witch slime villager iron_golem cow pig sheep chicken horse wolf cat allay warden blaze ghast'.split(' ').map((n) => ['minecraft:' + n, tidy(n)]);
const USUAL_EFFECTS = () => 'speed slowness haste mining_fatigue strength instant_health instant_damage jump_boost nausea regeneration resistance fire_resistance water_breathing invisibility blindness night_vision hunger weakness poison wither health_boost absorption saturation glowing levitation luck unluck slow_falling conduit_power dolphins_grace bad_omen hero_of_the_village darkness'.split(' ').map((n) => ['minecraft:' + n, tidy(n)]);
const creatureList = () => { const l = library(), x = l ? pairs(l.entities) : []; return x.length ? x : USUAL_CREATURES(); };
const effectList = () => { const l = library(), x = l ? pairs(l.effects) : []; return x.length ? x : USUAL_EFFECTS(); };
/** A field that finds one of thousands of names. */
function findField(name, label, list, need = true) {
  const hidden = h('input', {type: 'hidden', name}), found = h('div', {class: 'found', role: 'listbox'}), text = h('input', {type: 'text', autocomplete: 'off', placeholder: t('find_name'), required: need, oninput: () => { hidden.value = ''; look(); }});
  const take = (x) => { hidden.value = x[0]; text.value = x[1]; found.replaceChildren(); };
  const look = () => {
    const q = plainText(text.value.trim()), id = text.value.trim();
    const hits = q ? list.filter((x) => x[0] === id || plainText(x[1]).includes(q) || x[0].includes(q)).sort((a, b) => (plainText(b[1]) === q) - (plainText(a[1]) === q) || plainText(b[1]).startsWith(q) - plainText(a[1]).startsWith(q)).slice(0, 30) : [];
    if (hits.length && plainText(hits[0][1]) === q) hidden.value = hits[0][0];
    found.replaceChildren(...hits.map((x) => h('button', {type: 'button', role: 'option', onclick: () => take(x)}, h('span', {class: 'grow'}, x[1]), h('span', {class: 'soft'}, x[0]))));
  };
  return h('div', {class: 'field'}, h('label', {class: 'field'}, h('b', {}, label), text), hidden, found);
}
const needName = (key) => (d) => (d[key] ? '' : t('pick_name'));
const number = (name, label, value, min, max) => h('label', {class: 'field'}, h('b', {}, label), h('input', {type: 'number', name, required: true, value: String(value), min: String(min), max: String(max)}));
const players = {
  write: (p) => { of().chatTo = p.id + ':' + p.name; go('chat'); },
  give: (p) => giveItem(p),
  async buff(p) {
    await loadLibrary().catch(() => {});
    const r = await askUntil({title: t('buff_title', p.name), ok: t('buff_give'), check: needName('buff'), fields: [findField('buff', t('buff'), effectList()), h('div', {class: 'pair'}, number('seconds', t('seconds'), 300, 1, 1000000), number('level', t('level'), 1, 1, 256))]}, (d) => doAction('buff', {...who(p), thing: d.buff, number: +d.seconds, extra: +d.level - 1}, null));
    if (r) toast(t('done'));
  },
  async level(p) { const r = await askUntil({title: t('level_title', p.name), ok: t('save'), fields: number('level', t('level'), p.level, 0, 100000)}, (d) => doAction('level', {...who(p), value: +d.level}, null)); if (r) toast(t('done')); },
  async mode(p, v) { await doAction('gamemode', {...who(p), value: v}); },
  async teleport(p) {
    const g = game(), others = g.players.filter((x) => x.id !== p.id), res = await sapi('world/residents').catch(() => []), at = (x) => JSON.stringify({x: Math.floor(x.x), y: Math.floor(x.y), h: Math.round(x.h), dim: x.dim || OVERWORLD}), dims = [...new Set([OVERWORLD, 'minecraft:the_nether', 'minecraft:the_end', ...g.players.map((x) => x.dim)])];
    const places = [['', t('by_numbers')], [JSON.stringify({x: g.spawnX, y: g.spawnY, h: g.spawnH, dim: OVERWORLD}), t('spawn_point')], ...others.map((x) => [at(x), `${t('player')}: ${x.name}`]), ...res.slice(0, 80).map((x) => [at(x), `${t('resident')}: ${x.name}`])], own = h('div', {class: 'stack tight'}, h('div', {class: 'triple'}, number('x', 'X', Math.floor(p.x), -3e7, 3e7), h('label', {class: 'field'}, h('b', {}, t('height')), h('input', {type: 'number', name: 'h', placeholder: t('height_top'), min: '-2048', max: '2047'})), number('y', 'Z', Math.floor(p.y), -3e7, 3e7)), field(t('dimension'), choose(p.dim, dims.map((d) => [d, dimName(d)]), () => {}, {name: 'dim'})));
    const r = await askUntil({title: t('teleport_title', p.name), help: t('teleport_help'), ok: t('teleport'), fields: h('div', {class: 'stack'}, field(t('where'), choose('', places, (v) => { own.hidden = !!v; }, {name: 'to'})), own)}, (d) => doAction('teleport', {...who(p), ...(d.to ? JSON.parse(d.to) : {x: +d.x, y: +d.y, dim: d.dim, ...(d.h === '' ? {} : {h: +d.h})})}, null));
    if (r) toast(t('teleported'));
  },
  inventory: (p) => showInventory(p),
  async kill(p) { if (await sure(t('kill_title', p.name), t('kill_player_help'), t('kill_player'))) await doAction('kill', who(p)); },
  async kick(p) { const r = await ask({title: t('kick_title', p.name), ok: t('kick'), bad: true, fields: reasonField()}); if (r) await doAction('kick', {...who(p), text: r.text}, 'kicked'); },
  ban: (p) => banForm({name: p.name, ip: bareAddress(p.ip), server: S.at})
};
const bareAddress = (ip) => (ip || '').replace(/^\[?(.*?)\]?:\d+$/, '$1');
const playerItems = (p) => [p.name, [t('write'), () => players.write(p)], [t('pl_open'), () => pickPerson(p.name.toLowerCase())], [t('watch_live'), () => watchAt(p.x, p.y, p.name, p.dim, p.h)], [t('go_here_3d'), () => walkTo(p.x, p.y, p.dim, p.h)], [t('show_on_map'), () => showOnMap(p.x, p.y, p.dim)], [t('inventory'), () => players.inventory(p)], [t('nbt_all') + '…', () => openPlayerData(p.name)], null,
  [t('give'), () => players.give(p)], [t('heal'), () => doAction('heal', {...who(p), value: Math.max(1, p.lifeMax)}, 'healed')], [t('buff_give'), () => players.buff(p)], [t('teleport'), () => players.teleport(p)], [t('player_place'), () => carryNow({kind: 'player', id: p.id, name: p.name})], [t('level_set'), () => players.level(p)], ...GAME_MODES.filter((m) => m !== p.mode).map((m) => [t('gm_to', t('gm_' + m)), () => players.mode(p, m)]), [t('copy_address'), () => copyText(bareAddress(p.ip))], null, ...accessItems(p.name, S.at),
  [t('kill_player'), () => players.kill(p), 'bad'], [t('kick'), () => players.kick(p), 'bad'], [t('ban'), () => players.ban(p), 'bad']];

/* ---- chat ---- */
async function loadChat() { const o = of(), d = await sapi('chat'), last = d.length ? d[0].id : 0; o.chat = d.slice().reverse().concat(o.chat.filter((m) => m.id > last)); o.chatEnd = d.length < 100; }
const QUIET = ['join', 'leave', 'death', 'boss', 'event', 'command', 'warned'];
/** What happened, in words. */
function eventText(m) {
  if (m.kind === 'command') return m.text;
  if (m.kind === 'warned') { const [rule, n] = m.text.split(' '); return t('c_warned', t('grn_' + rule), n.replace('/', ' / ')); }
  if (m.kind === 'boss') return t(m.text === 'spawn' ? 'c_boss_spawn' : 'c_boss_defeated');
  if (m.kind === 'event') return t(m.text === 'start' ? 'c_event_start' : 'c_event_end');
  if (m.kind === 'leave') return t('c_leave') + (m.text ? ': ' + t('end_' + m.text) : '');
  if (m.kind === 'death') return m.text ? '– ' + m.text : t('c_death');
  return QUIET.includes(m.kind) ? t('c_' + m.kind) : null;
}
const authorOf = (m) => (m.kind === 'event' ? t('ev_' + m.author) : m.kind === 'auto' ? t('c_auto') : m.author || t('server'));
/** Colours in a text: [c/FF0000:red text]. */
function gameText(text) {
  return text.split(/(\[c\/[0-9a-fA-F]{3,6}:(?:\\\]|[^\]])*\])/).map((x) => { const m = /^\[c\/([0-9a-fA-F]{3,6}):((?:\\\]|[^\]])*)\]$/.exec(x); return m ? h('span', {class: 'tinted', style: {color: '#' + m[1].padStart(6, '0')}}, m[2].replaceAll('\\]', ']')) : x; });
}
function chatLine(m) {
  const event = QUIET.includes(m.kind), today = new Date(m.time).toDateString() === new Date().toDateString(), p = m.server === S.at && here().find((x) => x.name === m.author);
  return h('div', {oncontextmenu: contextMenu(() => (p ? [...playerItems(p), null] : [authorOf(m)]).concat([[t('copy_message'), () => copyText(m.text || eventText(m))]])), class: 'msg' + (event ? ' event' : m.kind === 'auto' ? ' told' : '') + (['admin', 'private'].includes(m.kind) ? ' mine' : '')}, h('time', {}, today ? clock(m.time) : when(m.time)),
    h('span', {}, h('b', {}, authorOf(m)), ' ', m.kind === 'private' ? [h('span', {class: 'tag'}, t('c_private')), ' '] : null, event ? eventText(m) : /\n/.test(m.text || '') ? h('span', {class: 'block'}, gameText(m.text)) : gameText(m.text)));
}
function appendChat(m) { const b = $('chat-lines'); if (!b) return; const e = b.querySelector('.empty'); if (e) e.remove(); const end = b.scrollTop + b.clientHeight > b.scrollHeight - 40; b.append(chatLine(m)); if (end) b.scrollTop = b.scrollHeight; }
PAGES.chat = () => [header(t('chat')), offlineNote(), h('section', {class: 'sheet chat'}, chatBox())];
/** Lines of the chat with a field to write. */
function chatBox() {
  const o = of(), key = 'chat' + S.at, l = here();
  if (o.chatTo && !l.some((p) => p.id + ':' + p.name === o.chatTo)) o.chatTo = '';
  const to = choose(o.chatTo, [['', t('everyone')], ...l.map((p) => [p.id + ':' + p.name, p.name])], (v) => { o.chatTo = v; }, {'aria-label': t('to')});
  const input = draft(key, {placeholder: t('message'), 'aria-label': t('message'), maxlength: '400', autocomplete: 'off'});
  const box = h('div', {class: 'lines', id: 'chat-lines', tabindex: '0'}, o.chatEnd || !o.chat.length ? null : h('div', {}, button(t('older'), act(async () => { const old = await sapi('chat?before=' + o.chat[0].id); o.chatEnd = old.length < 100; o.chat = old.reverse().concat(o.chat); drawView(); $('chat-lines').scrollTop = 0; }), 'small')), o.chat.length ? o.chat.map(chatLine) : h('div', {class: 'empty'}, t('no_chat')));
  setTimeout(() => { box.scrollTop = box.scrollHeight; });
  return h('div', {class: 'chat'}, box, h('form', {class: 'send', onsubmit: async (e) => {
    e.preventDefault(); const text = input.value.trim(); if (!text) return;
    try {
      if (o.chatTo) { const i = o.chatTo.indexOf(':'); await sapi('messages', {action: 'send', colour: '#ffcc33', text, player: +o.chatTo.slice(0, i), name: o.chatTo.slice(i + 1)}); } else await sapi('chat', {text});
      input.value = S.drafts[key] = '';
    } catch (x) { report(x); }
    input.focus();
  }}, to, input, h('button', {class: 'btn go', disabled: !game()}, t('send'))));
}

/* ---- console ---- */
async function loadConsole() {
  const o = of(), d = await sapi('console'), last = d.length ? d[d.length - 1].n : 0;
  o.console = d.map((l) => [l.text, null, l.n]).concat(o.console.filter((l) => l[2] > last || !l[2] && l[1] === 'in' && !d.length));
}
PAGES.console = () => {
  let pos = S.consoleHistory.length;
  const o = of(), key = 'console' + S.at, on = srv().status !== 'stopped';
  const input = draft(key, {placeholder: t('command'), 'aria-label': t('command'), autocomplete: 'off', autocapitalize: 'none', spellcheck: 'false', maxlength: '4000', onkeydown: (e) => {
    if (e.key !== 'ArrowUp' && e.key !== 'ArrowDown') return;
    e.preventDefault(); pos = Math.max(0, Math.min(S.consoleHistory.length, pos + (e.key === 'ArrowUp' ? -1 : 1))); input.value = S.drafts[key] = S.consoleHistory[pos] || '';
  }});
  const box = h('div', {class: 'lines log', id: 'console-lines', tabindex: '0'}, o.console.length ? null : h('div', {class: 'soft none'}, t('console_help')), o.console.map(([x, c]) => h('div', {class: c}, x)));
  setTimeout(() => { box.scrollTop = box.scrollHeight; });
  return [header(t('console')), offlineNote(), h('section', {class: 'sheet chat'}, box, h('form', {class: 'send', onsubmit: async (e) => {
    e.preventDefault(); const c = input.value.trim(); if (!c) return;
    S.consoleHistory.push(c); pos = S.consoleHistory.length; input.value = S.drafts[key] = ''; pushConsole(S.at, '> ' + c, 'in');
    try { await sapi('console', {command: c}); } catch (x) { report(x); }
  }}, input, h('button', {class: 'btn go', disabled: !on}, t('run'))))];
};

/* ---- records ---- */
async function loadRecords() { if (S.recordTab === 'actions') S.audit = await api('audit'); else S.log = S.at ? (await sapi('log')).text : ''; }
PAGES.records = () => {
  const tab = (v) => { S.recordTab = v; S.log = null; drawView(); loadView().catch(report); };
  let body;
  if (S.recordTab === 'actions') body = S.audit && S.audit.length ? h('div', {class: 'table'}, h('table', {}, h('thead', {}, h('tr', {}, ['time', 'who', 'action', 'detail'].map((k) => h('th', {}, t(k))))), h('tbody', {}, S.audit.map((a) => h('tr', {}, h('td', {class: 'nowrap'}, when(a.time)), h('td', {}, a.admin), h('td', {class: 'nowrap'}, TEXT['a_' + a.action] ? t('a_' + a.action) : a.action), h('td', {style: {overflowWrap: 'anywhere'}}, a.detail)))))) : h('div', {class: 'empty'}, t(S.audit ? 'nothing_yet' : 'loading'));
  else { body = h('div', {class: 'lines log', tabindex: '0'}, S.log === null ? t('loading') : S.log || t('nothing_yet')); setTimeout(() => { body.scrollTop = body.scrollHeight; }); }
  const name = srv() ? t('log_of', srv().name) : t('server_log');
  return [header(t('records'), segment(S.recordTab, [['actions', t('actions')], ['log', name]], tab), button(t('refresh'), act(loadView))), h('section', {class: S.recordTab === 'actions' ? 'sheet' : 'sheet chat'}, body)];
};
/* ---- administrators ---- */
PAGES.admins = () => {
  const pw = (name, label, ac) => passwordField(name, label, {autocomplete: ac, required: true, minlength: ac === 'new-password' ? '10' : null, placeholder: ac === 'new-password' ? t('password_rule') : null});
  const mine = h('form', {class: 'pad stack', style: {gap: '14px', padding: '14px 16px'}, onsubmit: async (e) => { e.preventDefault(); try { const d = Object.fromEntries(new FormData(mine)), wrong = samePasswords(d); if (wrong) throw new ApiError(wrong); await api('profile', d); mine.reset(); toast(t('password_changed')); } catch (x) { report(x); } }}, h('input', {type: 'text', class: 'sr', autocomplete: 'username', value: S.me.name, tabindex: '-1', 'aria-hidden': 'true', readOnly: true}), pw('old', 'old_password', 'current-password'), pw('new', 'new_password', 'new-password'), pw('repeat', 'repeat_password', 'new-password'), h('div', {}, h('button', {class: 'btn go'}, t('change_password'))));
  return [header(t('admins'), button(t('add_admin'), act(async () => {
    const r = await ask({title: t('add_admin'), ok: t('add_admin'), check: samePasswords, fields: [h('label', {class: 'field'}, t('user_name'), h('input', {name: 'name', required: true, pattern: '[A-Za-z0-9._\\-]{2,32}', autocomplete: 'off', autocapitalize: 'none'})), pw('password', 'password', 'new-password'), pw('repeat', 'repeat_password', 'new-password')]});
    if (r) { await api('admins', {action: 'create', ...r}); toast(t('admin_created')); await loadView(); }
  }), 'go')), h('div', {class: 'split'}, h('section', {class: 'sheet'}, h('div', {class: 'table'}, h('table', {}, h('thead', {}, h('tr', {}, h('th', {}, t('name')), h('th', {}, t('added')), h('th', {}, t('last_login')), h('th', {}, h('span', {class: 'sr'}, t('action'))))), h('tbody', {}, (S.admins || []).map((a) => h('tr', {}, h('td', {}, h('b', {}, a.name)), h('td', {class: 'nowrap'}, when(a.created)), h('td', {class: 'nowrap'}, a.lastLogin ? when(a.lastLogin) : t('never')), h('td', {class: 'num'}, a.name === S.me.name ? null : button(t('remove'), act(async () => { if (await ask({title: t('admin_delete_ask', a.name), help: t('admin_delete_help'), ok: t('remove'), bad: true})) { await api('admins', {action: 'delete', id: a.id}); toast(t('admin_deleted')); await loadView(); } }), 'small bad')))))))),
    h('section', {class: 'sheet'}, h('div', {class: 'title'}, h('h2', {}, t('my_password'))), mine))];
};
