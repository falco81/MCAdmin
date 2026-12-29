'use strict';
/* ---- performance of the servers and of the machine ---- */
const STATUS_HOURS = [[1, 'hours_1'], [24, 'hours_24'], [168, 'days_7'], [2160, 'days_90']];
let statusTimer = null, historyAt = 0;

const fixed = (n, d) => new Intl.NumberFormat(locale(), {maximumFractionDigits: d}).format(n);
const percent = (n) => fixed(n, n < 10 ? 1 : 0) + ' %';
function size(n) {
  const units = ['B', 'kB', 'MB', 'GB', 'TB']; let i = 0;
  while (n >= 1000 && i < units.length - 1) { n /= 1024; i++; }
  return fixed(n, n < 10 && i ? 1 : 0) + ' ' + units[i];
}
const rate = (n) => size(n) + '/s';

/** The server whose charts are shown. */
const statusAt = () => (serverById(S.statusAt) ? S.statusAt : S.at);
async function loadHistory() {
  const hours = S.statusHours || 24, at = statusAt(), [all, one] = await Promise.all([api('status/history?hours=' + hours), at ? api(`status/history?hours=${hours}&server=${encodeURIComponent(at)}`) : null]);
  if (hours !== (S.statusHours || 24) || at !== statusAt()) return;
  S.statusHistory = all; S.gameHistory = one; historyAt = Date.now();
}
/** Loads the page and keeps it current while it is open. */
async function loadStatus() {
  clearTimeout(statusTimer);
  S.status = await api('status');
  if (!S.statusHistory || Date.now() - historyAt > 60000) await loadHistory();
  statusTimer = setTimeout(function again() {
    if (!S.me || S.view !== 'status') return;
    loadView().catch(() => { statusTimer = setTimeout(again, 10000); });
  }, 10000);
}

const niceTop = (v) => { const m = 10 ** Math.floor(Math.log10(v)); return [1, 2, 2.5, 4, 5, 10].map((x) => x * m).find((x) => x >= v * 0.999); };
/** Sizes are read best when the axis counts in whole binary units. */
const niceSize = (v) => { const u = 1024 ** Math.max(0, Math.floor(Math.log(v) / Math.log(1024))); return niceTop(v / u) * u; };

/** The width of one chart on the page, so that its texts keep their size. */
function chartWidth(most = 9) {
  const m = scroller(), css = getComputedStyle(m), room = m.clientWidth - parseFloat(css.paddingLeft) - parseFloat(css.paddingRight) - 2, columns = Math.max(1, Math.min(most, Math.floor((room + 20) / 440)));
  return Math.max(260, Math.round((room - 20 * (columns - 1)) / columns - 32));
}

/** Lines over time from zero. A gap means that nothing was measured. series: [[column, label]], limit: [value, label]. */
function timeChart({title, note, series, fmt, top, limit, sizes, most, from}) {
  const d = from || S.statusHistory, W = chartWidth(most), H = 200, L = 66, R = 12, T = 10, B = 24, hours = S.statusHours || 24;
  const lines = series.map(([c]) => d.values[c] || []), seen = lines.flat().filter((v) => v !== null);
  const head = h('div', {class: 'chart-head'}, h('h3', {}, title), note ? h('span', {class: 'soft hint'}, note) : null,
    series.length > 1 ? h('span', {class: 'legend'}, series.map(([, label], i) => h('span', {}, h('i', {class: 'key s' + (i + 1)}), label))) : null);
  if (seen.length < 2) return h('div', {class: 'tchart'}, head, h('div', {class: 'empty'}, t('status_no_data')));
  const max = top || (sizes ? niceSize : niceTop)(Math.max(...seen, limit ? limit[0] : 0) || 1);
  const t1 = Math.max(Date.now() / 1000, d.t[d.t.length - 1]), t0 = t1 - hours * 3600;
  const x = (v) => L + (W - L - R) * Math.max(0, (v - t0) / (t1 - t0)), y = (v) => T + (H - T - B) * (1 - Math.min(v, max) / max);
  const s = svg('svg', {viewBox: `0 0 ${W} ${H}`, role: 'img', tabindex: '0', 'aria-label': title});
  const text = (px, py, anchor, v) => { const e = svg('text', {x: px, y: py, 'text-anchor': anchor}); e.textContent = v; s.append(e); };
  for (let i = 0; i <= 4; i++) { const v = max * i / 4; s.append(svg('line', {class: 'grid', x1: L, x2: W - R, y1: y(v), y2: y(v)})); text(L - 8, y(v) + 4, 'end', fmt(v)); }
  const marks = W < 400 ? 3 : 5;
  for (let i = 0; i < marks; i++) { const v = (t0 + (t1 - t0) * i / (marks - 1)) * 1000; text(x(v / 1000), H - 5, i ? i === marks - 1 ? 'end' : 'middle' : 'start', hours > 24 ? new Date(v).toLocaleDateString(locale(), {day: 'numeric', month: 'numeric'}) : clock(v)); }
  lines.forEach((l, n) => {
    let path = '', last = null; const alone = [];
    l.forEach((v, i) => {
      if (v === null) { last = null; return; }
      const joined = last !== null && d.t[i] - d.t[last] <= d.step * 1.6, p = `${x(d.t[i]).toFixed(1)} ${y(v).toFixed(1)}`;
      const next = i + 1 < l.length && l[i + 1] !== null && d.t[i + 1] - d.t[i] <= d.step * 1.6;
      if (!joined && !next) alone.push([x(d.t[i]), y(v)]);
      path += (joined ? 'L' : 'M') + p; last = i;
    });
    s.append(svg('path', {class: 'line s' + (n + 1), d: path}), ...alone.map(([cx, cy]) => svg('circle', {class: 'point s' + (n + 1), cx, cy, r: 2})));
  });
  if (limit && limit[0] <= max) { s.append(svg('line', {class: 'limit', x1: L, x2: W - R, y1: y(limit[0]), y2: y(limit[0])})); text(W - R, y(limit[0]) + (y(limit[0]) < 26 ? 14 : -5), 'end', limit[1]); }
  const cross = svg('line', {class: 'cross', y1: T, y2: H - B, visibility: 'hidden'}); s.append(cross);
  const tip = h('div', {class: 'tip many', hidden: true}), box = h('div', {class: 'chart'}, s, tip);
  let at = -1;
  const show = (i) => {
    at = i; const c = s.getScreenCTM(), r = box.getBoundingClientRect(), px = x(d.t[i]);
    cross.setAttribute('x1', px); cross.setAttribute('x2', px); cross.setAttribute('visibility', 'visible');
    tip.replaceChildren(h('div', {class: 'when'}, when(d.t[i] * 1000)), ...series.map(([, label], n) => h('div', {}, h('i', {class: 'key s' + (n + 1)}), h('b', {}, lines[n][i] === null ? '–' : fmt(lines[n][i])), ' ', h('span', {}, series.length > 1 ? label : ''))));
    tip.hidden = false;
    tip.style.left = Math.max(tip.offsetWidth / 2, Math.min(r.width - tip.offsetWidth / 2, px * c.a + c.e - r.left)) + 'px'; tip.style.top = T * c.d + c.f - r.top + 'px';
  };
  const hide = () => { tip.hidden = true; cross.setAttribute('visibility', 'hidden'); };
  s.addEventListener('pointermove', (e) => {
    const m = s.getScreenCTM().inverse(), px = e.clientX * m.a + e.clientY * m.c + m.e;
    show(d.t.reduce((a, v, i) => (Math.abs(x(v) - px) < Math.abs(x(d.t[a]) - px) ? i : a), 0));
  });
  s.addEventListener('pointerleave', hide); s.addEventListener('blur', hide);
  s.addEventListener('keydown', (e) => { const n = {ArrowLeft: -1, ArrowRight: 1}[e.key]; if (!n) return; e.preventDefault(); show(Math.max(0, Math.min(d.t.length - 1, at < 0 ? d.t.length - 1 : at + n))); });
  return h('div', {class: 'tchart'}, head, box);
}

/** One current value. state: good, warn or bad with a word, so that colour is never the only sign. */
function tile(label, value, detail, state, part) {
  return h('div', {class: 'tile'}, h('div', {class: 'soft'}, label), h('div', {class: 'value'}, value),
    part === undefined ? null : h('div', {class: 'meter ' + (state ? state[0] : ''), 'aria-hidden': 'true'}, h('i', {style: {width: Math.max(0, Math.min(100, part)) + '%'}})),
    h('div', {class: 'hint'}, state ? h('b', {class: 'state ' + state[0]}, t(state[1])) : null, state && detail ? ' · ' : null, h('span', {class: 'soft'}, detail || '')));
}
const level = (v, warn, bad) => (v >= bad ? ['bad', 'level_bad'] : v >= warn ? ['warn', 'level_warn'] : ['good', 'level_good']);

function statusTiles(n) {
  const v = n.values, cores = Math.max(1, n.cores.length), disk = n.disks[0], has = (k) => v[k] !== undefined && v[k] !== null;
  return h('div', {class: 'tiles'},
    has('cpu') ? tile(t('st_cpu'), percent(v.cpu), t('st_load', fixed(n.load[0], 2), cores), level(v.cpu, 75, 92), v.cpu) : tile(t('st_cpu'), '–', t('status_measuring')),
    tile(t('st_mem'), percent(v.mem / n.memTotal * 100), t('st_used_of', size(v.mem), size(n.memTotal)), level(v.mem / n.memTotal * 100, 80, 92), v.mem / n.memTotal * 100),
    disk ? tile(t('st_disk'), percent(disk.used / disk.total * 100), t('st_free', size(disk.total - disk.used)), level(disk.used / disk.total * 100, 80, 92), disk.used / disk.total * 100) : null,
    tile(t('st_saves'), size(n.savesSize), t('st_saves_note')));
}
/** Every game at a glance; a click shows its charts. */
function gamesTable(n) {
  const none = () => h('span', {class: 'soft'}, '–'), val = (x, k, f) => (x && x.values[k] !== undefined && x.values[k] !== null ? f(x.values[k]) : none());
  return h('div', {class: 'table'}, h('table', {}, h('thead', {}, h('tr', {}, ['server', 'service_state', 'st_speed', 'st_game_cpu', 'st_game_mem', 'players', 'st_npcs', 'uptime'].map((k, i) => h('th', {class: i > 1 ? 'num' : null}, t(k))))),
    h('tbody', {}, S.servers.map((s) => { const x = n.servers.find((y) => y.id === s.id), sp = x && x.values.speed; return h('tr', {'data-pick': '1', class: s.id === statusAt() ? 'on' : null, onclick: () => showGame(s.id)}, h('td', {}, h('button', {type: 'button', class: 'link', 'data-focus': 'st' + s.id}, h('b', {}, s.name))), h('td', {}, lamp(s)),
      h('td', {class: 'num'}, val(x, 'speed', percent), sp != null ? h('div', {}, h('b', {class: 'hint state ' + (sp < 80 ? 'bad' : sp < 95 ? 'warn' : 'good')}, t(sp < 80 ? 'speed_bad' : sp < 95 ? 'speed_warn' : 'speed_good'))) : null), h('td', {class: 'num'}, val(x, 'game_cpu', percent)), h('td', {class: 'num'}, val(x, 'game_mem', size)), h('td', {class: 'num'}, val(x, 'players', num)), h('td', {class: 'num'}, val(x, 'npcs', num)), h('td', {class: 'num'}, x && x.since ? duration(Date.now() / 1000 - x.since) : none())); }))));
}
function showGame(id) { S.statusAt = id; drawView(); const v = $('view'); v.classList.add('stale'); loadHistory().then(drawView).catch(report).finally(() => v.classList.remove('stale')); }

function coreBars(n) {
  return h('div', {class: 'cores'}, n.cores.map((c, i) => h('div', {class: 'core'}, h('span', {class: 'soft'}, t('core', i + 1)), h('span', {class: 'bar-track', 'aria-hidden': 'true'}, h('i', {style: {width: c + '%'}})), h('span', {class: 'num'}, percent(c)))));
}

const FIGURES = [['cpu', 'st_cpu', percent], ['cpu_wait', 'st_wait', percent], ['cpu_steal', 'st_steal', percent], ['load1', 'st_load_name', (n) => fixed(n, 2)], ['mem', 'st_mem', size], ['swap', 'st_swap', size], ['disk', 'st_disk', size],
  ['disk_read', 'st_read', rate], ['disk_write', 'st_write', rate], ['net_in', 'st_in', rate], ['net_out', 'st_out', rate], ['app_cpu', 'st_app_cpu', percent], ['app_mem', 'st_app_mem', size], ['db_cpu', 'st_db_cpu', percent], ['db_mem', 'st_db_mem', size]];
const GAME_FIGURES = [['speed', 'st_speed', percent], ['game_cpu', 'st_game_cpu', percent], ['game_mem', 'st_game_mem', size], ['players', 'players', (n) => fixed(n, 1)], ['npcs', 'st_npcs', (n) => fixed(n, 0)], ['items', 'st_items', (n) => fixed(n, 0)]];
/** All figures of the period as a table, for those who cannot or do not want to read charts. */
function figureTable(figures, d, values) {
  return h('div', {class: 'table'}, h('table', {}, h('thead', {}, h('tr', {}, ['figure', 'fig_now', 'fig_avg', 'fig_min', 'fig_max'].map((k, i) => h('th', {class: i ? 'num' : null}, t(k))))),
    h('tbody', {}, figures.filter(([k]) => d.values[k]).map(([k, label, fmt]) => {
      const l = d.values[k].filter((x) => x !== null), low = (d.values[k + '_min'] || d.values[k]).filter((x) => x !== null), high = (d.values[k + '_max'] || d.values[k]).filter((x) => x !== null), now = values[k];
      const cell = (x) => h('td', {class: 'num'}, x === undefined || x === null ? '–' : fmt(x));
      return h('tr', {}, h('td', {}, t(label)), cell(now), cell(l.length ? total(l) / l.length : null), cell(low.length ? Math.min(...low) : null), cell(high.length ? Math.max(...high) : null));
    }))));
}

/** One file with all measurements, to be given to somebody who looks for the cause of a problem. */
async function exportStatus() {
  const d = await ask({title: t('st_export'), help: t('st_export_help'), ok: t('download'), fields: null});
  if (!d) return;
  toast(t('st_export_wait'));
  let r;
  try { r = await fetch('api/status/export'); } catch (e) { throw new ApiError(t('e_network')); }
  if (!r.ok) throw new ApiError(errorText(await r.json().catch(() => ({error: 'network'}))));
  let b;
  try { b = await r.blob(); } catch (e) { throw new ApiError(t('e_network')); }
  const url = URL.createObjectURL(b), name = /filename="([^"]+)"/.exec(r.headers.get('Content-Disposition') || '');
  h('a', {href: url, download: name ? name[1] : 'minecraft-performance.zip'}).click();
  setTimeout(() => URL.revokeObjectURL(url), 60000);
}

PAGES.status = () => {
  const n = S.status, d = S.statusHistory, g = S.gameHistory;
  if (!n || !d) return [header(t('status')), h('div', {class: 'empty'}, t(S.status === null && d ? 'status_measuring' : 'loading'))];
  const v = n.values, hours = S.statusHours || 24, since = (s) => duration(Date.now() / 1000 - s), avg = t('fig_avg'), peak = t('fig_max');
  const list = (l) => h('dl', {class: 'facts pad'}, l.filter(Boolean).map(([k, x]) => [h('dt', {}, t(k)), h('dd', {}, x)]));
  const box = (title, ...kids) => panel([title], kids);
  const pickHours = (value) => { S.statusHours = value; drawView(); const view = $('view'); view.classList.add('stale'); loadHistory().then(drawView).catch(report).finally(() => view.classList.remove('stale')); };
  const one = serverById(statusAt()), now = one && n.servers.find((x) => x.id === one.id);
  return [header(t('status'), button(t('st_export'), act(exportStatus), '', {'data-focus': 'export'})), h('div', {class: 'stack status'}, statusTiles(n),
    S.servers.length ? box(t('servers'), gamesTable(n)) : null,
    h('div', {class: 'row'}, h('span', {class: 'soft'}, t('period')), segment(hours, STATUS_HOURS.map(([x, k]) => [x, t(k)]), pickHours)),
    one && g ? box(one.name, h('div', {class: 'charts'},
      timeChart({from: g, title: t('st_speed'), note: t('st_speed_note'), series: [['speed', avg], ['speed_min', t('fig_min')]], fmt: percent, top: 120, limit: [100, t('st_full_speed')]}),
      timeChart({from: g, title: t('st_game_cpu'), note: t('st_core_note'), series: [['game_cpu', avg], ['game_cpu_max', peak]], fmt: percent, limit: [100, t('st_whole_core')]}),
      timeChart({from: g, title: t('st_game_mem'), series: [['game_mem', '']], fmt: size, sizes: true}),
      timeChart({from: g, title: t('players'), series: [['players', '']], fmt: (x) => fixed(x, 1)}),
      timeChart({from: g, title: t('st_npcs'), series: [['npcs', '']], fmt: (x) => fixed(x, 0)}),
      timeChart({from: g, title: t('st_items'), series: [['items', '']], fmt: (x) => fixed(x, 0)}))) : null,
    box(t('machine'), h('div', {class: 'charts'},
      timeChart({title: t('st_cpu'), series: [['cpu', avg], ['cpu_max', peak]], fmt: percent, top: 100}),
      timeChart({title: t('st_mem'), series: [['mem', '']], fmt: size, sizes: true, limit: [n.memTotal, t('st_installed', size(n.memTotal))]}),
      timeChart({title: t('st_load_name'), note: t('st_load_note'), series: [['load1', '']], fmt: (x) => fixed(x, 2), limit: n.cores.length ? [n.cores.length, t('st_cores', n.cores.length)] : null}),
      timeChart({title: t('st_net'), series: [['net_in', t('st_in_short')], ['net_out', t('st_out_short')]], fmt: rate, sizes: true}),
      timeChart({title: t('st_io'), series: [['disk_read', t('st_read_short')], ['disk_write', t('st_write_short')]], fmt: rate, sizes: true}),
      timeChart({title: t('st_disk'), series: [['disk', '']], fmt: size, sizes: true, limit: n.disks[0] ? [n.disks[0].total, t('st_capacity', size(n.disks[0].total))] : null}))),
    h('div', {class: 'split even'},
      box(t('st_cores_now'), n.cores.length ? coreBars(n) : h('div', {class: 'empty'}, t('status_measuring'))),
      box(t('st_machine'), list([['uptime', since(n.bootTime)], ['st_os', n.os], ['st_kernel', n.kernel], ['st_processor', `${n.processor}${n.cores.length ? ' × ' + n.cores.length : ''}`], ['st_load_name', n.load.map((x) => fixed(x, 2)).join(' · ')], n.swapTotal ? ['st_swap', t('st_used_of', size(v.swap), size(n.swapTotal))] : null, v.cpu_steal !== undefined ? ['st_steal', percent(v.cpu_steal)] : null, ['st_app_version', S.me.version]]),
        h('div', {class: 'sub'}, t('st_disks')), h('div', {class: 'cores'}, n.disks.map((x) => h('div', {class: 'core wide'}, h('code', {}, x.path), h('span', {class: 'bar-track', 'aria-hidden': 'true'}, h('i', {style: {width: x.used / x.total * 100 + '%'}})), h('span', {class: 'num'}, t('st_used_of', size(x.used), size(x.total)))))))),
    box(t('st_services'), h('div', {class: 'charts'},
      timeChart({title: t('st_cpu_services'), note: t('st_core_note'), series: [['app_cpu', 'MCAdmin'], ['db_cpu', 'MariaDB']], fmt: percent, most: 2}),
      timeChart({title: t('st_mem_services'), series: [['app_mem', 'MCAdmin'], ['db_mem', 'MariaDB']], fmt: size, sizes: true, most: 2})),
      list([['st_db_version', n.dbVersion], ['st_db_size', size(n.dbSize)]])),
    h('details', {class: 'sheet', open: !!S.figures}, h('summary', {class: 'title', 'data-focus': 'figures', onclick: (e) => { S.figures = !e.currentTarget.parentNode.open; }}, h('h2', {}, t('st_table'))), one && g ? [h('div', {class: 'sub'}, one.name), figureTable(GAME_FIGURES, g, now ? now.values : {}), h('div', {class: 'sub'}, t('machine'))] : null, figureTable(FIGURES, d, v)))];
};
