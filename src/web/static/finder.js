'use strict';
/* Looking for things in chests: a field that offers items with pictures while you write, and a list of what was found. */

/** What is being looked for: {of, id or text, name, list, people, at}. Both the live view and the map mark it. */
const FOUND = {now: null, timer: 0};
const found = () => (FOUND.now && FOUND.now.of === S.at ? FOUND.now : null);
const isFound = (o) => { const f = found(); return !!(o && f && f.id && f.id === o.id); };

/** A field for an item. `pick` gets {id, name}, or {text} for words that are no item when `words` is set. */
function itemSearch({pick, clear, words, value = '', label = t('find_thing')}) {
  let shown = [], at = -1, open = false; const own = 'f' + Math.random().toString(36).slice(2, 8);
  const list = h('ul', {class: 'hints', role: 'listbox', id: own}), side = h('div', {class: 'hint-card'}), drop = h('div', {class: 'hint-drop', hidden: true}, list, side);
  const input = h('input', {type: 'search', value, placeholder: t(words ? 'find_words' : 'find_name'), 'aria-label': label, autocomplete: 'off', spellcheck: 'false', role: 'combobox', 'aria-expanded': 'false', 'aria-controls': own, 'aria-autocomplete': 'list'});
  const wrap = h('div', {class: 'finder-field'}, icon('search'), input, drop);
  const show = (on) => { open = on; drop.hidden = !on; input.setAttribute('aria-expanded', String(on)); };
  const mark = (n, scroll) => {
    at = n; [...list.children].forEach((e, i) => { if (e.id) e.setAttribute('aria-selected', String(i === n)); });
    const i = shown[n]; if (i) input.setAttribute('aria-activedescendant', own + n); else input.removeAttribute('aria-activedescendant');
    side.replaceChildren(...(i ? [h('div', {class: 'hint-pic'}, itemPicture(i.id, 72)), itemCard({id: i.id, n: 1})] : []));
    if (scroll && list.children[n]) list.children[n].scrollIntoView({block: 'nearest'});
  };
  const take = (i) => { show(false); input.value = i.n; remember(i.id); pick({id: i.id, name: i.n}); };
  const lit = (name, q) => { // the words that matched stand out
    const plain = plainText(name); if (plain.length !== name.length) return [name]; const on = new Uint8Array(name.length);
    for (const w of q) for (let k = plain.indexOf(w); k >= 0; k = plain.indexOf(w, k + 1)) on.fill(1, k, k + w.length);
    const out = []; for (let a = 0; a < name.length;) { let b = a; while (b < name.length && on[b] === on[a]) b++; out.push(on[a] ? h('mark', {}, name.slice(a, b)) : name.slice(a, b)); a = b; } return out;
  };
  const fill = async () => {
    const l = await loadLibrary(), text = plainText(input.value.trim()), q = text.split(/\s+/).filter(Boolean);
    if (document.activeElement !== input) return;
    if (!q.length) shown = recent().map((id) => l.byId.get(id)).filter(Boolean).slice(0, 12);
    else shown = l.items.filter((i) => q.every((w) => i.find.includes(w))).map((i) => { const n = plainText(i.n); return [n === text || i.id === text ? 0 : n.startsWith(text) ? 1 : n.split(' ').some((w) => w.startsWith(q[0])) ? 2 : 3, i.n.length, i]; }).sort((a, b) => a[0] - b[0] || a[1] - b[1] || a[2].id.localeCompare(b[2].id)).slice(0, 50).map((x) => x[2]);
    list.replaceChildren(...(shown.length ? shown.map((i, n) => h('li', {role: 'option', id: own + n, 'aria-selected': 'false', onpointerdown: (e) => { e.preventDefault(); take(i); }, onpointermove: () => { if (at !== n) mark(n); }}, itemPicture(i.id, 30), h('span', {}, lit(i.n, q)), h('small', {}, i.id)))
      : [h('li', {class: 'empty'}, t(!q.length ? 'find_start' : words ? 'find_by_words' : 'none_items'))]));
    mark(q.length && shown.length ? 0 : -1); list.scrollTop = 0; show(true);
  };
  input.addEventListener('input', () => { if (!input.value.trim() && clear) clear(); fill().catch(report); });
  input.addEventListener('focus', () => { fill().catch(report); }); input.addEventListener('click', () => { if (!open) fill().catch(report); });
  input.addEventListener('blur', () => show(false));
  input.addEventListener('keydown', (e) => {
    if ((e.key === 'ArrowDown' || e.key === 'ArrowUp') && shown.length) { e.preventDefault(); if (!open) show(true); else mark((at + (e.key === 'ArrowDown' ? 1 : at < 0 ? 0 : -1) + shown.length) % shown.length, true); } else if (e.key === 'Enter') {
      e.preventDefault(); const text = input.value.trim(); if (open && shown[at]) take(shown[at]); else if (words && text) { show(false); pick({text, name: text}); }
    } else if (e.key === 'Escape' && open) { e.preventDefault(); e.stopPropagation(); show(false); }
  });
  wrap.input = input;
  /** The search was started or ended somewhere else. */
  wrap.say = (text) => { if (document.activeElement !== input) input.value = text; };
  return wrap;
}

/* ---- the search itself ---- */
async function askFound(f) {
  const d = await api(`server/${f.of}/world/find?${f.id ? 'id=' + encodeURIComponent(f.id) : 'text=' + encodeURIComponent(f.text)}`), chosen = f.list && f.list[f.at];
  if (!f.from) f.from = L.of === f.of && L.z ? [L.x, L.y, L.dim] : (() => { const g = game(); return g ? [g.spawnX, g.spawnY, OVERWORLD] : [0, 0, OVERWORLD]; })();
  f.list = d.chests.map((c) => ({...c, far: Math.hypot(c.x - f.from[0], c.y - f.from[1]) + (c.dim === f.from[2] ? 0 : 1e9)})).sort((a, b) => a.far - b.far); f.people = d.players;
  f.at = chosen ? f.list.findIndex((c) => c.x === chosen.x && c.y === chosen.y && c.h === chosen.h && c.dim === chosen.dim) : -1; f.time = Date.now();
}
/** Looks for something and marks it. Nothing given ends the search. */
async function seek(q) {
  clearTimeout(FOUND.timer);
  if (!q) { FOUND.now = null; tellFound(); return; }
  const f = FOUND.now = {of: S.at, at: -1, ...q}; tellFound(); await askFound(f); if (FOUND.now !== f) return; tellFound(); seekAgain(f);
}
/** Chests change as people play. */
function seekAgain(f) {
  clearTimeout(FOUND.timer); FOUND.timer = setTimeout(async () => {
    if (FOUND.now !== f) return;
    if (!document.hidden && f.of === S.at && game() && (S.over || ['live', 'map'].includes(S.view))) { try { const was = JSON.stringify([f.list, f.people]); await askFound(f); if (FOUND.now === f && JSON.stringify([f.list, f.people]) !== was) tellFound(); } catch (e) { /* tried again */ } }
    seekAgain(f);
  }, 15000);
}
function tellFound() { if (L.page) L.page.found(); if (M.page) M.page.found(); }
/** Goes to one of the found chests. */
function visit(n) { const f = found(); if (!f || !f.list || !f.list.length) return; f.at = (n + f.list.length) % f.list.length; const c = f.list[f.at]; if (S.view === 'map' && !S.over) showOnMap(c.x, c.y, c.dim); else watchAt(c.x + 0.5, c.y + 0.5, '', c.dim, c.h); tellFound(); }
/** The field for looking on top of the live game. */
function openFinder() { L.finder = true; if (S.view !== 'live' && (!S.over || panelCovers())) go('live'); if (L.page) { L.page.finder(true); } }
/** Numbers and the list of what was found. */
function foundList() {
  const f = found(); if (!f) return [h('p', {class: 'soft pad'}, t('find_help'))];
  if (!f.list) return [h('p', {class: 'soft pad'}, t('loading'))];
  const far = (c) => (c.dim !== (L.of === f.of && L.z ? L.dim : f.from[2]) ? dimName(c.dim) : t('tiles_far', num(Math.round(L.of === f.of && L.z ? Math.hypot(c.x - L.x, c.y - L.y) : c.far))));
  return [
    h('div', {class: 'found-sum'}, f.id ? itemPicture(f.id, 30) : icon('box'), h('div', {class: 'grow'}, h('b', {}, f.name), h('div', {class: 'soft'}, t(f.id ? 'found_chests' : 'found_named', num(f.list.length), num(total(f.list.map((c) => c.n)))))),
      f.list.length ? [h('button', {type: 'button', class: 'icon', title: t('previous'), 'aria-label': t('previous'), onclick: () => visit(f.at < 0 ? -1 : f.at - 1)}, icon('left')), h('span', {class: 'soft nowrap'}, `${f.at < 0 ? '–' : f.at + 1} / ${num(f.list.length)}`), h('button', {type: 'button', class: 'icon', title: t('next'), 'aria-label': t('next'), onclick: () => visit(f.at + 1)}, icon('right'))] : null),
    h('div', {class: 'found-list'}, f.people.length ? h('ul', {class: 'rows'}, f.people.map((p) => { const on = here().find((x) => x.id === p.id && x.name === p.name); return h('li', {}, icon('players'), h('button', {type: 'button', class: 'plain who', disabled: !on, onclick: () => watchAt(on.x, on.y, on.name, on.dim, on.h)}, h('b', {}, p.name), h('span', {class: 'soft'}, t('carries'))), h('b', {}, num(p.n)), on ? h('button', {type: 'button', class: 'icon', title: t('inventory'), 'aria-label': t('inventory'), onclick: act(() => players.inventory(on))}, icon('box')) : null); })) : null,
      f.list.length ? h('ul', {class: 'rows'}, f.list.slice(0, 200).map((c, n) => h('li', {class: n === f.at ? 'on' : null}, h('button', {type: 'button', class: 'plain who', onclick: () => visit(n)}, h('b', {}, c.name || t('chest')), h('span', {class: 'soft'}, `${c.x} ${c.h} ${c.y} · ${far(c)}`)), c.n ? h('b', {}, num(c.n)) : null, h('button', {type: 'button', class: 'icon', title: t('open_chest'), 'aria-label': t('open_chest'), onclick: act(() => openChest(c.x, c.h, c.y, c.dim))}, icon('box'))))) : f.people.length ? null : h('div', {class: 'empty'}, t('found_none')))];
}
