// BUSCAR — interfaz web (todo se ejecuta en el navegador).
import { FILTERS, CAD_EXTENSIONS, filterQuery, search as runSearch, compile, prepare, fullPath } from "./engine.js";
import * as fsx from "./fs.js";
import { readMeta, human, fmtDate } from "./meta.js";
import { crawl } from "./web.js";

const $ = (s, el = document) => el.querySelector(s);
const $$ = (s, el = document) => [...el.querySelectorAll(s)];
const PAGE = 300;

const state = {
  sources: [], entries: [], results: [], shown: 0, sel: -1,
  sort: "name", desc: false, cadOn: new Set(), tab: "files",
  indexing: null, web: null, webFiles: [],
};

// ---------- utilidades ----------
function el(tag, attrs = {}, ...kids) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (k === "class") e.className = v;
    else if (k.startsWith("on")) e.addEventListener(k.slice(2), v);
    else if (v !== undefined && v !== null && v !== false) e.setAttribute(k, v === true ? "" : v);
  }
  for (const k of kids.flat()) if (k !== null && k !== undefined && k !== false) e.append(k instanceof Node ? k : document.createTextNode(String(k)));
  return e;
}
const nf = (n) => n.toLocaleString("es-ES");
const shortDate = (ms) => ms ? new Date(ms).toLocaleString("es-ES", { day: "2-digit", month: "2-digit", year: "numeric", hour: "2-digit", minute: "2-digit" }) : "";
function debounce(fn, ms) { let t; return (...a) => { clearTimeout(t); t = setTimeout(() => fn(...a), ms); }; }
function toast(msg, isErr) {
  const r = $("#status-right");
  r.textContent = msg; r.style.color = isErr ? "var(--danger)" : "";
  clearTimeout(toast.t); toast.t = setTimeout(() => { r.textContent = ""; }, 6000);
}
async function copy(text) {
  try { await navigator.clipboard.writeText(text); }
  catch { const t = el("textarea", {}, text); document.body.append(t); t.select(); document.execCommand("copy"); t.remove(); }
  toast("Copiado: " + text);
}
const CAD = new Set([...CAD_EXTENSIONS, "idw"]);
function icon(e) {
  if (e.isDir) return "📁";
  const x = e.ext;
  if (CAD.has(x)) return "📐";
  if (/^(png|jpe?g|gif|bmp|webp|svg|tiff?|heic|ico)$/.test(x)) return "🖼️";
  if (/^(mp4|mkv|avi|mov|wmv|webm|m4v|mpe?g)$/.test(x)) return "🎞️";
  if (/^(mp3|wav|flac|ogg|m4a|aac|wma|opus)$/.test(x)) return "🎵";
  if (/^(zip|rar|7z|gz|tar|bz2|xz|tgz|zst)$/.test(x)) return "🗜️";
  if (/^(exe|msi|bat|cmd|sh|app|com|ps1|appimage)$/.test(x)) return "⚙️";
  if (x === "pdf") return "📕";
  if (/^(xlsx?|ods|csv)$/.test(x)) return "📊";
  return "📄";
}
const sourceOf = (e) => state.sources.find((s) => s.id === e.src);

// ---------- búsqueda ----------
function buildQuery() {
  let q = $("#q").value;
  const f = filterQuery($("#filter").value);
  if (f) q = f + " " + q;
  if (state.cadOn.size) q = "ext:" + [...state.cadOn].join(";") + " " + q;
  return q;
}
const opts = () => ({
  matchCase: $("#opt-case").checked, wholeWord: $("#opt-word").checked,
  matchPath: $("#opt-path").checked, regex: $("#opt-regex").checked,
  sort: state.sort, desc: state.desc,
});

function search() {
  saveUI();
  if (state.tab === "web") { renderWeb(); return; }
  try {
    const r = runSearch(state.entries, buildQuery(), opts());
    state.results = r.items;
    state.sel = r.items.length ? 0 : -1;
    renderResults(true);
    setStatus(`${nf(r.total)} objetos  (${r.ms < 1 ? "<1" : Math.round(r.ms)} ms)`);
  } catch (err) {
    state.results = []; renderResults(true); setStatus("Error: " + err.message);
  }
}
const searchSoon = debounce(search, 100);

function row(e, i) {
  return el("tr", { "data-i": i, class: i === state.sel ? "sel" : "", title: fullPath(e) },
    el("td", { class: "c-name" }, el("span", { class: "ico" }, icon(e)), e.name),
    el("td", { class: "c-path" }, e.dir),
    el("td", { class: "c-size" }, e.isDir ? "" : human(e.size)),
    el("td", { class: "c-date" }, shortDate(e.mtime)));
}

function renderResults(reset) {
  const tb = $("#results tbody");
  if (reset) { tb.replaceChildren(); state.shown = 0; $("#results-wrap").scrollTop = 0; }
  const end = Math.min(state.results.length, state.shown + PAGE);
  const frag = document.createDocumentFragment();
  for (let i = state.shown; i < end; i++) frag.append(row(state.results[i], i));
  tb.append(frag);
  state.shown = end;
  $$("#results th").forEach((th) => { th.classList.toggle("sorted", th.dataset.sort === state.sort); th.classList.toggle("desc", state.desc); });
  const empty = $("#empty");
  if (state.results.length) { empty.classList.add("hidden"); return; }
  empty.classList.remove("hidden");
  empty.replaceChildren();
  if (!state.sources.length) empty.append(welcome());
  else empty.append(state.indexing ? "Indexando… los resultados aparecerán al terminar." : "No hay resultados.");
}

function welcome() {
  return el("div", { class: "welcome" },
    el("h2", {}, "Bienvenido a BUSCAR"),
    el("p", {}, "Elige dónde quieres buscar. BUSCAR lo recorre una vez, guarda el índice en este navegador y a partir de ahí encuentra cualquier fichero al instante mientras escribes."),
    addOptions(),
    el("p", { class: "hint" }, "Nada sale de tu equipo: los ficheros no se suben a ningún sitio."));
}

/** Botones para añadir: carpeta, unidad y servidor FTP. */
function addOptions() {
  const opt = (icon, title, desc, onclick, main) =>
    el("button", { class: "opt" + (main ? " main" : ""), onclick }, el("span", { class: "t" }, icon, title), el("span", { class: "d" }, desc));
  const box = el("div", {},
    el("div", { class: "add-options" },
      opt("📁", "Carpeta", "Una carpeta de tu equipo o de la red, con todas sus subcarpetas.", () => addSource(), true),
      opt("💽", "Unidad", "Una unidad completa: D:, E:, un disco USB o una unidad de red (Z:…).", () => $("#dlg-drive").showModal()),
      opt("🌐", "Servidor FTP", "Indexar un servidor FTP por su nombre o IP.", () => $("#dlg-ftp").showModal())));
  if (fsx.supportsFSA) {
    box.append(el("p", { class: "alt-link" }, "¿El selector no se abre o no te deja elegir? ",
      el("button", { onclick: () => addSource("input") }, "Usar el selector alternativo")));
  }
  return box;
}

function select(i, scroll = true) {
  if (i < 0 || i >= state.results.length) return;
  while (i >= state.shown) renderResults(false);
  const tb = $("#results tbody");
  tb.children[state.sel]?.classList.remove("sel");
  state.sel = i;
  const tr = tb.children[i];
  tr?.classList.add("sel");
  if (scroll) tr?.scrollIntoView({ block: "nearest" });
}
const current = () => state.results[state.sel];

function setStatus(text) {
  const left = $("#status-left");
  left.replaceChildren(text);
  if (state.indexing) {
    const p = state.indexing;
    left.append("  ·  ", el("span", { class: "progress" }, el("span", { class: "spin" }),
      `Indexando ${p.name}: ${nf(p.files)} elementos`, el("button", { onclick: () => p.ctrl.abort() }, "Cancelar")));
  } else if (state.entries.length) {
    left.append(`  ·  ${nf(state.entries.length)} indexados`);
  }
  renderBusy();
}

/** Panel grande y visible mientras se lee o indexa una carpeta. */
function renderBusy() {
  const box = $("#busy");
  const p = state.indexing, w = state.waitingList;
  if (!p && !w) { box.classList.add("hidden"); return; }
  box.classList.remove("hidden");
  if (w) {
    box.replaceChildren(
      el("div", { class: "spin big" }),
      el("h3", {}, "El navegador está leyendo la lista de ficheros…"),
      el("p", {}, "Con una unidad o carpeta grande puede tardar varios minutos antes de que BUSCAR pueda empezar a indexar. La página no está colgada: espera sin cerrarla."),
      el("p", { class: "hint" }, "Si el navegador muestra un aviso para «subir» ficheros, acéptalo: no se sube nada, solo permite leer los nombres."),
      el("button", { onclick: () => { state.waitingList = false; renderBusy(); } }, "Ocultar este aviso"));
    return;
  }
  const pct = p.total ? Math.floor((p.done / p.total) * 100) : null;
  box.replaceChildren(
    el("div", { class: "spin big" }),
    el("h3", {}, p.phase === "save" ? `Guardando el índice de ${p.name}…` : `Indexando ${p.name}…`),
    el("p", { class: "big-num" }, `${nf(p.files)} elementos`),
    pct !== null ? el("div", { class: "bar" }, el("div", { style: `width:${pct}%` })) : null,
    p.path ? el("p", { class: "hint path" }, p.path) : null,
    el("p", { class: "hint" }, "Puedes seguir usando la página; los resultados aparecerán al terminar."),
    el("button", { onclick: () => p.ctrl.abort() }, "Cancelar"));
}

// ---------- acciones sobre ficheros ----------
async function fileOf(e) {
  const src = sourceOf(e);
  if (!src) throw new Error("Origen no encontrado");
  return fsx.getFile(src, e);
}

async function openFile(e) {
  if (e.isDir) { searchIn(e); return; }
  // La ventana se abre ya (dentro del clic) para que el navegador no la bloquee.
  const w = window.open("", "_blank");
  try {
    const f = await fileOf(e);
    const url = URL.createObjectURL(f);
    if (w) { w.location.href = url; } else { download(f, e.name); }
    setTimeout(() => URL.revokeObjectURL(url), 60000);
  } catch (err) { w?.close(); toast(err.message, true); }
}

async function downloadFile(e) {
  try { download(await fileOf(e), e.name); } catch (err) { toast(err.message, true); }
}
function download(blob, name) {
  const url = URL.createObjectURL(blob);
  const a = el("a", { href: url, download: name });
  document.body.append(a); a.click(); a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 60000);
}

function searchIn(e) {
  const p = e.isDir ? fullPath(e) : e.dir;
  $("#q").value = `path:"${p}/"`;
  search();
  $("#q").focus();
}

async function showMeta(e, hash = false) {
  const dlg = $("#dlg-meta"), body = $("#meta-body");
  body.replaceChildren(el("p", {}, "Leyendo metadatos…"));
  if (!dlg.open) dlg.showModal();
  $("#meta-hash").classList.toggle("hidden", e.isDir);
  $("#meta-hash").onclick = () => showMeta(e, true);
  const src = sourceOf(e);
  let fields;
  try {
    if (e.isDir) {
      const s = fsx.folderStats(state.entries, e);
      fields = [
        { group: "General", name: "Nombre", value: e.name }, { group: "General", name: "Carpeta", value: e.dir },
        { group: "General", name: "Origen", value: src?.name || "" }, { group: "General", name: "Tipo", value: "Carpeta" },
        { group: "Contenido", name: "Ficheros", value: nf(s.files) }, { group: "Contenido", name: "Subcarpetas", value: nf(s.folders) },
        { group: "Contenido", name: "Ficheros en total (con subcarpetas)", value: nf(s.deep) },
        { group: "Contenido", name: "Tamaño total", value: human(s.size) },
      ];
    } else {
      fields = await readMeta(await fileOf(e), e, src?.name || "", hash);
    }
  } catch (err) {
    // Sin acceso al fichero: mostrar lo que hay en el índice.
    fields = [
      { group: "General", name: "Nombre", value: e.name }, { group: "General", name: "Carpeta", value: e.dir },
      { group: "General", name: "Tamaño", value: `${human(e.size)} (${nf(e.size)} bytes)` },
      { group: "Fechas", name: "Modificado", value: fmtDate(e.mtime) },
      { group: "Aviso", name: "Sin acceso al fichero", value: err.message },
    ];
  }
  body.replaceChildren();
  let group = null, table = null;
  for (const f of fields) {
    if (f.group !== group) {
      group = f.group;
      table = el("table", { class: "meta-table" });
      body.append(el("div", { class: "meta-group" }, group), table);
    }
    table.append(el("tr", {}, el("td", {}, f.name), el("td", {}, f.value)));
  }
}

// ---------- menú contextual ----------
function menuItems(e) {
  if (e.kind === "web") return [
    [el("b", {}, "Abrir en una pestaña nueva"), () => window.open(e.url, "_blank", "noopener"), "Intro"],
    ["Abrir la página donde aparece", () => window.open(e.from, "_blank", "noopener")],
    "-",
    ["Copiar URL", () => copy(e.url)],
    ["Copiar nombre", () => copy(e.name)],
  ];
  return [
    [el("b", {}, e.isDir ? "Ver contenido" : "Abrir en el navegador"), () => openFile(e), "Intro"],
    ["Descargar", () => downloadFile(e), "", e.isDir],
    ["Buscar en esta carpeta", () => searchIn({ ...e, isDir: false })],
    "-",
    ["Ver metadatos", () => showMeta(e), "Alt+Intro"],
    "-",
    ["Copiar nombre", () => copy(e.name)],
    ["Copiar ruta completa", () => copy(fullPath(e)), "Ctrl+C"],
    ["Copiar ruta de la carpeta", () => copy(e.dir)],
  ];
}
function openMenu(x, y, e) {
  const ctx = $("#ctx");
  ctx.replaceChildren();
  for (const m of menuItems(e)) {
    if (m === "-") { ctx.append(el("li", { class: "sepline", role: "separator" })); continue; }
    const [label, fn, key, disabled] = m;
    const li = el("li", { role: "menuitem", class: disabled ? "disabled" : "", tabindex: "-1" }, el("span", {}, label), key ? el("kbd", {}, key) : null);
    if (!disabled) li.addEventListener("click", () => { closeMenu(); fn(); });
    ctx.append(li);
  }
  ctx.classList.remove("hidden");
  const r = ctx.getBoundingClientRect();
  ctx.style.left = Math.max(4, Math.min(x, innerWidth - r.width - 4)) + "px";
  ctx.style.top = Math.max(4, Math.min(y, innerHeight - r.height - 4)) + "px";
  ctx.querySelector("li[role=menuitem]:not(.disabled)")?.focus();
}
function closeMenu() { $("#ctx").classList.add("hidden"); }
document.addEventListener("click", (ev) => { if (!$("#ctx").contains(ev.target)) closeMenu(); });
document.addEventListener("scroll", closeMenu, true);
window.addEventListener("blur", closeMenu);
$("#ctx").addEventListener("keydown", (ev) => {
  const items = $$("#ctx li[role=menuitem]:not(.disabled)");
  const i = items.indexOf(document.activeElement);
  if (ev.key === "ArrowDown") { items[(i + 1) % items.length]?.focus(); ev.preventDefault(); }
  else if (ev.key === "ArrowUp") { items[(i - 1 + items.length) % items.length]?.focus(); ev.preventDefault(); }
  else if (ev.key === "Enter") { document.activeElement?.click(); ev.preventDefault(); }
  else if (ev.key === "Escape") { closeMenu(); $("#q").focus(); }
});

// ---------- tabla ----------
const tbody = $("#results tbody");
tbody.addEventListener("click", (ev) => { const tr = ev.target.closest("tr"); if (tr) select(+tr.dataset.i, false); });
tbody.addEventListener("dblclick", (ev) => { const tr = ev.target.closest("tr"); if (tr) openFile(state.results[+tr.dataset.i]); });
tbody.addEventListener("contextmenu", (ev) => {
  const tr = ev.target.closest("tr"); if (!tr) return;
  ev.preventDefault(); select(+tr.dataset.i, false); openMenu(ev.clientX, ev.clientY, current());
});
$("#results-wrap").addEventListener("scroll", (ev) => {
  const w = ev.target;
  if (w.scrollTop + w.clientHeight > w.scrollHeight - 400 && state.shown < state.results.length) renderResults(false);
});
$$("#results th").forEach((th) => th.addEventListener("click", () => {
  if (state.sort === th.dataset.sort) state.desc = !state.desc;
  else { state.sort = th.dataset.sort; state.desc = th.dataset.sort === "size" || th.dataset.sort === "date"; }
  search();
}));

document.addEventListener("keydown", (ev) => {
  if (document.querySelector("dialog[open]") || !$("#ctx").classList.contains("hidden") || state.tab !== "files") return;
  const e = current();
  const inInput = ev.target === $("#q");
  if (ev.key === "ArrowDown") { select(Math.min(state.sel + 1, state.results.length - 1)); ev.preventDefault(); }
  else if (ev.key === "ArrowUp") { select(Math.max(state.sel - 1, 0)); ev.preventDefault(); }
  else if (ev.key === "PageDown") { select(Math.min(state.sel + 20, state.results.length - 1)); ev.preventDefault(); }
  else if (ev.key === "PageUp") { select(Math.max(state.sel - 20, 0)); ev.preventDefault(); }
  else if (ev.key === "Enter" && e) { ev.altKey ? showMeta(e) : openFile(e); ev.preventDefault(); }
  else if ((ev.key === "ContextMenu" || (ev.key === "F10" && ev.shiftKey)) && e) {
    const r = tbody.children[state.sel].getBoundingClientRect();
    openMenu(r.left + 40, r.bottom, e); ev.preventDefault();
  }
  else if (ev.key === "c" && (ev.ctrlKey || ev.metaKey) && e && (!inInput || $("#q").selectionStart === $("#q").selectionEnd)) { copy(fullPath(e)); ev.preventDefault(); }
});

// ---------- controles ----------
$("#q").addEventListener("input", searchSoon);
$("#filter").addEventListener("change", search);
$$(".options-row input[type=checkbox]").forEach((c) => c.addEventListener("change", search));

function renderChips() {
  $("#cad-chips").replaceChildren(...CAD_EXTENSIONS.map((x) => el("span", {
    class: "chip" + (state.cadOn.has(x) ? " on" : ""), role: "button", tabindex: "0", "aria-pressed": state.cadOn.has(x) ? "true" : "false",
    title: "Filtrar por ." + x.toUpperCase(),
    onclick: () => { state.cadOn.has(x) ? state.cadOn.delete(x) : state.cadOn.add(x); renderChips(); search(); },
    onkeydown: (ev) => { if (ev.key === " " || ev.key === "Enter") { ev.preventDefault(); ev.target.click(); } },
  }, "." + x.toUpperCase())));
}

function saveUI() {
  localStorage.setItem("buscar.ui", JSON.stringify({
    filter: $("#filter").value, cad: [...state.cadOn], sort: state.sort, desc: state.desc,
    opts: ["case", "word", "path", "regex"].filter((k) => $("#opt-" + k).checked),
  }));
}
function loadUI() {
  try {
    const u = JSON.parse(localStorage.getItem("buscar.ui") || "{}");
    if (u.filter) $("#filter").value = u.filter;
    state.cadOn = new Set(u.cad || []);
    state.sort = u.sort || "name"; state.desc = !!u.desc;
    for (const k of u.opts || []) $("#opt-" + k).checked = true;
  } catch { /* nada */ }
}

$$(".tab").forEach((t) => t.addEventListener("click", () => {
  state.tab = t.dataset.tab;
  $$(".tab").forEach((x) => { x.classList.toggle("active", x === t); x.setAttribute("aria-selected", x === t); });
  $("#tab-files").classList.toggle("hidden", state.tab !== "files");
  $("#tab-web").classList.toggle("hidden", state.tab !== "web");
  $("#q").placeholder = state.tab === "web" ? "Filtrar ficheros enlazados…  (ej.: ext:pdf  o  cad:)" : "Buscar ficheros y carpetas…  (ej.: plano ext:dwg size:>1mb)";
  search();
}));

$$("dialog [data-close]").forEach((b) => b.addEventListener("click", () => b.closest("dialog").close()));
$$("dialog").forEach((d) => d.addEventListener("close", () => $("#q").focus()));
$("#btn-help").addEventListener("click", () => $("#dlg-help").showModal());
$("#btn-advanced").addEventListener("click", () => $("#dlg-advanced").showModal());
$("#adv-form").addEventListener("submit", (ev) => {
  ev.preventDefault();
  const f = Object.fromEntries(new FormData(ev.target));
  const q = [];
  if (f.all.trim()) q.push(...f.all.trim().split(/\s+/));
  if (f.any.trim()) q.push(f.any.trim().split(/\s+/).join("|"));
  if (f.none.trim()) q.push(...f.none.trim().split(/\s+/).map((w) => "!" + w));
  if (f.ext.trim()) q.push("ext:" + f.ext.replace(/[\s,]+/g, ";").replace(/\./g, ""));
  if (f.kind) q.push(f.kind + ":");
  if (f.inpath.trim()) q.push(`path:"${f.inpath.trim()}"`);
  if (f.smin && f.smax) q.push(`size:${f.smin}..${f.smax}`);
  else if (f.smin) q.push(`size:>=${f.smin}`);
  else if (f.smax) q.push(`size:<=${f.smax}`);
  if (f.dfrom && f.dto) q.push(`dm:${f.dfrom}..${f.dto}`);
  else if (f.dfrom) q.push(`dm:>=${f.dfrom}`);
  else if (f.dto) q.push(`dm:<=${f.dto}`);
  $("#q").value = q.join(" ");
  $("#dlg-advanced").close();
  search();
});

// ---------- orígenes ----------
$("#btn-sources").addEventListener("click", () => { $("#dlg-sources").showModal(); renderSources(); });
$(".add-options").replaceWith(addOptions());
$("#drive-go").addEventListener("click", () => { $("#dlg-drive").close(); addSource(); });
$("#ftp-web").addEventListener("click", () => { $("#dlg-ftp").close(); $$("dialog[open]").forEach((d) => d.close()); $(".tab[data-tab=web]").click(); $("#web-url").focus(); });
if (!fsx.supportsFSA) {
  $("#drive-note").textContent = "En este navegador, al elegir una unidad entera el navegador carga primero la lista de todos sus ficheros, y con unidades muy grandes puede tardar o quedarse sin memoria. En Chrome o Edge funciona mejor.";
}

function pickWithInput() {
  // Cuando se cierra el selector, el navegador aún tiene que leer la lista de
  // ficheros antes de avisar a la página; mientras tanto se muestra un aviso.
  const onFocus = () => {
    window.removeEventListener("focus", onFocus);
    setTimeout(() => { if (!state.indexing && pickWithInput.pending) { state.waitingList = true; renderBusy(); } }, 400);
  };
  pickWithInput.pending = true;
  window.addEventListener("focus", onFocus);
  $("#dir-input").click();
}
$("#dir-input").addEventListener("cancel", () => { pickWithInput.pending = false; state.waitingList = false; renderBusy(); });

async function addSource(how) {
  if (how === "input" || !fsx.supportsFSA) { pickWithInput(); return; }
  try {
    const src = await fsx.pickDirectory();
    // Si esa carpeta ya estaba, se vuelve a indexar en lugar de duplicarla.
    for (const s of state.sources) {
      if (s.kind === "fsa" && s.handle && (await s.handle.isSameEntry(src.handle))) { await runIndex(s, false); return; }
    }
    await runIndex(src, true);
  } catch (err) {
    if (err.name === "AbortError") return;
    toast(err.name === "SecurityError" || /system|sistema/i.test(err.message)
      ? "El navegador no permite elegir esa carpeta (es del sistema). Elige una carpeta dentro de ella."
      : err.message, true);
  }
}
$("#dir-input").addEventListener("change", async (ev) => {
  pickWithInput.pending = false;
  state.waitingList = false; renderBusy();
  const files = [...ev.target.files];
  ev.target.value = "";
  if (!files.length) { toast("La carpeta elegida está vacía o el navegador no ha dado acceso a sus ficheros", true); return; }
  const src = fsx.sourceFromFileList(files);
  // Si ya existía un origen con ese nombre (añadido así), se reutiliza.
  const old = state.sources.find((s) => s.kind === "files" && s.name === src.name);
  if (old) { src.id = old.id; src.added = old.added; }
  await runIndex(src, !old);
});

async function runIndex(src, isNew) {
  if (state.indexing) { toast("Espera a que termine el indexado en curso", true); return; }
  const ctrl = new AbortController();
  state.indexing = { name: src.name, files: 0, ctrl };
  state.waitingList = false;
  if (isNew) state.sources.push(src);
  else state.sources = state.sources.map((s) => (s.id === src.id ? src : s));
  renderSources(); setStatus("");
  try {
    const list = await fsx.indexSource(src, {
      signal: ctrl.signal,
      onProgress: (p) => { if (state.indexing) { Object.assign(state.indexing, p); setStatus(""); } },
    });
    state.entries = state.entries.filter((e) => e.src !== src.id).concat(list);
    if (src.stats.truncated) {
      toast(`${src.name}: demasiados ficheros para el navegador. Se han indexado los primeros ${nf(fsx.MAX_ENTRIES)}; elige carpetas más pequeñas o descarga el programa BUSCAR para discos grandes.`, true);
    } else toast(`${src.name}: ${nf(src.stats.files)} ficheros y ${nf(src.stats.folders)} carpetas indexados`);
  } catch (err) {
    if (isNew) state.sources = state.sources.filter((s) => s.id !== src.id);
    toast(err.name === "AbortError" ? "Indexado cancelado" : "Error al indexar: " + err.message, true);
  } finally {
    state.indexing = null;
    renderSources(); search();
  }
}

async function renderSources() {
  const list = $("#sources-list");
  list.replaceChildren();
  if (!state.sources.length) { list.append(el("p", { class: "hint" }, "Todavía no hay carpetas indexadas.")); return; }
  for (const src of state.sources) {
    const st = src.stats || {};
    const ok = await fsx.hasPermission(src).catch(() => false);
    const indexing = state.indexing && state.indexing.name === src.name;
    const acts = [];
    if (src.kind === "fsa" && !ok) acts.push(el("button", { class: "warn", onclick: async () => { if (await fsx.requestPermission(src)) renderSources(); } }, "Conceder acceso"));
    acts.push(el("button", {
      disabled: !!state.indexing,
      onclick: () => (src.kind === "fsa" ? runIndex(src, false) : pickWithInput()),
    }, src.kind === "fsa" ? "Reindexar" : "Volver a elegir…"));
    acts.push(el("button", { onclick: () => removeSource(src) }, "Quitar"));
    list.append(el("div", { class: "src" },
      el("div", { class: "name" }, "💽 ", src.name),
      el("div", { class: "acts" }, acts),
      el("div", { class: "meta" },
        indexing ? el("span", {}, el("span", { class: "spin" }), " Indexando…  ") : null,
        st.lastScan ? `${nf(st.files)} ficheros · ${nf(st.folders)} carpetas · indexado el ${new Date(st.lastScan).toLocaleString("es-ES")}` : "",
        st.errors ? ` · ${nf(st.errors)} sin acceso` : "",
        src.kind === "files" ? " · sin acceso permanente" : ""),
      st.lastError ? el("div", { class: "err" }, st.lastError) : null));
  }
}

async function removeSource(src) {
  if (!confirm(`¿Quitar "${src.name}" del índice? No se borra ningún fichero.`)) return;
  await fsx.deleteSource(src.id);
  state.sources = state.sources.filter((s) => s.id !== src.id);
  state.entries = state.entries.filter((e) => e.src !== src.id);
  renderSources(); search();
}

// ---------- web ----------
$("#web-form").addEventListener("submit", async (ev) => {
  ev.preventDefault();
  state.web?.ctrl.abort();
  const ctrl = new AbortController();
  state.web = { ctrl, st: { pages: [], files: [], visited: 0, done: false }, text: $("#web-text").value.trim() };
  $("#web-stop").classList.remove("hidden");
  try {
    await crawl({
      url: $("#web-url").value, depth: +$("#web-depth").value, maxPages: +$("#web-max").value,
      sameHost: $("#web-same").checked, text: $("#web-text").value,
    }, (st) => { if (state.web?.ctrl === ctrl) { state.web.st = st; renderWeb(); } }, ctrl.signal);
  } catch (err) { toast(err.message, true); }
  $("#web-stop").classList.add("hidden");
});
$("#web-stop").addEventListener("click", () => { state.web?.ctrl.abort(); $("#web-stop").classList.add("hidden"); });

function renderWeb() {
  if (!state.web) { setStatus("Indica una dirección web para rastrearla"); return; }
  const { st, text } = state.web;
  let files = st.files.map((f) => prepare({ kind: "web", name: f.name, dir: f.from, url: f.url, from: f.from, size: 0, mtime: 0 }));
  try {
    const q = buildQuery().trim();
    if (q) { const m = compile(q, opts()); files = files.filter(m); }
  } catch (err) { toast(err.message, true); }
  state.webFiles = files;
  $("#web-files tbody").replaceChildren(...files.map((f, i) => el("tr", { "data-i": i, title: f.url },
    el("td", {}, el("span", { class: "ico" }, icon(f)), el("a", { href: f.url, target: "_blank", rel: "noopener" }, f.name)),
    el("td", {}, f.ext.toUpperCase()),
    el("td", { class: "c-path" }, f.from))));
  $("#web-files-count").textContent = `(${nf(files.length)}${files.length !== st.files.length ? " de " + nf(st.files.length) : ""})`;
  let pages = st.pages;
  if (text) pages = [...pages].sort((a, b) => b.matches - a.matches).filter((p) => p.matches > 0 || p.error);
  const withText = st.pages.filter((p) => p.matches > 0).length;
  $("#web-pages-count").textContent = `(${nf(st.pages.length)} visitadas${text ? ` · ${withText} con el texto` : ""}${st.done ? "" : " · rastreando…"})`;
  $("#web-pages").replaceChildren(...(st.error ? [el("div", { class: "page" }, el("div", { class: "e" }, st.error))] : []),
    ...pages.map((p) => el("div", { class: "page" },
      el("div", { class: "t" }, p.title || "(sin título)", p.matches ? el("span", { class: "badge" }, `${p.matches} coincidencias`) : null),
      el("a", { href: p.url, target: "_blank", rel: "noopener" }, p.url),
      p.snippet ? el("div", { class: "s" }, ...highlight(p.snippet, text.split(/\s+/)[0])) : null,
      p.error ? el("div", { class: "e" }, p.error) : null)));
  setStatus(`Web: ${nf(st.visited)} páginas · ${nf(st.files.length)} ficheros`);
}
function highlight(s, w) {
  if (!w) return [s];
  const i = s.toLowerCase().indexOf(w.toLowerCase());
  return i < 0 ? [s] : [s.slice(0, i), el("mark", {}, s.slice(i, i + w.length)), s.slice(i + w.length)];
}
$("#web-files tbody").addEventListener("contextmenu", (ev) => {
  const tr = ev.target.closest("tr"); if (!tr) return;
  ev.preventDefault(); openMenu(ev.clientX, ev.clientY, state.webFiles[+tr.dataset.i]);
});

// ---------- arranque ----------
(async function init() {
  $("#filter").replaceChildren(...FILTERS.map((f) => el("option", { value: f.id }, f.name)));
  loadUI(); renderChips();
  if (!fsx.supportsFSA) {
    const b = $("#banner");
    b.classList.remove("hidden");
    const isBrave = navigator.brave && (await navigator.brave.isBrave().catch(() => false));
    if (isBrave) {
      const flag = "brave://flags/#file-system-access-api";
      b.replaceChildren(
        el("b", {}, "Brave tiene desactivado el acceso a carpetas. "),
        "BUSCAR funciona igualmente, pero para abrir ficheros tendrás que volver a elegir la carpeta en cada visita. Para activarlo: copia ",
        el("code", {}, flag), " ",
        el("button", { onclick: () => copy(flag) }, "Copiar"),
        ", pégalo en la barra de direcciones, cambia la opción a ", el("b", {}, "Enabled"), " y pulsa ", el("b", {}, "Relaunch"), " para reiniciar Brave.");
    } else {
      b.replaceChildren("Este navegador no permite recordar carpetas: el índice se guarda, pero para abrir ficheros hay que volver a elegir la carpeta en cada visita. Para la experiencia completa usa Chrome, Edge o Brave (con el acceso a carpetas activado) en un ordenador.");
    }
  }
  try {
    state.sources = await fsx.listSources();
    state.sources.sort((a, b) => a.added - b.added);
    const lists = await Promise.all(state.sources.map((s) => fsx.loadEntries(s.id)));
    state.entries = lists.flat();
  } catch (err) {
    toast("No se pudo leer el índice guardado: " + err.message, true);
  }
  search();
  if (navigator.storage?.persist) navigator.storage.persist().catch(() => {});
})();
