'use strict';
/* A worker that unpacks chunks. They come as they lie on the disk of the server, so all the work is done here,
 * in the computer of the administrator. */

const text = new TextDecoder();
async function unpack(kind, b) {
  if (kind === 3) return b;
  return new Uint8Array(await new Response(new Blob([b]).stream().pipeThrough(new DecompressionStream(kind === 1 ? 'gzip' : 'deflate'))).arrayBuffer());
}
/** Reads NBT. Long arrays stay as pieces of memory, everything else becomes plain values. */
function nbt(b) {
  const v = new DataView(b.buffer, b.byteOffset, b.byteLength); let at = 0;
  const str = () => { const n = v.getUint16(at); at += 2; const s = text.decode(b.subarray(at, at + n)); at += n; return s; };
  const read = (type) => {
    switch (type) {
      case 1: return v.getInt8(at++);
      case 2: at += 2; return v.getInt16(at - 2);
      case 3: at += 4; return v.getInt32(at - 4);
      case 4: at += 8; return Number(v.getBigInt64(at - 8));
      case 5: at += 4; return v.getFloat32(at - 4);
      case 6: at += 8; return v.getFloat64(at - 8);
      case 7: { const n = v.getInt32(at); at += 4 + n; return b.subarray(at - n, at); }
      case 8: return str();
      case 9: { const t = b[at++], n = v.getInt32(at); at += 4; const l = []; for (let i = 0; i < n; i++) l.push(read(t)); return l; }
      case 10: { const o = {}; for (;;) { const t = b[at++]; if (!t) return o; const k = str(); o[k] = read(t); } }
      case 11: { const n = v.getInt32(at); at += 4 + 4 * n; return {ints: n, at: at - 4 * n}; }
      case 12: { const n = v.getInt32(at); at += 4 + 8 * n; return {longs: n, at: at - 8 * n}; }
    }
    throw new Error('unknown tag ' + type);
  };
  const t = b[at++]; str(); return [read(t), v];
}
/** Places in the palette for all 4096 blocks. Values cross the borders of longs only before 1.16. */
function places(longs, v, size) {
  const out = new Uint16Array(4096), n = longs.longs, bits = Math.max(4, Math.ceil(Math.log2(size))), per = Math.floor(64 / bits), loose = n === Math.ceil(4096 / per), mask = 2 ** bits - 1;
  if (loose) {
    let i = 0;
    for (let l = 0; l < n && i < 4096; l++) {
      const hi = v.getUint32(longs.at + l * 8), lo = v.getUint32(longs.at + l * 8 + 4);
      for (let p = 0, s = 0; p < per && i < 4096; p++, s += bits) out[i++] = (s >= 32 ? hi >>> (s - 32) : s + bits <= 32 ? lo >>> s : (lo >>> s) | (hi << (32 - s))) & mask;
    }
    return out;
  }
  const word = (i) => (i >= n * 2 ? 0 : v.getUint32(longs.at + (i & 1 ? i - 1 : i + 1) * 4)); // 32 bits, the lower ones first
  for (let i = 0; i < 4096; i++) { const s = i * bits, w = s >> 5, r = s & 31; let x = word(w) >>> r; if (r + bits > 32) x |= word(w + 1) << (32 - r); out[i] = x & mask; }
  return out;
}
const stateOf = (p) => { const l = p.Properties ? Object.keys(p.Properties).sort().map((k) => k + '=' + p.Properties[k]) : []; return p.Name + (l.length ? '[' + l.join(',') + ']' : ''); };
function sections(root, v) {
  const c = root.Level || root, out = [];
  for (const s of c.sections || c.Sections || []) {
    const pal = s.block_states ? s.block_states.palette : s.Palette, data = s.block_states ? s.block_states.data : s.BlockStates;
    if (!pal || !pal.length) continue;
    const names = pal.map(stateOf), one = names.length === 1 || !data; if (one && /^minecraft:(cave_|void_)?air$/.test(names[0]) && !s.SkyLight) continue;
    out.push({y: s.Y, names, at: one ? null : places(data, v, names.length), sky: s.SkyLight && s.SkyLight.length === 2048 ? s.SkyLight.slice() : null, lamp: s.BlockLight && s.BlockLight.length === 2048 ? s.BlockLight.slice() : null});
  }
  return out;
}
onmessage = async (e) => {
  const {id, kind, data} = e.data;
  try {
    const [root, v] = nbt(await unpack(kind, new Uint8Array(data))), c = root.Level || root, list = sections(root, v), move = [];
    for (const s of list) for (const a of [s.at, s.sky, s.lamp]) if (a) move.push(a.buffer);
    const boxes = (c.block_entities || c.TileEntities || []).map((b) => [b.x, b.y, b.z, b.id || '']);
    postMessage({id, list, boxes, old: !list.length && !!(c.Sections || []).some((s) => s.Blocks)}, move);
  } catch (x) { postMessage({id, error: String(x)}); }
};
