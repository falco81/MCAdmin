'use strict';
/* Keys and the mouse of the walk. Every administrator has own ones, the server remembers them, so they are the same
 * in every browser. Only what differs from the usual keys is kept. */

const DEEDS = [
  ['controls_move', [['forward', 'KeyW', 'ArrowUp'], ['back', 'KeyS', 'ArrowDown'], ['left', 'KeyA', 'ArrowLeft'], ['right', 'KeyD', 'ArrowRight'], ['jump', 'Space'], ['sneak', 'ShiftLeft', 'ShiftRight'], ['run', 'ControlLeft'], ['fly', 'KeyF']]],
  ['controls_hands', [['dig', 'Mouse0'], ['use', 'Mouse2'], ['pick', 'Mouse1'], ['things', 'KeyE'], ['next'], ['prev'], ...[1, 2, 3, 4, 5, 6, 7, 8, 9].map((n) => ['bar' + n, 'Digit' + n, 'Numpad' + n])]],
  ['controls_other', [['chat', 'KeyT', 'Enter'], ['far_less', 'BracketLeft'], ['far_more', 'BracketRight'], ['data', 'KeyI'], ['heat', 'KeyH'], ['cause', 'KeyC'], ['leave', 'KeyV']]]
];
const deedName = (d) => (/^bar\d$/.test(d) ? t('do_bar', d.slice(3)) : t('do_' + d));
const CONTROLS = {keys: {}, own: {}, speed: 100, flipX: false, flipY: false, flipWheel: false};

/** Own keys go first, a usual key stays only where nobody has taken it. */
function layKeys() {
  const taken = new Set(Object.values(CONTROLS.own).flat()); CONTROLS.keys = {};
  for (const [, list] of DEEDS) for (const [d, ...usual] of list) CONTROLS.keys[d] = CONTROLS.own[d] || usual.filter((c) => !taken.has(c));
}
function loadControls() {
  const c = S.me && S.me.controls || {}; CONTROLS.own = {};
  for (const [, list] of DEEDS) for (const [d] of list) { const l = c.keys && c.keys[d]; if (Array.isArray(l)) CONTROLS.own[d] = l.filter((x) => typeof x === 'string').slice(0, 2); }
  CONTROLS.speed = c.speed >= 10 && c.speed <= 400 ? c.speed : 100; for (const k of ['flipX', 'flipY', 'flipWheel']) CONTROLS[k] = c[k] === true;
  layKeys();
}
let controlsTimer = 0;
function keepControls() {
  const c = {keys: CONTROLS.own, speed: CONTROLS.speed, flipX: CONTROLS.flipX, flipY: CONTROLS.flipY, flipWheel: CONTROLS.flipWheel}; S.me.controls = c;
  clearTimeout(controlsTimer); controlsTimer = setTimeout(() => api('profile', {controls: c}).catch(report), 400);
}
const deedOf = (code) => Object.keys(CONTROLS.keys).find((d) => CONTROLS.keys[d].includes(code));

/** Letters are called as they are printed on this keyboard, where the browser knows it. */
let printed = null;
if (navigator.keyboard && navigator.keyboard.getLayoutMap) navigator.keyboard.getLayoutMap().then((m) => { printed = m; }).catch(() => {});
function keyName(code) {
  if (/^Mouse\d$/.test(code)) return +code[5] < 3 ? t('mouse_' + code[5]) : t('mouse_n', +code[5] + 1);
  const known = {Space: t('key_space'), ShiftLeft: 'Shift', ShiftRight: t('key_right', 'Shift'), ControlLeft: 'Ctrl', ControlRight: t('key_right', 'Ctrl'), ArrowUp: '↑', ArrowDown: '↓', ArrowLeft: '←', ArrowRight: '→'}[code]; if (known) return known;
  const digit = /^Digit(\d)$/.exec(code), pad = /^Numpad(.+)$/.exec(code); if (digit) return digit[1]; if (pad) return 'Num ' + pad[1];
  const own = printed && printed.get(code); if (own) return own.toUpperCase();
  return code.replace(/^Key/, '').replace('BracketLeft', '[').replace('BracketRight', ']');
}
const keysOf = (d) => CONTROLS.keys[d].map(keyName).join(', ') || '–', firstKey = (d) => (CONTROLS.keys[d].length ? keyName(CONTROLS.keys[d][0]) : '–');
/** The list of shortcuts, with the keys as they are now. */
function walkHelp() {
  loadControls(); const one = (d) => [keysOf(d), deedName(d)];
  return [...DEEDS.flatMap(([, list]) => list.map(([d]) => d).filter((d) => !/^bar[2-9]$/.test(d)).map((d) => (d === 'bar1' ? [`${firstKey('bar1')} … ${firstKey('bar9')}`, t('key_bar')] : one(d)))), ['Ctrl + Z, Ctrl + Y', t('key_undo')], ['Esc', t('key_free')], ['Alt + Q', t('pn_title')]];
}

/** The window with all the settings. Everything is valid and remembered at once. */
function controlsWindow() {
  loadControls(); const box = h('div', {class: 'controls'}); let stop = null;
  const draw = () => {
    const at = document.activeElement && box.contains(document.activeElement) ? document.activeElement.dataset.focus : ''; box.replaceChildren(...[
      h('div', {class: 'stack tight'}, h('div', {}, h('button', {type: 'button', class: 'btn', 'data-focus': 'learn', onclick: () => learn()}, t('key_learn'))), h('span', {class: 'soft hint'}, t('key_learn_help'))),
      h('h3', {}, t('controls_mouse')),
      h('div', {class: 'control'}, h('span', {}, t('mouse_speed')), h('span', {class: 'row nowrap'}, h('input', {type: 'range', min: '10', max: '400', step: '5', value: String(CONTROLS.speed), 'aria-label': t('mouse_speed'), 'data-focus': 'speed', oninput: (e) => { CONTROLS.speed = +e.target.value; e.target.nextSibling.textContent = CONTROLS.speed + ' %'; keepControls(); }}), h('b', {class: 'control-speed'}, CONTROLS.speed + ' %'))),
      ...[['flipY', 'mouse_flip_y'], ['flipX', 'mouse_flip_x'], ['flipWheel', 'mouse_flip_wheel']].map(([k, text]) => h('div', {class: 'control'}, h('span', {}, t(text)), toggle(CONTROLS[k], t(text), (on) => { CONTROLS[k] = on; keepControls(); }, k))),
      ...DEEDS.flatMap(([title, list]) => [h('h3', {}, t(title)), ...list.map(([d]) => row(d))]),
      h('div', {class: 'row'}, h('button', {type: 'button', class: 'btn small', 'data-focus': 'reset', onclick: () => { Object.assign(CONTROLS, {own: {}, speed: 100, flipX: false, flipY: false, flipWheel: false}); layKeys(); keepControls(); draw(); }}, t('controls_reset')))]);
    if (at) { const el = box.querySelector(`[data-focus="${at}"]`); if (el) el.focus({preventScroll: true}); }
  };
  const row = (d) => h('div', {class: 'control'}, h('span', {}, deedName(d)), h('span', {class: 'row nowrap'}, [0, 1].map((i) => {
    const code = CONTROLS.keys[d][i], what = `${deedName(d)}: ${code ? keyName(code) : t('key_none')}`;
    return h('span', {class: 'control-key'}, h('button', {type: 'button', class: 'btn small', 'aria-label': what, title: t('key_change'), 'data-focus': d + i, onclick: (e) => listen(e.currentTarget, d, i)}, code ? keyName(code) : '–'), h('button', {type: 'button', class: 'icon', disabled: !code, title: t('key_clear'), 'aria-label': `${t('key_clear')}: ${what}`, onclick: () => { CONTROLS.own[d] = CONTROLS.keys[d].filter((c) => c !== code); layKeys(); keepControls(); draw(); }}, '×'));
  })));
  const listen = (b, d, i, then) => {
    if (stop) stop(); b.textContent = t('key_press'); b.classList.add('go'); b.closest('.control').classList.add('asked'); b.scrollIntoView({block: 'center'}); b.focus(); let done = false, taken = false;
    const eat = (e) => { e.preventDefault(); e.stopImmediatePropagation(); }, all = {};
    const take = (code) => {
      done = taken = true; const was = deedOf(code), l = CONTROLS.keys[d].slice(); if (was) CONTROLS.own[was] = CONTROLS.keys[was].filter((c) => c !== code);
      if (was === d) l.splice(l.indexOf(code), 1); l[Math.min(i, l.length)] = code; CONTROLS.own[d] = l; layKeys(); keepControls(); if (was && was !== d) toast(t('key_moved', keyName(code), deedName(was)));
    };
    // The release of the same key or button still belongs to the choice and must not press anything.
    const finish = () => setTimeout(() => { if (stop === end) { end(); if (taken && then && box.isConnected) then(); } });
    all.keydown = (e) => { eat(e); if (done || e.repeat) return; if (e.code === 'Escape') { done = true; return; } if (!e.code || /^(Alt|Meta|OS|F\d|Tab$|ContextMenu$)/.test(e.code)) { toast(t('key_not_this'), true); return; } take(e.code); };
    all.keyup = (e) => { eat(e); if (done) finish(); };
    all.mousedown = (e) => { eat(e); if (!done) take('Mouse' + e.button); }; all.mouseup = (e) => { eat(e); if (done) finish(); }; all.click = all.auxclick = all.contextmenu = eat; all.pointerdown = (e) => e.stopImmediatePropagation(); all.blur = (e) => { if (e.target === window) end(); };
    const end = stop = () => { for (const n in all) window.removeEventListener(n, all[n], true); if (stop === end) stop = null; if (box.isConnected) draw(); };
    for (const n in all) window.addEventListener(n, all[n], true);
  };
  /** Asks for the first key of everything, the numbers of things in the hand are left alone. */
  const learn = () => {
    const all = DEEDS.flatMap(([, list]) => list.map(([d]) => d)).filter((d) => !/^bar\d$/.test(d) && !(['next', 'prev'].includes(d) && !CONTROLS.keys[d].length));
    const step = () => { const d = all.shift(); if (d) listen(box.querySelector(`[data-focus="${d}0"]`), d, 0, step); else { box.scrollIntoView({block: 'start'}); toast(t('saved')); } }; toast(t('key_learn_help')); step();
  };
  draw(); return ask({title: t('controls'), help: t('controls_help'), ok: t('close'), only: true, wide: true, fields: box, first: '[data-focus=speed]'}).then(() => { if (stop) stop(); });
}
