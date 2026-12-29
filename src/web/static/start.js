'use strict';
/* ---- start ---- */
async function start() {
  S.me = await api('me');
  LANG = S.me.lang; document.documentElement.lang = LANG;
  Object.assign(S, await api('servers'));
  let last = '';
  try { last = localStorage.getItem('server') || ''; } catch (e) { /* optional */ }
  S.at = serverById(last) ? last : S.servers.length ? S.servers[0].id : '';
  [S.view, S.at] = fromAddress() || ['servers', S.at];
  $('app').replaceChildren(); draw(); openSocket();
  loadUpdate().catch(() => {}); loadBackups().catch(() => {}); // marks in the menu
  loadView().catch(report);
}
window.addEventListener('popstate', () => { const to = S.me && fromAddress(); if (to && (to[0] !== (S.over ? 'live' : S.view) || to[1] !== S.at)) { S.over = false; go(...to); } });
(async () => {
  try { LANG = localStorage.getItem('lang') || (navigator.language.startsWith('cs') ? 'cs' : 'en'); } catch (e) { /* optional */ }
  document.documentElement.lang = LANG;
  try { await start(); } catch (e) { if (S.me) console.error(e); S.me = null; draw(); }
})();
