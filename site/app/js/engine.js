// BUSCAR — motor de búsqueda (sin dependencias, también se usa en las pruebas con Node).
//
// Una entrada del índice es un objeto { src, dir, name, size, mtime, isDir }:
//   src   id del origen
//   dir   carpeta contenedora, con "/" como separador (ej. "Proyectos/Planos")
//   mtime milisegundos desde 1970
// Para buscar rápido se le añade `lower` (nombre en minúsculas) y `ext`.

export const CAD_EXTENSIONS = ["ipt", "iam", "drw", "dwg", "dgn", "sldprt", "sldasm", "slddrw", "ipj"];

export const FILTERS = [
  { id: "all", name: "Todo", query: "" },
  { id: "audio", name: "Audio", query: "ext:aac;ac3;aif;aifc;aiff;au;cda;dts;fla;flac;it;m1a;m2a;m3u;m4a;mid;midi;mka;mod;mp2;mp3;mpa;ogg;opus;ra;rmi;spc;snd;umx;voc;wav;wma;xm" },
  { id: "compressed", name: "Comprimido", query: "ext:7z;ace;arj;bz2;cab;gz;gzip;jar;r00;r01;r02;rar;tar;tgz;txz;xz;z;zip;zst" },
  { id: "document", name: "Documento", query: "ext:c;chm;cpp;csv;cxx;doc;docm;docx;dot;dotm;dotx;h;hpp;htm;html;hxx;ini;java;js;json;lua;md;mht;mhtml;odp;ods;odt;pdf;potx;potm;ppam;ppsm;ppsx;pps;ppt;pptm;pptx;py;rtf;sldm;sldx;thmx;txt;vsd;vsdx;wpd;wps;wri;xlam;xls;xlsb;xlsm;xlsx;xltm;xltx;xml;yaml;yml" },
  { id: "executable", name: "Ejecutable", query: "ext:app;bat;cmd;com;exe;msi;msix;ps1;sh;appimage;run;bin;command" },
  { id: "folder", name: "Carpeta", query: "folder:" },
  { id: "picture", name: "Imagen", query: "ext:ani;bmp;gif;ico;jpe;jpeg;jpg;pcx;png;psd;tga;tif;tiff;webp;wmf;svg;heic;raw;cr2;nef" },
  { id: "video", name: "Vídeo", query: "ext:3g2;3gp;3gp2;3gpp;amr;amv;asf;avi;bdmv;bik;d2v;divx;drc;dsa;dsm;dss;dsv;evo;f4v;flc;fli;flic;flv;hdmov;ifo;ivf;m1v;m2p;m2t;m2ts;m2v;m4b;m4p;m4v;mkv;mp2v;mp4;mp4v;mpe;mpeg;mpg;mpls;mpv2;mpv4;mov;mts;ogm;ogv;pss;pva;qt;ram;ratdvd;rm;rmm;rmvb;roq;rpm;smil;smk;swf;tp;tpr;ts;vob;vp6;webm;wm;wmp;wmv" },
  { id: "cad", name: "CAD", query: "ext:" + CAD_EXTENSIONS.join(";") },
];

export const filterQuery = (id) => (FILTERS.find((f) => f.id === id) || {}).query || "";

/** Prepara una entrada para la búsqueda (campos derivados). */
export function prepare(e) {
  e.lower = e.name.toLowerCase();
  if (e.isDir) e.ext = "";
  else {
    const i = e.name.lastIndexOf(".");
    e.ext = i > 0 && i < e.name.length - 1 ? e.lower.slice(i + 1) : "";
  }
  return e;
}

export const fullPath = (e) => (e.dir ? e.dir + "/" + e.name : e.name);

// ---------- análisis de la consulta ----------

function tokenize(q) {
  const out = [];
  let cur = "", inQ = false;
  for (const ch of q) {
    if (ch === '"') { inQ = !inQ; cur += ch; }
    else if (/\s/.test(ch) && !inQ) { if (cur) out.push(cur); cur = ""; }
    else cur += ch;
  }
  if (cur) out.push(cur);
  return out;
}

function splitOr(tk) {
  const out = [];
  let cur = "", inQ = false;
  for (const ch of tk) {
    if (ch === '"') { inQ = !inQ; continue; }
    if (ch === "|" && !inQ) { out.push(cur); cur = ""; continue; }
    cur += ch;
  }
  out.push(cur);
  return out;
}

const escapeRe = (s) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
const slash = (s) => s.replace(/\\/g, "/");

function wildcard(s, flags) {
  let p = "^";
  for (const ch of s) p += ch === "*" ? ".*" : ch === "?" ? "." : escapeRe(ch);
  return new RegExp(p + "$", flags);
}

/** Interpreta "10mb", "1,5 GB", "300" (bytes). */
export function parseSize(s) {
  s = s.trim().toLowerCase();
  const named = { empty: 0, tiny: 10 << 10, small: 100 << 10, medium: 1 << 20, large: 16 << 20, huge: 128 << 20 };
  if (s in named) return named[s];
  const m = /^([\d.,]+)\s*(b|k|kb|m|mb|g|gb|t|tb)?$/.exec(s);
  if (!m) throw new Error(`Tamaño no válido: "${s}"`);
  const mult = { b: 1, k: 1024, kb: 1024, m: 1024 ** 2, mb: 1024 ** 2, g: 1024 ** 3, gb: 1024 ** 3, t: 1024 ** 4, tb: 1024 ** 4 }[m[2] || "b"];
  return Math.round(parseFloat(m[1].replace(",", ".")) * mult);
}

function parseRange(v, parse) {
  if (v.startsWith(">=")) return [parse(v.slice(2)), Infinity];
  if (v.startsWith(">")) return [parse(v.slice(1)) + 1, Infinity];
  if (v.startsWith("<=")) return [-Infinity, parse(v.slice(2))];
  if (v.startsWith("<")) return [-Infinity, parse(v.slice(1)) - 1];
  if (v.includes("..")) { const [a, b] = v.split(".."); return [parse(a), parse(b)]; }
  const x = parse(v);
  return [x, x];
}

function parseDate(s) {
  let m = /^(\d{4})-(\d{1,2})-(\d{1,2})$/.exec(s);
  if (m) return new Date(+m[1], m[2] - 1, +m[3]).getTime();
  m = /^(\d{1,2})\/(\d{1,2})\/(\d{4})$/.exec(s);
  if (m) return new Date(+m[3], m[2] - 1, +m[1]).getTime();
  throw new Error(`Fecha no válida: "${s}" (usa AAAA-MM-DD)`);
}

const DAY = 86400000;

function dateMatcher(v, now = new Date()) {
  const day = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
  let lo, hi;
  switch (v.toLowerCase()) {
    case "today": case "hoy": [lo, hi] = [day, day + DAY - 1]; break;
    case "yesterday": case "ayer": [lo, hi] = [day - DAY, day - 1]; break;
    case "thisweek": case "estasemana": [lo, hi] = [day - 7 * DAY, Infinity]; break;
    case "thismonth": case "estemes": [lo, hi] = [new Date(now.getFullYear(), now.getMonth(), 1).getTime(), Infinity]; break;
    case "thisyear": case "esteano": case "esteaño": [lo, hi] = [new Date(now.getFullYear(), 0, 1).getTime(), Infinity]; break;
    default: {
      [lo, hi] = parseRange(v, parseDate);
      // Una fecha exacta, o el final de un rango, abarca el día entero.
      if (!/[<>]/.test(v) && !v.includes("..")) hi = lo + DAY - 1;
      else if (v.includes("..") || v.startsWith("<=")) hi += DAY - 1;
      else if (v.startsWith(">") && !v.startsWith(">=")) lo = lo - 1 + DAY;
    }
  }
  return (e) => e.mtime >= lo && e.mtime <= hi;
}

function textMatcher(s, opt) {
  if (!s) return null;
  // Con separadores de carpeta se compara con la ruta completa (salvo en regex, donde \ es un escape).
  const pathy = opt.matchPath || (!opt.regex && /[\\/]/.test(s));
  const flags = opt.matchCase ? "u" : "iu";
  let re = null;
  try {
    if (opt.regex) re = new RegExp(s, flags);
    else if (/[*?]/.test(s)) re = wildcard(pathy ? slash(s) : s, flags);
    else if (opt.wholeWord) re = new RegExp(`(^|[^\\p{L}\\p{N}])${escapeRe(pathy ? slash(s) : s)}($|[^\\p{L}\\p{N}])`, flags);
  } catch (err) {
    throw new Error(`Expresión no válida "${s}": ${err.message}`);
  }
  if (re) return pathy ? (e) => re.test(fullPath(e)) : (e) => re.test(e.name);
  if (opt.matchCase) {
    const ss = slash(s);
    return pathy ? (e) => fullPath(e).includes(ss) : (e) => e.name.includes(s);
  }
  const ls = s.toLowerCase(), lss = slash(ls);
  return pathy ? (e) => fullPath(e).toLowerCase().includes(lss) : (e) => e.lower.includes(ls);
}

function termMatcher(s, opt) {
  if (!s) return null;
  const i = s.indexOf(":");
  if (i > 0) {
    const key = s.slice(0, i).toLowerCase(), val = s.slice(i + 1);
    switch (key) {
      case "ext": {
        const set = new Set(val.split(";").map((x) => x.trim().replace(/^\./, "").toLowerCase()).filter(Boolean));
        return (e) => set.has(e.ext);
      }
      case "cad": return termMatcher("ext:" + CAD_EXTENSIONS.join(";"), opt);
      case "file": { const m = termMatcher(val, opt); return (e) => !e.isDir && (!m || m(e)); }
      case "folder": { const m = termMatcher(val, opt); return (e) => e.isDir && (!m || m(e)); }
      case "path": return textMatcher(val, { ...opt, matchPath: true });
      case "case": return textMatcher(val, { ...opt, matchCase: true });
      case "regex": return textMatcher(val, { ...opt, regex: true });
      case "size": { const [lo, hi] = parseRange(val, parseSize); return (e) => !e.isDir && e.size >= lo && e.size <= hi; }
      case "dm": case "datemodified": return dateMatcher(val);
      case "source": return (e) => e.src === val;
    }
  }
  return textMatcher(s, opt);
}

/**
 * Traduce una consulta a una función (entrada) => boolean.
 * Espacios = Y, | = O, ! = NO, "frase", comodines * ?, y modificadores ext: size: dm: path: ...
 */
export function compile(q, opt = {}) {
  const terms = [];
  for (let tk of tokenize(q)) {
    let neg = false;
    if (tk.startsWith("!") && tk.length > 1) { neg = true; tk = tk.slice(1); }
    const alt = splitOr(tk).map((p) => termMatcher(p, opt)).filter(Boolean);
    if (alt.length) terms.push({ neg, alt });
  }
  return (e) => {
    for (const t of terms) {
      let ok = false;
      for (const m of t.alt) if (m(e)) { ok = true; break; }
      if (ok === t.neg) return false;
    }
    return true;
  };
}

const collator = new Intl.Collator("es", { sensitivity: "base", numeric: true });

export function sortEntries(list, by = "name", desc = false) {
  let cmp;
  switch (by) {
    case "path": cmp = (a, b) => { const x = a.dir.toLowerCase(), y = b.dir.toLowerCase(); return x < y ? -1 : x > y ? 1 : (a.lower < b.lower ? -1 : a.lower > b.lower ? 1 : 0); }; break;
    case "size": cmp = (a, b) => a.size - b.size; break;
    case "date": cmp = (a, b) => a.mtime - b.mtime; break;
    case "ext": cmp = (a, b) => (a.ext < b.ext ? -1 : a.ext > b.ext ? 1 : 0); break;
    // Con listas grandes, comparar cadenas en minúsculas es mucho más rápido que Intl.Collator.
    default: cmp = list.length > 20000
      ? (a, b) => (a.isDir !== b.isDir ? (a.isDir ? -1 : 1) : a.lower < b.lower ? -1 : a.lower > b.lower ? 1 : 0)
      : (a, b) => (a.isDir !== b.isDir ? (a.isDir ? -1 : 1) : collator.compare(a.name, b.name));
  }
  return list.sort(desc ? (a, b) => cmp(b, a) : cmp);
}

/** Busca en una lista de entradas. Devuelve { items, total, ms }. */
export function search(entries, q, opt = {}) {
  const t0 = typeof performance !== "undefined" ? performance.now() : Date.now();
  const m = compile(q, opt);
  const hits = [];
  for (const e of entries) if (m(e)) hits.push(e);
  sortEntries(hits, opt.sort, opt.desc);
  const t1 = typeof performance !== "undefined" ? performance.now() : Date.now();
  return { items: hits, total: hits.length, ms: t1 - t0 };
}
