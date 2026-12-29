'use strict';
/* The editor of raw data (NBT) of blocks, creatures, things, players and files. It shows a tree or the text that
 * commands use, knows what belongs where, suggests names and values and sends only what has changed. */

/* ---- data as a tree ----
 * A node is {k, v}: k is the type as in a schema (c compound, L list, B I J arrays, t text, y s i l f d numbers,
 * x something that the game has left out). Numbers stay texts, so nothing is lost by rounding. */
class DataError extends Error { constructor(text, at) { super(text); this.at = at; } }
const NBT_NUMBER = /^[-+]?(?:\d+\.?\d*|\.\d+)(?:[eE][-+]?\d+)?([bBsSlLfFdD]?)$/;
function parseData(s, loose) {
  let i = 0; const bad = (key, ...a) => { throw new DataError(t(key, ...a), i); }, space = () => { while (i < s.length && s.charCodeAt(i) <= 32) i++; };
  const quoted = () => { const q = s[i++]; let out = '', from = i; for (;;) { if (i >= s.length) bad('nbt_e_quote'); const c = s[i]; if (c === q) { out += s.slice(from, i++); return out; } if (c === '\\') { out += s.slice(from, i++); const e = s[i++]; if (e === 'u') { out += String.fromCharCode(parseInt(s.slice(i, i + 4), 16) || 63); i += 4; } else out += {n: '\n', t: '\t', r: '\r'}[e] || e; from = i; } else i++; } };
  const word = () => { const from = i; while (i < s.length && !',:{}[]; \t\r\n"'.includes(s[i])) i++; if (i === from) bad('nbt_e_value'); return s.slice(from, i); };
  const close = (end) => { space(); if (s[i] === ',') { i++; return false; } if (s[i] === end) { i++; return true; } bad(i >= s.length ? 'nbt_e_end' : 'nbt_e_comma', end); };
  const value = (deep) => {
    if (deep > 500) bad('nbt_e_value'); space(); const c = s[i];
    if (c === undefined) bad('nbt_e_end', '}');
    if (c === '{') { i++; const v = [], have = new Set(); for (space(); s[i] !== '}'; space()) { const at = i, key = s[i] === '"' || s[i] === "'" ? quoted() : (() => { const f = i; while (i < s.length && !',{}[]; \t\r\n":'.includes(s[i])) i++; if (f === i) bad('nbt_e_key'); return s.slice(f, i); })(); if (have.has(key)) { i = at; bad('nbt_e_twice', key); } have.add(key); space(); if (s[i] !== ':') bad('nbt_e_colon', key); i++; v.push([key, value(deep + 1)]); if (close('}')) return {k: 'c', v}; } i++; return {k: 'c', v}; }
    if (c === '[') {
      i++; space(); const m = /^([BIL])\s*;/.exec(s.slice(i, i + 12)), k = m ? {B: 'B', I: 'I', L: 'J'}[m[1]] : 'L', v = []; if (m) i += m[0].length;
      for (space(); s[i] !== ']'; space()) { const at = i, x = value(deep + 1); if (m) { if (x.k !== 'x' && !'ysil'.includes(x.k)) { i = at; bad('nbt_e_array'); } if (x.k !== 'x') v.push(x.v); else v.cut = true; } else { if (v.length && x.k !== v[0].k && x.k !== 'x' && v[0].k !== 'x' && !loose) { i = at; bad('nbt_e_types'); } v.push(x); } if (close(']')) return {k, v}; } i++; return {k, v};
    }
    if (c === '"' || c === "'") return {k: 't', v: quoted()}; if (s.startsWith('<...>', i)) { i += 5; return {k: 'x', v: ''}; }
    const w = word(); if (w === 'true' || w === 'false') return {k: 'y', v: w === 'true' ? '1' : '0'}; if (/^-?(NaN|Infinity)[fd]?$/.test(w)) return {k: w.endsWith('f') ? 'f' : 'd', v: w.replace(/[fd]$/, '')};
    const n = NBT_NUMBER.exec(w); if (!n) return {k: 't', v: w}; const l = n[1].toLowerCase(), k = l ? {b: 'y', s: 's', l: 'l', f: 'f', d: 'd'}[l] : /[.eE]/.test(w) ? 'd' : 'i', v = l ? w.slice(0, -1) : w;
    return {k, v: v.replace(/^\+/, '')};
  };
  const out = value(0); space(); if (i < s.length) bad('nbt_e_rest'); return out;
}
const NBT_ENDS = {y: 'b', s: 's', i: '', l: 'L', f: 'f', d: 'd'};
const dataQuote = (s) => '"' + s.replaceAll('\\', '\\\\').replaceAll('"', '\\"').replaceAll('\n', '\\n').replaceAll('\r', '\\r').replaceAll('\t', '\\t') + '"';
const dataKey = (k) => (/^[A-Za-z0-9_]+$/.test(k) ? k : dataQuote(k));
/** The text of a node. With `room` it is written on more lines. */
function dataText(n, room, deep = 0) {
  const line = (d) => (room ? '\n' + '  '.repeat(d) : ''), gap = room ? ', ' : ',';
  if (n.k === 'c') { if (!n.v.length) return '{}'; const l = n.v.map(([k, x]) => dataKey(k) + (room ? ': ' : ':') + dataText(x, room, deep + 1)), one = room && l.every((x) => !x.includes('\n')) && l.join(', ').length < 72; return one ? '{' + l.join(', ') + '}' : '{' + line(deep + 1) + l.join(',' + line(deep + 1)) + line(deep) + '}'; }
  if (n.k === 'L') { if (!n.v.length) return '[]'; const l = n.v.map((x) => dataText(x, room, deep + 1)), one = room && l.every((x) => !x.includes('\n')) && l.join(', ').length < 72; return one ? '[' + l.join(', ') + ']' : '[' + line(deep + 1) + l.join(',' + line(deep + 1)) + line(deep) + ']'; }
  if ('BIJ'.includes(n.k)) return `[${{B: 'B', I: 'I', J: 'L'}[n.k]};${room ? ' ' : ''}${n.v.map((x) => x + {B: 'b', I: '', J: 'L'}[n.k]).join(gap)}${n.v.cut ? gap + '<...>' : ''}]`;
  if (n.k === 't') return dataQuote(n.v); if (n.k === 'x') return '<...>'; return n.v + NBT_ENDS[n.k];
}
const copyNode = (n) => (n.k === 'c' ? {k: 'c', v: n.v.map(([k, x]) => [k, copyNode(x)])} : n.k === 'L' ? {k: 'L', v: n.v.map(copyNode)} : Array.isArray(n.v) ? {k: n.k, v: Object.assign([...n.v], n.v.cut ? {cut: true} : {})} : {k: n.k, v: n.v});
const childOf = (n, key) => { const x = n && n.k === 'c' && n.v.find((e) => e[0] === key); return x ? x[1] : null; };
const cutIn = (n) => n.k === 'x' || n.v.cut || n.k === 'c' && n.v.some((e) => cutIn(e[1])) || n.k === 'L' && n.v.some(cutIn);
/** What has to be done with `a` to become `b`: [{path, value}], without a value the place is removed. */
function dataChanges(a, b, path = '', out = []) {
  const put = () => { if (cutIn(b)) throw new ApiError(t('nbt_cut', path)); out.push({path, value: dataText(b)}); };
  if (a.k !== b.k) { put(); return out; }
  if (a.k === 'c') { const was = new Map(a.v), now = new Map(b.v), to = (k) => (path ? path + '.' : '') + (/^[A-Za-z0-9_]+$/.test(k) ? k : dataQuote(k)); for (const k of was.keys()) if (!now.has(k)) out.push({path: to(k)}); for (const [k, v] of now) { if (!was.has(k)) { if (cutIn(v)) throw new ApiError(t('nbt_cut', to(k))); out.push({path: to(k), value: dataText(v)}); } else dataChanges(was.get(k), v, to(k), out); } return out; }
  if (a.k === 'L' && a.v.length === b.v.length) { a.v.forEach((x, i) => dataChanges(x, b.v[i], `${path}[${i}]`, out)); return out; }
  if (dataText(a) !== dataText(b)) put(); return out;
}
/** Special data of a thing are written as [name=value,…] since 1.20.5. */
function parseMore(more) {
  if (!more) return {k: 'c', v: []}; if (more[0] !== '[') return parseData(more);
  let out = '', deep = 0, q = '', key = true; for (let i = 0; i < more.length; i++) { const c = more[i]; if (q) { out += c; if (c === '\\') out += more[++i] || ''; else if (c === q) q = ''; continue; } if (c === '"' || c === "'") { q = c; out += c; continue; } if ('{['.includes(c)) { deep++; out += deep === 1 ? '{"' : c; continue; } if ('}]'.includes(c)) { deep--; if (!deep) { if (key) out = out.replace(/,?"\s*$/, ''); out += '}'; break; } out += c; continue; } if (deep === 1 && c === '=' && key) { out = out.replace(/"\s*([^"]*?)\s*$/, (_, k) => '"' + (/[:]/.test(k) ? k : k.replace(/^(!?)/, '$1minecraft:'))) + '":'; key = false; continue; } if (deep === 1 && c === ',') { if (key) out += '":{}'; out += ',"'; key = true; continue; } out += c; }
  return parseData(out);
}
const writeMore = (n) => (!n.v.length ? '' : modernThings() ? '[' + n.v.map(([k, v]) => (k[0] === '!' ? k : k + '=' + dataText(v))).join(',') + ']' : dataText(n));

/* ---- what belongs where ---- */
const typeOfNode = (n) => ({c: 'compound', L: 'list', B: 'bytes', I: 'ints', J: 'longs', t: 'text', y: 'byte', s: 'short', i: 'int', l: 'long', f: 'float', d: 'double', x: '…'}[n.k]);
const idIn = (n) => { const x = childOf(n, 'id'); return x && x.k === 't' ? x.v : ''; };
/** The type of a value inside of a compound or a list, as far as it is known. */
function typeInside(type, node, key) {
  if (!type) return null; if (type.k === 'L') return type.in; if (type.map) return key === 'levels' || key === 'modifiers' && type.map === 'enchant' ? type : type.in;
  return nbtFields(type.of, type.id || idIn(node)).get(key) || (type.of === 'components' && nbtSchema('components').get('minecraft:' + key)) || null;
}
// Names seen in data of mods, so that they can be suggested the next time.
const NBT_SEEN = (() => { try { return new Map(Object.entries(JSON.parse(localStorage.getItem('nbt-seen') || '{}'))); } catch (e) { return new Map(); } })();
function learnData(n) {
  const id = idIn(n); if (id && !/^minecraft:/.test(id)) NBT_SEEN.set(id, [...new Set([...n.v.filter(([k, v]) => v.k !== 'x' && k.length < 60).map(([k, v]) => k + ':' + (v.k === 'x' ? 't' : v.k)), ...(NBT_SEEN.get(id) || [])])].slice(0, 60));
  if (n.k === 'c') n.v.forEach((e) => learnData(e[1])); else if (n.k === 'L') n.v.slice(0, 50).forEach(learnData);
}
const keepSeen = () => { while (NBT_SEEN.size > 150) NBT_SEEN.delete(NBT_SEEN.keys().next().value); try { localStorage.setItem('nbt-seen', JSON.stringify(Object.fromEntries(NBT_SEEN))); } catch (e) { /* optional */ } };
/** Names that can be added: [name, type, help]. Known ones first, then those seen elsewhere. */
function namesFor(type, node, siblings = []) {
  const have = new Set(node.v.map((e) => e[0])), out = []; if (type && type.map) return nbtValues(type.map).filter((x) => !have.has(x[0])).map(([id, name]) => [id, type.in, name]);
  if (type) for (const [k, x] of nbtFields(type.of, type.id || idIn(node))) if (!have.has(k)) { have.add(k); out.push([k, x, nbtHelp(k)]); }
  for (const e of NBT_SEEN.get((type && type.id) || idIn(node)) || []) { const i = e.lastIndexOf(':'), k = e.slice(0, i); if (!have.has(k)) { have.add(k); out.push([k, {k: e.slice(i + 1), what: ''}, t('nbt_seen')]); } }
  for (const s of siblings) if (s.k === 'c') for (const [k, v] of s.v) if (!have.has(k)) { have.add(k); out.push([k, {k: v.k === 'x' ? 't' : v.k, what: '', like: v}, t('nbt_sibling')]); } return out;
}
/** A new value of a type, already filled in so that it makes sense. */
function newData(type) {
  if (!type) return {k: 't', v: ''}; if (type.like) return copyNode(type.like); const k = type.k === 'b' ? 'y' : type.k, first = {trait: 'minecraft:max_health', item: 'minecraft:stone', entity: 'minecraft:zombie', effect: 'minecraft:speed', enchant: 'minecraft:unbreaking', block: 'minecraft:stone', dimension: 'minecraft:overworld'};
  if (k === 'c') { if (type.map || !type.of) return {k: 'c', v: []}; const need = {item: ['id', 'count', 'Count'], slotitem: ['Slot', 'id', 'count', 'Count'], modifier: ['type', 'id', 'uuid', 'name', 'amount', 'operation', 'slot'], effect: ['id', 'amplifier', 'duration'], oldenchant: ['id', 'lvl'], trade: ['buy', 'sell', 'maxUses', 'uses', 'rewardExp', 'xp', 'priceMultiplier'], potential: ['weight', 'data'], spawned: ['entity'], entity: ['id'], trim: ['material', 'pattern'], explosion: ['shape', 'colors'], pattern: ['pattern', 'color'], cell: ['slot', 'item'], food: ['nutrition', 'saturation'], book: ['title', 'author', 'pages'], attribute: ['id', 'base'], fireworks: ['flight_duration', 'explosions'], job: ['type', 'profession', 'level'], stew: ['id', 'duration'], enchantable: ['value'], cooldown: ['seconds'], range: ['min_inclusive', 'max_inclusive'], lootof: ['loot_table'], equippable: ['slot'], oldmodifier: ['AttributeName', 'Name', 'Amount', 'Operation', 'UUID']}[type.of] || [], f = nbtFields(type.of, type.id); return {k: 'c', v: need.filter((n) => f.has(n)).map((n) => [n, n === 'id' && type.of === 'modifier' ? {k: 't', v: 'mcadmin:' + Math.random().toString(36).slice(2, 8)} : newData(f.get(n))])}; }
  if (k === 'L') return {k: 'L', v: []}; if ('BIJ'.includes(k)) return {k, v: type.what === 'uuid' ? Array.from(crypto.getRandomValues(new Int32Array(4)), String) : type.what === 'rgb' ? ['16733525'] : []};
  if (k === 't') { if (type.what === 'text') return textNode('Text'); const l = type.what && !first[type.what] ? nbtValues(type.what) : []; return {k: 't', v: first[type.what] || (l[0] ? l[0][0] : '')}; }
  return {k, v: String(type.k === 'b' ? 1 : type.what === 'ticks' ? 600 : type.what === 'rgb' ? 0xff5555 : Math.max(type.min ?? 0, Math.min(type.max ?? 1, 1)))};
}
/* Texts of the game are JSON in a string, since 1.21.5 plain data. */
const plainTexts = () => { const s = srv(); return !!s && cmpVersion(s.mc || '0', '1.21.5') >= 0; };
function textNode(text, colour, bold, italic) {
  const extra = [...(colour ? [['color', colour]] : []), ...(bold ? [['bold', true]] : []), ...(italic !== undefined && italic !== null ? [['italic', !!italic]] : [])]; if (plainTexts()) return extra.length ? {k: 'c', v: [['text', {k: 't', v: text}], ...extra.map(([k, v]) => [k, typeof v === 'boolean' ? {k: 'y', v: v ? '1' : '0'} : {k: 't', v}])]} : {k: 't', v: text};
  return {k: 't', v: extra.length ? JSON.stringify({text, ...Object.fromEntries(extra)}) : JSON.stringify(text)};
}
function readText(n) {
  const of = (x) => { if (typeof x === 'string') return {text: x}; if (Array.isArray(x)) return {...of(x[0] || ''), text: x.map((y) => of(y).text).join('')}; if (!x || typeof x !== 'object') return {text: String(x ?? '')}; return {text: (x.text ?? x.translate ?? '') + (x.extra ? of(x.extra).text : ''), color: x.color, bold: x.bold, italic: x.italic}; };
  if (n.k === 't') { try { return of(JSON.parse(n.v)); } catch (e) { return {text: n.v}; } } const plain = (x) => (x.k === 'c' ? Object.fromEntries(x.v.map(([k, v]) => [k, plain(v)])) : x.k === 'L' ? x.v.map(plain) : x.k === 'y' ? x.v !== '0' : x.v); return of(plain(n));
}
const TEXT_COLOURS = {black: '#000000', dark_blue: '#0000aa', dark_green: '#00aa00', dark_aqua: '#00aaaa', dark_red: '#aa0000', dark_purple: '#aa00aa', gold: '#ffaa00', gray: '#aaaaaa', dark_gray: '#555555', blue: '#5555ff', green: '#55ff55', aqua: '#55ffff', red: '#ff5555', light_purple: '#ff55ff', yellow: '#ffff55', white: '#ffffff'};
async function askText(n) {
  const was = readText(n); let colour = was.color || ''; const picks = h('div', {class: 'swatches'}), draw_ = () => picks.replaceChildren(...['', ...Object.keys(TEXT_COLOURS)].map((c) => h('button', {type: 'button', class: 'swatch', style: {background: c ? TEXT_COLOURS[c] : 'transparent'}, title: c ? tidy(c) : t('nbt_no_colour'), 'aria-label': c ? tidy(c) : t('nbt_no_colour'), 'aria-pressed': String(c === colour), onclick: () => { colour = c; draw_(); }}, c ? null : '×'))); draw_();
  const box = (name, on) => h('label', {class: 'row nowrap'}, h('input', {type: 'checkbox', name, checked: on}), t('nbt_' + name)); const d = await ask({title: t('nbt_text_edit'), ok: t('ok'), fields: [h('label', {class: 'field'}, h('b', {}, t('text')), h('textarea', {name: 'text', rows: '3', maxlength: '8000'}, was.text)), h('div', {class: 'field'}, h('b', {}, t('nbt_colour')), picks), h('div', {class: 'row'}, box('bold', !!was.bold), box('italic', !!was.italic))]});
  return d ? textNode(d.text, colour, !!d.bold, d.italic ? true : was.italic === undefined ? null : false) : null;
}

/* ---- suggestions under a field ---- */
/** Lets a field suggest while somebody writes. `list` returns [value, name, picture]. */
function hinted(input, list, take, always) {
  let box = null, shown = [], at = -1; const close = () => { if (box) box.remove(); box = null; at = -1; };
  const mark = () => { [...box.children].forEach((b, i) => b.setAttribute('aria-selected', String(i === at))); if (box.children[at]) box.children[at].scrollIntoView({block: 'nearest'}); };
  const open = () => {
    const q = plainText(input.value.trim()), all = list(), whole = !q || !always && all.some((x) => x[0] === input.value.trim()); shown = (whole ? all : all.filter((x) => x[0].toLowerCase().includes(q) || plainText(x[1] || '').includes(q)).sort((a, b) => rank(b, q) - rank(a, q) || a[0].length - b[0].length)).slice(0, 80); if (!shown.length) { close(); return; }
    if (!box) { box = h('div', {class: 'hints', role: 'listbox'}); (input.closest('dialog') || document.body).append(box); } const r = input.getBoundingClientRect(), up = innerHeight - r.bottom < 230 && r.top > 240;
    box.replaceChildren(...shown.map((x, i) => h('button', {type: 'button', role: 'option', tabindex: '-1', onpointerdown: (e) => { e.preventDefault(); pick(i); }}, x[2] ? itemPicture(x[2], 22) : null, h('b', {}, x[0].replace(/^minecraft:/, '')), h('span', {class: 'soft grow'}, x[1] || '')))); Object.assign(box.style, {left: Math.max(4, Math.min(r.left, innerWidth - 384)) + 'px', width: Math.max(260, Math.min(380, r.width + 80)) + 'px', top: up ? 'auto' : r.bottom + 2 + 'px', bottom: up ? innerHeight - r.top + 2 + 'px' : 'auto'}); at = q && !whole ? 0 : shown.findIndex((x) => x[0] === input.value.trim()); mark();
  };
  const rank = (x, q) => { const k = x[0].toLowerCase().replace(/^minecraft:/, ''), n = plainText(x[1] || ''); return (k === q || n === q ? 4 : 0) + (k.startsWith(q) || n.startsWith(q) ? 2 : 0) + (x[0].startsWith('minecraft:') ? 0.5 : 0); };
  const pick = (i) => { const x = shown[i]; close(); if (x) take(x); };
  input.addEventListener('focus', open); input.addEventListener('click', () => { if (!box) open(); }); input.addEventListener('input', open); input.addEventListener('blur', () => setTimeout(close, 120));
  input.addEventListener('keydown', (e) => { if (!box) { if (e.key === 'ArrowDown') { e.preventDefault(); open(); } return; } if (e.key === 'ArrowDown' || e.key === 'ArrowUp') { e.preventDefault(); at = (at + (e.key === 'ArrowDown' ? 1 : -1) + shown.length) % shown.length; mark(); } else if ((e.key === 'Enter' || e.key === 'Tab') && at >= 0) { e.preventDefault(); e.stopPropagation(); pick(at); } else if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); close(); } });
  return input;
}

/* ---- the editor ---- */
/** `type` says what the root is. Returns the element with now(), changed() and problems(). */
function dataEditor({root, type, readonly, tell}) {
  let was = copyNode(root), now = copyNode(root), tab = 'tree', find = '', text = '', wrong = null; const undo = [], redo = [], open = new Set(['']), many = new Map(); learnData(root); keepSeen();
  const body = h('div', {class: 'nbt-body'}), node = h('div', {class: 'nbt stack tight'}), warn = [];
  const keep = () => { undo.push(copyNode(now)); if (undo.length > 100) undo.shift(); redo.length = 0; }, back = (a, b) => { if (!a.length) return; b.push(now); now = a.pop(); draw_(); };
  const say = () => { warn.length = 0; check(now, type, ''); if (tell) tell(); };
  /** Mistakes that the game would refuse or not understand. */
  const check = (n, ty, path) => {
    if (n.k in NBT_RANGE && !/^[-+]?\d+$/.test(n.v)) warn.push([path, t('nbt_w_number')]); else if (n.k in NBT_RANGE) { const v = BigInt(n.v.replace('+', '')), [a, b] = NBT_RANGE[n.k]; if (v < a || v > b) warn.push([path, t('nbt_w_range', String(a), String(b)), true]); else if (ty && (ty.min !== null && ty.min !== undefined && v < BigInt(ty.min) || ty.max !== null && ty.max !== undefined && v > BigInt(ty.max))) warn.push([path, t('nbt_w_usual', ty.min, ty.max ?? '')]); }
    if ('fd'.includes(n.k) && !Number.isFinite(+n.v)) warn.push([path, t('nbt_w_number'), !/^-?(NaN|Infinity)$/.test(n.v)]); if (n.k === 't' && ty && ['item', 'entity', 'effect', 'enchant', 'block'].includes(ty.what) && library() && library().vanilla && n.v && n.v[0] !== '#') { const id = n.v.includes(':') ? n.v : 'minecraft:' + n.v, l = nbtValues(ty.what); if (l.length > 50 && !l.some((x) => x[0] === id)) warn.push([path, t('nbt_w_unknown', n.v)]); }
    if (ty && n.k !== 'x' && ty.what !== 'text' && !sameKind(n, ty)) warn.push([path, t('nbt_w_type', typeOfNode({k: ty.k === 'b' ? 'y' : ty.k}))]);
    if (n.k === 'c') for (const [k, x] of n.v) check(x, typeInside(ty, n, k), path ? path + '.' + k : k); if (n.k === 'L') { n.v.forEach((x, i) => check(x, ty && ty.k === 'L' ? ty.in : null, `${path}[${i}]`)); if (n.v.some((x) => x.k !== n.v[0].k && x.k !== 'x' && n.v[0].k !== 'x')) warn.push([path, t('nbt_e_types'), true]); }
  };
  const sameKind = (n, ty) => { const k = ty.k === 'b' ? 'y' : ty.k; if (n.k === k || ['profile', 'item', 'unbreakable', 'blocktest', 'trim', 'modeldata'].includes(ty.of) || ty.k === 'L' && 'cIBJ'.includes(n.k) || 'ysil'.includes(n.k) && 'ysil'.includes(k)) return true; return ty.what === 'text' || k === 't' && n.k === 'L' || k === 'c' && ty.of === '' || 'fd'.includes(k) && 'fdysil'.includes(n.k); };

  /* one value */
  function control(n, ty, change, row) {
    const set = (v) => { keep(); n.v = v; change(); }, what = (ty && ty.what) || ''; if (readonly) return h('span', {class: 'nbt-value'}, 'cL'.includes(n.k) ? null : shortText(n), known(n, what));
    if (n.k === 'x') return h('span', {class: 'soft'}, t('nbt_left_out'));
    if (what === 'text' && (n.k === 't' || n.k === 'c')) { const x = readText(n); return h('span', {class: 'row nowrap tight'}, h('span', {class: 'nbt-says', style: {color: TEXT_COLOURS[x.color] || (/^#/.test(x.color || '') ? x.color : ''), fontWeight: x.bold ? '700' : '', fontStyle: x.italic ? 'italic' : ''}}, x.text || '""'), button(t('edit'), act(async () => { const m = await askText(n); if (!m) return; keep(); n.k = m.k; n.v = m.v; change(true); }), 'small')); }
    if ('cL'.includes(n.k)) return h('span', {class: 'soft'}, brief(n));
    if (n.k === 'y' && (ty && ty.k === 'b' || !ty && (n.v === '0' || n.v === '1'))) return h('span', {class: 'row nowrap tight'}, toggle(n.v !== '0', row, (v) => set(v ? '1' : '0')), ty ? null : h('input', {type: 'number', class: 'short', value: n.v, min: '-128', max: '127', 'aria-label': row, onchange: (e) => set(String(Math.trunc(+e.target.value) || 0))}));
    if (Array.isArray(n.v)) { const input = h('input', {type: 'text', class: 'grow', spellcheck: 'false', 'aria-label': row, value: n.v.join(', '), onchange: (e) => { const l = e.target.value.split(/[\s,]+/).filter(Boolean); if (l.every((x) => /^-?\d+$/.test(x))) set(l); else { toast(t('nbt_w_number'), true); e.target.value = n.v.join(', '); } }}); return h('span', {class: 'row nowrap tight grow'}, input, what === 'rgb' ? [n.v.map((c, i) => colourInput(c, (v) => { const l = [...n.v]; l[i] = v; set(l); change(true); })), button('+', () => { set([...n.v, '16777215']); change(true); }, 'small')] : null, known(n, what)); }
    if (n.k === 't') { const long = n.v.length > 60 || n.v.includes('\n'), input = long ? h('textarea', {rows: '2', spellcheck: 'false', 'aria-label': row, onchange: (e) => set(e.target.value)}, n.v) : h('input', {type: 'text', class: 'grow', spellcheck: 'false', 'aria-label': row, value: n.v, onchange: (e) => { if (e.target.value !== n.v) set(e.target.value); }}); if (!what || long) return input; const pic = ['item', 'block'].includes(what), name = h('span', {class: 'soft'}, nameOf(n.v, what)), face = h('span', {class: 'nbt-pic'}, pic && itemById(n.v) ? itemPicture(n.v, 22) : null); hinted(input, () => nbtValues(what).map((x) => (pic ? [...x, x[0]] : x)), (x) => { input.value = x[0]; set(x[0]); name.textContent = x[1]; if (pic) face.replaceChildren(itemPicture(x[0], 22)); }); return h('span', {class: 'row nowrap tight grow'}, pic ? face : null, input, name); }
    const whole = 'ysil'.includes(n.k); if (what === 'color16' || what === 'oldoperation') return choose(n.v, nbtValues(what), set, {'aria-label': row});
    const known_ = h('span', {class: 'soft'}, known(n, what)), input = h('input', {type: 'text', inputmode: 'decimal', class: 'nbt-number', 'aria-label': row, value: n.v, onchange: (e) => { const v = e.target.value.trim().replace(',', '.'); if (whole ? !/^[-+]?\d+$/.test(v) : !Number.isFinite(+v) || v === '') { toast(t('nbt_w_number'), true); e.target.value = n.v; return; } set(v); known_.replaceChildren(...[known(n, what)].flat().filter(Boolean)); }, onkeydown: (e) => { const d = {ArrowUp: 1, ArrowDown: -1}[e.key]; if (!d || !/^-?[\d.]+$/.test(n.v)) return; e.preventDefault(); const v = whole ? String(BigInt(n.v) + BigInt(d * (e.shiftKey ? 10 : 1))) : String(Math.round((+n.v + d * (e.shiftKey ? 1 : 0.1)) * 1000) / 1000); e.target.value = v; set(v); known_.replaceChildren(...[known(n, what)].flat().filter(Boolean)); }});
    return h('span', {class: 'row nowrap tight'}, what === 'rgb' ? colourInput(n.v, (v) => { input.value = v; set(v); }) : null, input, known_);
  }
  const colourInput = (v, set) => h('input', {type: 'color', 'aria-label': t('nbt_colour'), value: '#' + (Number(BigInt.asUintN(24, BigInt(/^-?\d+$/.test(v) ? v : 0)))).toString(16).padStart(6, '0'), onchange: (e) => set(String(parseInt(e.target.value.slice(1), 16)))});
  const nameOf = (id, what) => { const x = nbtValues(what).find((e) => e[0] === (id.includes(':') || NBT_BARE.includes(what) ? id : 'minecraft:' + id)); return x ? x[1] : ''; };
  const known = (n, what) => (what === 'ticks' && /^-?\d+$/.test(n.v) ? '= ' + num(Math.round(+n.v / 2) / 10) + ' s' : what === 'uuid' && n.v.length === 4 ? h('span', {class: 'soft hint'}, uuidText(n.v)) : null);
  const uuidText = (l) => l.map((x) => (Number(x) >>> 0).toString(16).padStart(8, '0')).join('').replace(/^(.{8})(.{4})(.{4})(.{4})(.{12})$/, '$1-$2-$3-$4-$5');
  const shortText = (n) => { const s = n.k === 't' ? n.v : Array.isArray(n.v) ? n.v.join(', ') : n.v; return s.length > 160 ? s.slice(0, 160) + '…' : s; };
  /** A few words about what is inside of a closed part. */
  const brief = (n) => { if (n.k === 'c') { const id = childOf(n, 'id') || childOf(n, 'type'), c = childOf(n, 'count') || childOf(n, 'Count'), s = childOf(n, 'Slot'); if (id && id.k === 't') return [s ? t('nbt_slot', s.v) : '', itemById(id.v) ? itemTitle(id.v) : tidy(id.v), c && Array.isArray(c.v) === false && c.v !== '1' ? '× ' + c.v : ''].filter(Boolean).join(' '); return n.v.length ? n.v.slice(0, 5).map((e) => e[0].replace(/^minecraft:/, '')).join(', ') + (n.v.length > 5 ? '…' : '') : t('nbt_nothing'); } return t('nbt_values', num(n.v.length)); };

  /* the tree */
  const hit = (key, n) => { const q = plainText(find.trim()); if (!q) return true; return plainText(String(key)).includes(q) || plainText(nbtHelp(key)).includes(q) || (Array.isArray(n.v) ? n.k === 'c' ? n.v.some((e) => hit(e[0], e[1])) : n.k === 'L' ? n.v.some((x) => hit('', x)) : false : plainText(n.v).includes(q)); };
  const wasAt = (path) => { let n = was; for (const p of path) { if (!n) return null; n = typeof p === 'number' ? (n.k === 'L' ? n.v[p] : null) : childOf(n, p); } return n; };
  function rows(n, ty, path, deep, out) {
    const list = n.k === 'c' ? n.v.map(([k, x]) => [k, x]) : n.v.map((x, i) => [i, x]), at = JSON.stringify(path), limit = many.get(at) || 200; let shown = 0;
    for (const [key, x] of list) {
      if (find && !hit(key, x)) continue; if (++shown > limit) { out.push(h('div', {class: 'nbt-row', style: {'--deep': deep}}, button(t('show_all', num(list.length)), () => { many.set(at, 1e9); draw_(); }, 'small'))); break; }
      const p = [...path, key], id = JSON.stringify(p), xt = typeInside(ty, n, key), box = 'cL'.includes(x.k) && !(xt && xt.what === 'text'), isOpen = box && (open.has(id) || !!find), old = wasAt(p), fresh = !old || dataText(old) !== dataText(x), label = String(key);
      const help = n.k === 'c' ? nbtHelp(key) || (ty && ty.map ? nameOf(label, ty.map) : '') : '', bad = warn.filter((w) => w[0] === pathText(p)); const row = h('div', {class: 'nbt-row' + (fresh ? ' fresh' : ''), style: {'--deep': deep}, oncontextmenu: contextMenu(() => rowItems(n, key, x, xt, ty, id))},
        h('button', {type: 'button', class: 'nbt-open' + (isOpen ? ' on' : ''), disabled: !box, 'aria-label': label, 'aria-expanded': box ? String(isOpen) : null, onclick: () => { if (open.has(id)) open.delete(id); else open.add(id); draw_(); }}, box ? icon('right') : null), h('span', {class: 'nbt-type t-' + x.k, title: typeOfNode(x)}, {c: '{}', L: '[]', B: 'B', I: 'I', J: 'L', t: '“”', y: 'b', s: 's', i: 'i', l: 'l', f: 'f', d: 'd', x: '…'}[x.k]),
        h('span', {class: 'nbt-key', onclick: () => { if (!box) return; if (open.has(id)) open.delete(id); else open.add(id); draw_(); }}, n.k === 'L' ? '#' + key : h('b', {}, label.replace(/^minecraft:/, '')), help ? h('span', {class: 'nbt-help'}, help) : null), h('span', {class: 'nbt-edit'}, control(x, xt, (all) => { say(); if (all) draw_(); else row.classList.add('fresh'); }, label), bad.map((w) => h('span', {class: 'nbt-warn', title: w[1]}, '⚠ ' + w[1]))), readonly ? null : more(() => rowItems(n, key, x, xt, ty, id)));
      out.push(row); if (isOpen) { rows(x, xt, p, deep + 1, out); if (!readonly && !find) out.push(adder(x, xt, deep + 1, n.k === 'L' ? n.v.filter((s) => s !== x) : [], id)); }
    }
    return out;
  }
  const pathText = (p) => p.reduce((s, x) => (typeof x === 'number' ? `${s}[${x}]` : s ? s + '.' + x : x), '');
  /** The line that adds into a compound or a list. */
  function adder(n, ty, deep, siblings, id) {
    const add = (key, type_) => { keep(); const v = newData(type_); if (n.k === 'c') n.v.push([key, v]); else { if (type_ && ty && ty.in && ['slotitem', 'cell'].includes(ty.in.of)) { const f = ty.in.of === 'cell' ? 'slot' : 'Slot', used = new Set(n.v.map((x) => (childOf(x, f) || {v: ''}).v)), c = childOf(v, f); if (c) for (let i = 0; ; i++) if (!used.has(String(i))) { c.v = String(i); break; } } n.v.push(v); key = n.v.length - 1; } if ('cL'.includes(v.k)) open.add(JSON.stringify([...JSON.parse(id || '[]'), key])); say(); draw_(); };
    if (n.k === 'L') return h('div', {class: 'nbt-row add', style: {'--deep': deep}}, button('+ ' + t('add'), act(async () => { const type_ = ty && ty.in ? ty.in : n.v.length ? {k: n.v[0].k, like: n.v.at(-1)} : null; if (type_) add(null, type_); else { const k = await askKind(); if (k) add(null, {k}); } }), 'small'), n.v.length && ty && ty.in && ty.in.k === 'c' ? button(t('nbt_same'), () => add(null, {k: 'c', like: n.v.at(-1)}), 'small') : null);
    const input = h('input', {type: 'text', class: 'nbt-add', placeholder: t(ty && ty.map ? 'nbt_add_' + (['enchant'].includes(ty.map) ? ty.map : 'name') : 'nbt_add_name'), 'aria-label': t('nbt_add_name'), spellcheck: 'false', autocomplete: 'off'}), all = () => namesFor(ty, n, siblings);
    const own = act(async () => { let key = input.value.trim(); if (!key) return; const x = all().find((e) => e[0] === key || e[0] === 'minecraft:' + key); if (x) { add(x[0], x[1]); return; } if (ty && (ty.map || ty.of === 'components') && !key.includes(':') && key !== 'levels') key = 'minecraft:' + key; if (childOf(n, key)) throw new ApiError(t('nbt_e_twice', key)); if (ty && ty.map) { add(key, ty.in); return; } const k = await askKind(key); if (k) add(key, {k}); });
    hinted(input, () => all().map(([k, x, help]) => [k, help || typeOfNode({k: x.k === 'b' ? 'y' : x.k})]), (x) => { const e = all().find((y) => y[0] === x[0]); add(e[0], e[1]); }, true); input.addEventListener('keydown', (e) => { if (e.key === 'Enter' && !e.defaultPrevented) { e.preventDefault(); own(); } }); return h('div', {class: 'nbt-row add', style: {'--deep': deep}}, input);
  }
  const KINDS = [['t', 'text'], ['i', 'int'], ['b', 'switch'], ['d', 'double'], ['f', 'float'], ['l', 'long'], ['s', 'short'], ['y', 'byte'], ['c', 'compound'], ['L', 'list'], ['I', 'ints'], ['J', 'longs'], ['B', 'bytes']];
  const askKind = async (key) => { const d = await ask({title: key ? t('nbt_kind_of', key) : t('nbt_kind'), help: t('nbt_kind_help'), ok: t('add'), fields: h('div', {class: 'nbt-kinds'}, KINDS.map(([k, n], i) => h('label', {class: 'row nowrap'}, h('input', {type: 'radio', name: 'k', value: k, checked: !i}), h('b', {}, n), h('span', {class: 'soft'}, t('nk_kind_' + n)))))}); return d && d.k; };
  /** The same value in another type, as well as it goes. */
  const turned = (n, k) => { const s = Array.isArray(n.v) ? dataText(n) : n.v; if (k === 't') return {k, v: s}; if (k === 'c') return {k, v: []}; if (k === 'L') return {k, v: 'BIJ'.includes(n.k) ? n.v.map((v) => ({k: {B: 'y', I: 'i', J: 'l'}[n.k], v})) : []}; if ('BIJ'.includes(k)) return {k, v: n.k === 'L' ? n.v.map((x) => x.v).filter((x) => /^-?\d+$/.test(x)) : []}; const v = parseFloat(s) || 0; return {k: k === 'b' ? 'y' : k, v: 'fd'.includes(k) ? String(v) : String(Math.trunc(v))}; };
  function rowItems(n, key, x, xt, ty, id) {
    const i = n.k === 'c' ? n.v.findIndex((e) => e[0] === key) : key, change = (fn) => () => { keep(); fn(); say(); draw_(); }, put = (m) => { if (n.k === 'c') n.v[i][1] = m; else n.v[i] = m; }, swap = (d) => change(() => { [n.v[i], n.v[i + d]] = [n.v[i + d], n.v[i]]; }), old = wasAt(JSON.parse(id));
    return [String(key), [t('nbt_as_text') + '…', async () => { const r = await askUntil({title: String(key), ok: t('ok'), wide: true, fields: h('textarea', {name: 'text', class: 'editor', rows: '14', spellcheck: 'false'}, dataText(x, true))}, async (d) => { try { return parseData(d.text); } catch (e) { throw new ApiError(e.message); } }); if (r) change(() => put(r[0]))(); }], [t('copy_text'), () => copyText(dataText(x))], [t('copy_path'), () => copyText(pathText(JSON.parse(id)))], null, n.k === 'L' ? [t('nbt_double'), change(() => n.v.splice(i + 1, 0, copyNode(x)))] : [t('rename') + '…', async () => { const r = await ask({title: t('rename'), ok: t('rename'), fields: h('label', {class: 'field'}, t('name'), h('input', {name: 'to', required: true, value: String(key)})), check: (d) => (d.to !== key && childOf(n, d.to) ? t('nbt_e_twice', d.to) : '')}); if (r) change(() => { n.v[i][0] = r.to; })(); }], n.k === 'L' && i > 0 ? [t('move_up'), swap(-1)] : false, n.k === 'L' && i < n.v.length - 1 ? [t('move_down'), swap(1)] : false, [t('nbt_other_kind') + '…', async () => { const k = await askKind(String(key)); if (k) change(() => put(turned(x, k)))(); }], old && dataText(old) !== dataText(x) ? [t('nbt_as_before'), change(() => put(copyNode(old)))] : false, null, [t('delete'), change(() => n.v.splice(i, 1)), 'bad']];
  }

  /* quick switches: everything that is only on or off */
  function switches() { if (readonly || !type || !['entity'].includes(type.of)) return null; const f = [...nbtFields(type.of, type.id || idIn(now))].filter(([k, x]) => x.k === 'b' && nbtHelp(k) && !['OnGround', 'FallFlying', 'LeftHanded', 'wasOnGround', 'HasVisualFire'].includes(k)); return h('div', {class: 'chips'}, f.map(([k]) => { const x = childOf(now, k), on = !!x && x.v !== '0'; return h('button', {type: 'button', class: 'chip', 'aria-pressed': String(on), title: k, onclick: () => { keep(); if (x) x.v = on ? '0' : '1'; else now.v.push([k, {k: 'y', v: '1'}]); say(); draw_(); }}, nbtHelp(k)); })); }

  /* the text */
  function textTab() {
    const area = h('textarea', {class: 'editor nbt-text', spellcheck: 'false', autocapitalize: 'none', wrap: 'off', readOnly: !!readonly, 'aria-label': t('nbt_tab_text')}), note = h('div', {class: 'note bad', hidden: true}), tips = h('div', {class: 'nbt-tips'}); area.value = text; let list = [], from = 0;
    const look = () => { try { const n = parseData(area.value); if (n.k !== 'c') throw new DataError(t('nbt_e_root'), 0); if (dataText(n) !== dataText(now)) { keep(); now = n; } wrong = null; note.hidden = true; say(); } catch (e) { if (!(e instanceof DataError)) throw e; const before = area.value.slice(0, e.at).split('\n'); wrong = t('nbt_line', before.length, before.at(-1).length + 1, e.message); note.replaceChildren(h('span', {class: 'grow'}, wrong), ' ', button(t('nbt_show'), () => { area.focus(); area.setSelectionRange(e.at, Math.min(area.value.length, e.at + 1)); area.scrollTop = Math.max(0, (before.length - 4) * 19); }, 'small')); note.hidden = false; if (tell) tell(); } };
    const suggest = () => { if (readonly) return; const c = placeInText(area.value, area.selectionStart, type); list = []; if (c) { from = c.from; const q = plainText(c.word); const all = c.key ? namesFor(c.type, c.node, []).map(([k, x, help]) => [k, dataKey(k) + ': ' + startOf(x), help]) : c.type && c.type.k === 'b' ? [['1b', '1b', t('on')], ['0b', '0b', t('off')]] : c.type && c.type.what && c.type.what !== 'text' ? nbtValues(c.type.what).map(([k, n]) => [k, c.type.k === 't' ? dataQuote(k) : k + NBT_ENDS[c.type.k], n]) : c.type ? [[startOf(c.type), startOf(c.type), typeOfNode({k: c.type.k === 'b' ? 'y' : c.type.k})]] : []; list = all.filter((x) => !q || x[0].toLowerCase().includes(q) || plainText(x[2] || '').includes(q)).sort((a, b) => b[0].replace('minecraft:', '').toLowerCase().startsWith(q) - a[0].replace('minecraft:', '').toLowerCase().startsWith(q)).slice(0, 40); } tips.replaceChildren(h('span', {class: 'soft'}, list.length ? t('nbt_tips') : t('nbt_no_tips')), ...list.map((x, i) => h('button', {type: 'button', class: 'chip', title: x[2] || '', onpointerdown: (e) => { e.preventDefault(); put(x); }}, x[0].replace(/^minecraft:/, ''), i === 0 ? h('kbd', {}, 'Tab') : null, x[2] && x[2] !== x[0] ? h('span', {class: 'soft'}, x[2].length > 30 ? x[2].slice(0, 30) + '…' : x[2]) : null))); };
    const startOf = (x) => { const n = newData(x); return dataText(n); };
    const put = (x) => { let to = area.selectionEnd; if (area.value[to] === '"' && x[1].startsWith('"')) to++; area.setRangeText(x[1], from, to, 'end'); area.focus(); look(); suggest(); };
    area.addEventListener('input', () => { text = area.value; look(); suggest(); }); area.addEventListener('keyup', (e) => { if (/^Arrow|Home|End/.test(e.key)) suggest(); }); area.addEventListener('click', suggest); area.addEventListener('keydown', (e) => { if (e.key !== 'Tab' || e.shiftKey || e.altKey || e.ctrlKey || readonly) return; e.preventDefault(); if (list.length) put(list[0]); else { area.setRangeText('  ', area.selectionStart, area.selectionEnd, 'end'); area.dispatchEvent(new Event('input')); } });
    setTimeout(() => { if (wrong) look(); suggest(); }); return h('div', {class: 'stack tight'}, area, note, tips);
  }
  function draw_() {
    const view = node.querySelector('.nbt-tree'), scroll = view ? view.scrollTop : 0, on = document.activeElement && document.activeElement.classList.contains('nbt-find');
    const search = h('input', {type: 'search', class: 'grow nbt-find', placeholder: t('nbt_find'), 'aria-label': t('nbt_find'), value: find, oninput: (e) => { find = e.target.value; const p = e.target.selectionStart; draw_(); const n = node.querySelector('.nbt-find'); n.focus(); n.setSelectionRange(p, p); }});
    const bar = h('div', {class: 'row nowrap'}, segment(tab, [['tree', t('nbt_tab_tree')], ['text', t('nbt_tab_text')]], (v) => { if (v === tab) return; if (tab === 'text' && wrong) { toast(wrong, true); return; } if (v === 'text') text = dataText(now, true); tab = v; draw_(); }), tab === 'tree' ? search : h('span', {class: 'grow'}), readonly ? null : [h('button', {type: 'button', class: 'icon', title: t('undo'), 'aria-label': t('undo'), disabled: !undo.length, onclick: () => { back(undo, redo); text = dataText(now, true); say(); draw_(); }}, icon('undo')), h('button', {type: 'button', class: 'icon', title: t('redo'), 'aria-label': t('redo'), disabled: !redo.length, onclick: () => { back(redo, undo); text = dataText(now, true); say(); draw_(); }}, icon('redo'))]);
    body.replaceChildren(...(tab === 'text' ? [textTab()] : [switches(), h('div', {class: 'nbt-tree'}, rows(now, type, [], 0, []), readonly || find ? null : adder(now, type, 0, [], '[]'))].filter(Boolean))); node.replaceChildren(bar, body); const v = node.querySelector('.nbt-tree'); if (v) v.scrollTop = scroll; if (on && tab === 'tree') node.querySelector('.nbt-find').focus();
  }
  if (root.v.length < 14) root.v.forEach(([k, x]) => { if ('cL'.includes(x.k) && x.v.length && x.v.length < 12) open.add(JSON.stringify([k])); }); say(); draw_();
  return {node, now: () => now, was: () => was, wrong: () => wrong || (warn.find((w) => w[2]) || ['', ''])[1], warnings: () => warn, changes: () => dataChanges(was, now), dirty: () => !!wrong || dataText(was) !== dataText(now), reset: (n) => { was = copyNode(n); now = copyNode(n); undo.length = redo.length = 0; wrong = null; text = dataText(now, true); learnData(n); say(); draw_(); }, put: (n) => { keep(); now = copyNode(n); text = dataText(now, true); say(); draw_(); }};
}
/** Where in a text somebody writes: a name or a value, and of which type. Works also with an unfinished text. */
function placeInText(s, to, type) {
  const stack = []; let i = 0, state = null, from = 0, key = ''; const top = () => stack.at(-1), inner = () => { const p = top(); if (!p) return type; return p.list ? (p.type && p.type.k === 'L' ? p.type.in : null) : typeInside(p.type, p.node, p.key); };
  while (i < to) {
    const c = s[i];
    if (c === '"' || c === "'") { const at = i++; while (i < s.length && s[i] !== c) i += s[i] === '\\' ? 2 : 1; if (i >= to) { state = {from: at, word: s.slice(at + 1, to)}; break; } const w = s.slice(at + 1, i++), p = top(); if (p && !p.list) { if (!p.key) key = w; else { const e = p.node.v.find((x) => x[0] === p.key); if (e) e[1] = {k: 't', v: w}; } } from = i; continue; }
    if (c === '{' || c === '[') { const x = {list: c === '[', type: inner(), node: {k: c === '[' ? 'L' : 'c', v: []}, key: ''}; const p = top(); if (p && !p.list && p.key) { const e = p.node.v.find((y) => y[0] === p.key); if (e) e[1] = x.node; } stack.push(x); i++; from = i; key = ''; continue; }
    if (c === '}' || c === ']') { stack.pop(); i++; from = i; key = ''; continue; }
    if (c === ':' && top() && !top().list && !top().key) { top().key = key || s.slice(from, i).trim(); top().node.v.push([top().key, {k: 't', v: ''}]); i++; from = i; key = ''; continue; }
    if (c === ',') { if (top()) top().key = ''; i++; from = i; key = ''; continue; }
    if (/\s/.test(c) && !s.slice(from, i).trim()) from = i + 1; i++;
  }
  if (!stack.length) return null; const p = top(); if (!state) { const w = s.slice(from, to); state = {from: from + (w.length - w.trimStart().length), word: w.trim()}; } if (!p.list && !p.key) { const rest = /^[^{}]*/.exec(s.slice(to)); for (const m of (rest ? rest[0] : '').matchAll(/"?([\w:]+)"?\s*:/g)) p.node.v.push([m[1], {k: 't', v: ''}]); const id = /"?\bid"?\s*:\s*"([^"]+)"/.exec(s.slice(to, to + 3000)); if (id && !childOf(p.node, 'id')) p.node.v.push(['id', {k: 't', v: id[1]}]); return {key: true, type: p.type, node: p.node, ...state}; }
  return {key: false, type: inner(), node: p.node, ...state};
}

/* ---- windows with the editor ---- */
/** `load` returns the text, `save` writes changes, without it the data can only be read. */
async function dataWindow({title, help, type, load, save, note}) {
  await loadLibrary().catch(() => {}); let before = null, warned = false; const read = async () => { const x = await load(); let n; try { n = parseData(x, true); } catch (e) { throw new ApiError(t('nbt_unread') + ' ' + e.message); } return n; };
  const state = h('div', {class: 'nbt-state soft', role: 'status'}), root = await read(), put = button(t('nbt_save'), act(async () => { const why = ed.wrong(); if (why) throw new ApiError(why); const l = ed.changes(), was = copyNode(ed.was()); if (!l.length) return; await save(l, ed.now()); before = was; toast(t('nbt_saved', num(l.length))); ed.reset(await read()); }), 'go'), again = button(t('nbt_read'), act(async () => { if (ed.dirty() && !await sure(t('nbt_throw'), t('nbt_throw_help'), t('nbt_read'))) return; ed.reset(await read()); }), ''), back = button(t('nbt_back'), () => { if (before) { ed.put(before); before = null; tell(); } }, '');
  const tell = () => { if (!ed) return; let l = []; const why = ed.wrong(); if (!why) try { l = ed.changes(); } catch (e) { state.textContent = e.message; put.disabled = true; return; } put.disabled = !!why || !l.length; back.hidden = !before; warned = false; state.replaceChildren(...(why ? [h('span', {class: 'nbt-warn'}, why)] : l.length ? [h('b', {}, t('nbt_changes', num(l.length))), ' ' + l.slice(0, 4).map((c) => c.path + (c.value === undefined ? ' ×' : '')).join(', ') + (l.length > 4 ? '…' : '')] : [t('nbt_no_change')])); };
  let ed = null; ed = dataEditor({root, type: type ? {k: 'c', ...type} : null, readonly: !save, tell}); tell(); if (!save) state.textContent = t('nbt_only_read');
  const box = h('div', {class: 'stack tight nbt-window'}, note ? h('div', {class: 'note'}, note) : null, ed.node, h('div', {class: 'row'}, h('div', {class: 'grow'}, state), again, save ? [back, put] : null));
  setTimeout(() => { const d = box.closest('dialog'); if (!d) return; d.addEventListener('cancel', (e) => { if (e.target === d && ed.dirty() && save && !warned) { e.preventDefault(); warned = true; toast(t('nbt_unsaved'), true); } }); d.addEventListener('keydown', (e) => { if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') { e.preventDefault(); if (document.activeElement) document.activeElement.blur(); setTimeout(() => put.click()); } }); });
  await ask({title, help, ok: t('close'), only: true, wide: true, huge: true, first: '.nbt-find', check: () => { if (save && ed.dirty() && !warned) { warned = true; return t('nbt_unsaved'); } return ''; }, fields: box}); hideCard();
}
const dataOf = (q) => async () => (await sapi('nbt?' + new URLSearchParams(q))).text;
/** Data of a block in the world, of a chest, a spawner, a machine of a mod. */
function openBlockData(x, h_, y, dim, id) {
  const q = {kind: 'block', dim, x, h: h_, y}; return dataWindow({title: `${itemTitle(id || 'minecraft:stone')} · ${x} ${h_} ${y}`, help: t('nbt_block_help'), type: {of: 'block', id: id || ''}, load: dataOf(q), save: (changes) => sapi('nbt', {...q, changes})});
}
const openCreatureData = (n) => dataWindow({title: n.name, help: t('nbt_entity_help'), type: {of: 'entity', id: kindOfCreature(n)}, load: dataOf({kind: 'entity', id: n.id}), save: (changes) => sapi('nbt', {kind: 'entity', id: n.id, changes})});
async function openPlayerData(name) {
  const d = await sapi('nbt?' + new URLSearchParams({kind: 'player', id: name})); if (d.file) { await openDataFile(d.file, name); return; }
  await dataWindow({title: name, help: t('nbt_player_help'), type: {of: 'player'}, load: dataOf({kind: 'player', id: name})});
}
const dataFileType = (p) => (/(playerdata|players\/data)\//.test(p) ? {of: 'player'} : /level\.dat/.test(p) ? {of: 'levelfile'} : null);
async function openDataFile(path, title) {
  let time = '', busy = ''; const load = async () => { const d = await sapi('nbt/file?path=' + encodeURIComponent(path)); time = d.time; busy = d.busy; return d.text; }, first = await load(); let text = first;
  await dataWindow({title: title || path.split('/').pop(), help: path, type: dataFileType(path), note: busy ? t('e_' + busy) : '', load: async () => { const x = text || await load(); text = ''; return x; }, save: busy ? null : async (l, now) => { const r = await sapi('nbt/file', {path, text: dataText(now), time}); time = r.time; }});
}
/** Special data of one thing. Returns the new text, or nothing when it was given up. */
async function editMore(id, more_) {
  await loadLibrary().catch(() => {}); let root; try { root = parseMore(more_); } catch (e) { throw new ApiError(t('nbt_unread') + ' ' + e.message); }
  const ed = dataEditor({root, type: {k: 'c', of: modernThings() ? 'components' : 'itemtag'}}), r = await ask({title: t('nbt_of', itemTitle(id)), help: t('nbt_item_help'), ok: t('ok'), wide: true, huge: true, first: '.nbt-add', check: () => ed.wrong(), fields: h('div', {class: 'nbt-window'}, ed.node)}); return r ? writeMore(ed.now()) : null;
}
