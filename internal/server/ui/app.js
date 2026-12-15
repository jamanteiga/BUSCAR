// BUSCAR — interfaz web
"use strict";

const $ = (s, el = document) => el.querySelector(s);
const $$ = (s, el = document) => [...el.querySelectorAll(s)];
const PAGE = 300;

const state = {
  info: null, filters: [], cad: [], cadOn: new Set(),
  sort: "name", desc: false, items: [], total: 0, loading: false, sel: -1,
  seq: 0, tab: "files", webJob: null, webTimer: null, webFiles: [], sources: [],
};

// ---------- utilidades ----------
async function api(path, opts = {}) {
  const o = { ...opts, headers: { "X-Buscar": "1", ...(opts.body ? { "Content-Type": "application/json" } : {}), ...(opts.headers || {}) } };
  if (o.body && typeof o.body !== "string") o.body = JSON.stringify(o.body);
  const r = await fetch(path, o);
  const ct = r.headers.get("Content-Type") || "";
  const data = ct.includes("json") ? await r.json() : await r.text();
  if (!r.ok) throw new Error((data && data.error) || data || r.statusText);
  return data;
}
function el(tag, attrs = {}, ...kids) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (k === "class") e.className = v;
    else if (k.startsWith("on")) e.addEventListener(k.slice(2), v);
    else if (v !== undefined && v !== null && v !== false) e.setAttribute(k, v === true ? "" : v);
  }
  for (const k of kids.flat()) if (k !== null && k !== undefined) e.append(k instanceof Node ? k : document.createTextNode(String(k)));
  return e;
}
function human(n) {
  if (n < 1024) return n + " B";
  const u = ["KB", "MB", "GB", "TB", "PB"]; let i = -1;
  do { n /= 1024; i++; } while (n >= 1024 && i < u.length - 1);
  return n.toLocaleString("es-ES", { maximumFractionDigits: 1 }) + " " + u[i];
}
const fmtDate = (s) => s ? new Date(s * 1000).toLocaleString("es-ES", { day: "2-digit", month: "2-digit", year: "numeric", hour: "2-digit", minute: "2-digit" }) : "";
const nf = (n) => n.toLocaleString("es-ES");
function debounce(fn, ms) { let t; return (...a) => { clearTimeout(t); t = setTimeout(() => fn(...a), ms); }; }
function toast(msg, isErr) {
  $("#status-right").textContent = msg;
  $("#status-right").style.color = isErr ? "var(--danger)" : "";
  clearTimeout(toast.t); toast.t = setTimeout(() => { $("#status-right").textContent = ""; }, 5000);
}
async function copy(text) {
  try { await navigator.clipboard.writeText(text); }
  catch { const t = el("textarea", {}, text); document.body.append(t); t.select(); document.execCommand("copy"); t.remove(); }
  toast("Copiado: " + text);
}
const CAD = new Set(["ipt", "iam", "drw", "dwg", "dgn", "sldprt", "sldasm", "slddrw", "ipj", "idw"]);
function icon(it) {
  if (it.isDir) return "📁";
  const e = it.ext;
  if (CAD.has(e)) return "📐";
  if (/^(png|jpe?g|gif|bmp|webp|svg|tiff?|heic|ico)$/.test(e)) return "🖼️";
  if (/^(mp4|mkv|avi|mov|wmv|webm|m4v|mpe?g)$/.test(e)) return "🎞️";
  if (/^(mp3|wav|flac|ogg|m4a|aac|wma|opus)$/.test(e)) return "🎵";
  if (/^(zip|rar|7z|gz|tar|bz2|xz|tgz|zst)$/.test(e)) return "🗜️";
  if (/^(exe|msi|bat|cmd|sh|app|com|ps1|appimage)$/.test(e)) return "⚙️";
  if (/^(pdf)$/.test(e)) return "📕";
  if (/^(docx?|odt|rtf|txt|md)$/.test(e)) return "📄";
  if (/^(xlsx?|ods|csv)$/.test(e)) return "📊";
  return "📄";
}

// ---------- búsqueda ----------
function params(offset) {
  const p = new URLSearchParams();
  p.set("q", $("#q").value);
  p.set("filter", $("#filter").value);
  if (state.cadOn.size) p.set("ext", [...state.cadOn].join(";"));
  for (const k of ["case", "word", "path", "regex"]) if ($("#opt-" + k).checked) p.set(k, "1");
  p.set("sort", state.sort);
  if (state.desc) p.set("desc", "1");
  if (offset !== undefined) { p.set("offset", offset); p.set("limit", PAGE); }
  return p;
}

async function search() {
  if (state.tab === "web") { renderWebFiles(); return; }
  const seq = ++state.seq;
  state.loading = true;
  try {
    const r = await api("/api/search?" + params(0));
    if (seq !== state.seq) return;
    state.items = r.items; state.total = r.total; state.sel = r.items.length ? 0 : -1;
    renderResults(true);
    setStatus(`${nf(r.total)} objetos`, r.elapsed);
  } catch (e) {
    if (seq === state.seq) { state.items = []; state.total = 0; renderResults(true); setStatus("Error: " + e.message); }
  } finally { state.loading = false; }
  saveUI();
}
const searchSoon = debounce(search, 180);

async function loadMore() {
  if (state.loading || state.items.length >= state.total) return;
  state.loading = true; const seq = state.seq;
  try {
    const r = await api("/api/search?" + params(state.items.length));
    if (seq !== state.seq) return;
    state.items.push(...r.items);
    renderResults(false);
  } finally { state.loading = false; }
}

function row(it, i) {
  return el("tr", { "data-i": i, class: i === state.sel ? "sel" : "", title: it.path },
    el("td", { class: "c-name" }, el("span", { class: "ico" }, icon(it)), it.name, it.kind === "ftp" ? el("span", { class: "badge" }, "FTP") : null),
    el("td", { class: "c-path" }, it.dir),
    el("td", { class: "c-size" }, it.isDir ? "" : human(it.size)),
    el("td", { class: "c-date" }, fmtDate(it.mtime)));
}

function renderResults(reset) {
  const tb = $("#results tbody");
  if (reset) { tb.replaceChildren(); $("#results-wrap").scrollTop = 0; }
  const start = tb.children.length;
  const frag = document.createDocumentFragment();
  for (let i = start; i < state.items.length; i++) frag.append(row(state.items[i], i));
  tb.append(frag);
  $$("#results th").forEach((th) => { th.classList.toggle("sorted", th.dataset.sort === state.sort); th.classList.toggle("desc", state.desc); });
  const empty = $("#empty");
  if (!state.items.length) {
    empty.classList.remove("hidden");
    empty.replaceChildren();
    if (!state.sources.length) empty.append(welcome());
    else empty.append(state.indexing ? "Indexando… los resultados aparecerán enseguida." : "No hay resultados.");
  } else empty.classList.add("hidden");
}

function welcome() {
  const opt = (icon, title, desc, type) =>
    el("button", { class: "opt" + (type === "folder" ? " main" : ""), onclick: () => openSources(type) }, el("span", { class: "t" }, icon, title), el("span", { class: "d" }, desc));
  return el("div", { class: "welcome" },
    el("h2", {}, "Bienvenido a BUSCAR"),
    el("p", {}, "Elige qué quieres indexar. BUSCAR lo recorre una vez (con millones de ficheros puede tardar un rato), guarda el índice en este equipo y a partir de ahí encuentra cualquier fichero al instante mientras escribes."),
    el("div", { class: "add-options" },
      opt("📁", "Carpeta", "Una carpeta de este equipo o de la red, con todas sus subcarpetas.", "folder"),
      opt("💽", "Unidad", "Una unidad completa: C:, D:, un disco USB o una unidad de red.", "drive"),
      opt("🌐", "Servidor FTP", "Un servidor FTP por su nombre o IP, con usuario y contraseña.", "ftp")));
}

/** Panel de progreso grande mientras se indexa y aún no hay resultados que mostrar. */
function renderBusy(st) {
  const box = $("#busy");
  const running = (st || []).filter((x) => x.indexing);
  if (!running.length || state.items.length) { box.classList.add("hidden"); return; }
  box.classList.remove("hidden");
  const x = running[0];
  const src = state.sources.find((s) => s.id === x.id);
  const phase = { leyendo: "Leyendo", ordenando: "Ordenando", guardando: "Guardando" }[x.phase] || "Indexando";
  box.replaceChildren(
    el("div", { class: "spin big" }),
    el("h3", {}, `${phase} ${src ? src.name : ""}…`),
    el("p", { class: "big-num" }, `${nf(x.progress || 0)} elementos`),
    x.current ? el("p", { class: "hint path" }, x.current) : null,
    el("p", { class: "hint" }, "Con unidades muy grandes el primer indexado puede tardar bastante. Puedes cerrar esta pestaña: BUSCAR sigue trabajando y guarda el índice al terminar."),
    el("button", { onclick: () => api(`/api/sources/${x.id}/stop`, { method: "POST" }).then(pollStatus) }, "Detener"));
}

function select(i, scroll = true) {
  if (i < 0 || i >= state.items.length) return;
  const tb = $("#results tbody");
  tb.children[state.sel]?.classList.remove("sel");
  state.sel = i;
  const tr = tb.children[i];
  tr?.classList.add("sel");
  if (scroll) tr?.scrollIntoView({ block: "nearest" });
}
const current = () => state.items[state.sel];

function setStatus(left, elapsed) {
  const idx = state.indexing ? " · indexando…" : "";
  $("#status-left").textContent = left + (elapsed ? `  (${elapsed})` : "") + idx;
}

// ---------- acciones ----------
async function doAction(action, it) {
  if (!it) return;
  if (it.kind === "web") { window.open(it.path, "_blank", "noopener"); return; }
  if (it.kind === "ftp" && action !== "download") { toast("Los elementos FTP solo se pueden descargar", true); return; }
  try {
    if (action === "download") {
      const p = new URLSearchParams({ path: it.path, source: it.source });
      const a = el("a", { href: "/api/download?" + p, download: it.name }); document.body.append(a); a.click(); a.remove();
      return;
    }
    if (action === "execute" && !confirmExec(it)) return;
    await api("/api/action", { method: "POST", body: { action, path: it.path } });
    toast({ open: "Abierto: ", execute: "Ejecutado: ", reveal: "Ubicación abierta: " }[action] + it.name);
  } catch (e) { toast(e.message, true); }
}
function confirmExec(it) {
  return window.confirm(`¿Ejecutar "${it.name}" en el equipo ${state.info?.host || ""}?`);
}

async function showMeta(it, hash = false) {
  if (!it) return;
  const dlg = $("#dlg-meta");
  const body = $("#meta-body");
  body.replaceChildren(el("p", {}, "Leyendo metadatos…"));
  if (!dlg.open) dlg.showModal();
  $("#meta-hash").classList.toggle("hidden", it.kind !== "local" || it.isDir);
  $("#meta-hash").onclick = () => showMeta(it, true);
  try {
    const p = new URLSearchParams({ path: it.path, source: it.source });
    if (hash) p.set("hash", "1");
    const r = await api("/api/meta?" + p);
    body.replaceChildren();
    let group = null, table = null;
    for (const f of r.fields) {
      if (f.group !== group) {
        group = f.group;
        table = el("table", { class: "meta-table" });
        body.append(el("div", { class: "meta-group" }, group), table);
      }
      table.append(el("tr", {}, el("td", {}, f.name), el("td", {}, f.value)));
    }
  } catch (e) { body.replaceChildren(el("p", { class: "error" }, e.message)); }
}

// ---------- menú contextual ----------
function menuItems(it) {
  if (it.kind === "web") return [
    ["Abrir en el navegador", () => window.open(it.path, "_blank", "noopener"), "Intro"],
    ["Abrir la página donde aparece", () => window.open(it.from, "_blank", "noopener")],
    "-",
    ["Copiar URL", () => copy(it.path)],
    ["Copiar nombre", () => copy(it.name)],
  ];
  const local = it.kind === "local";
  return [
    [el("b", {}, "Abrir"), () => doAction("open", it), "Intro", !local],
    ["Ejecutar", () => doAction("execute", it), "", !local || it.isDir],
    ["Abrir ubicación del archivo", () => doAction("reveal", it), "Mayús+Intro", !local],
    ["Descargar", () => doAction("download", it), "", it.isDir],
    "-",
    ["Ver metadatos", () => showMeta(it), "Alt+Intro"],
    "-",
    ["Copiar nombre", () => copy(it.name)],
    ["Copiar ruta completa", () => copy(it.path), "Ctrl+C"],
    ["Copiar ruta de la carpeta", () => copy(it.dir)],
  ];
}
function openMenu(x, y, it) {
  const ctx = $("#ctx");
  ctx.replaceChildren();
  for (const m of menuItems(it)) {
    if (m === "-") { ctx.append(el("li", { class: "sepline", role: "separator" })); continue; }
    const [label, fn, key, disabled] = m;
    const li = el("li", { role: "menuitem", class: disabled ? "disabled" : "", tabindex: "-1" }, el("span", {}, label), key ? el("kbd", {}, key) : null);
    if (!disabled) li.addEventListener("click", () => { closeMenu(); fn(); });
    ctx.append(li);
  }
  ctx.classList.remove("hidden");
  const r = ctx.getBoundingClientRect();
  ctx.style.left = Math.min(x, innerWidth - r.width - 4) + "px";
  ctx.style.top = Math.min(y, innerHeight - r.height - 4) + "px";
  ctx.querySelector("li[role=menuitem]:not(.disabled)")?.focus();
}
function closeMenu() { $("#ctx").classList.add("hidden"); }
document.addEventListener("click", (e) => { if (!$("#ctx").contains(e.target)) closeMenu(); });
document.addEventListener("scroll", closeMenu, true);
$("#ctx").addEventListener("keydown", (e) => {
  const items = $$("#ctx li[role=menuitem]:not(.disabled)");
  const i = items.indexOf(document.activeElement);
  if (e.key === "ArrowDown") { items[(i + 1) % items.length]?.focus(); e.preventDefault(); }
  else if (e.key === "ArrowUp") { items[(i - 1 + items.length) % items.length]?.focus(); e.preventDefault(); }
  else if (e.key === "Enter") { document.activeElement?.click(); e.preventDefault(); }
  else if (e.key === "Escape") { closeMenu(); $("#q").focus(); }
});

// ---------- eventos de la tabla ----------
const tbody = $("#results tbody");
tbody.addEventListener("click", (e) => { const tr = e.target.closest("tr"); if (tr) select(+tr.dataset.i, false); });
tbody.addEventListener("dblclick", (e) => { const tr = e.target.closest("tr"); if (tr) doAction(current().kind === "ftp" ? "download" : "open", current()); });
tbody.addEventListener("contextmenu", (e) => {
  const tr = e.target.closest("tr"); if (!tr) return;
  e.preventDefault(); select(+tr.dataset.i, false); openMenu(e.clientX, e.clientY, current());
});
$("#results-wrap").addEventListener("scroll", (e) => {
  const w = e.target; if (w.scrollTop + w.clientHeight > w.scrollHeight - 400) loadMore();
});
$$("#results th").forEach((th) => th.addEventListener("click", () => {
  if (state.sort === th.dataset.sort) state.desc = !state.desc; else { state.sort = th.dataset.sort; state.desc = th.dataset.sort === "size" || th.dataset.sort === "date"; }
  search();
}));

document.addEventListener("keydown", (e) => {
  if (document.querySelector("dialog[open]") || !$("#ctx").classList.contains("hidden") || state.tab !== "files") return;
  const it = current();
  const inInput = e.target === $("#q");
  if (e.key === "ArrowDown") { select(Math.min(state.sel + 1, state.items.length - 1)); if (state.sel > state.items.length - 30) loadMore(); e.preventDefault(); }
  else if (e.key === "ArrowUp") { select(Math.max(state.sel - 1, 0)); e.preventDefault(); }
  else if (e.key === "PageDown") { select(Math.min(state.sel + 20, state.items.length - 1)); loadMore(); e.preventDefault(); }
  else if (e.key === "PageUp") { select(Math.max(state.sel - 20, 0)); e.preventDefault(); }
  else if (e.key === "Enter" && it) {
    if (e.altKey) showMeta(it);
    else if (e.shiftKey) doAction("reveal", it);
    else doAction(it.kind === "ftp" ? "download" : "open", it);
    e.preventDefault();
  }
  else if ((e.key === "ContextMenu" || (e.key === "F10" && e.shiftKey)) && it) {
    const tr = tbody.children[state.sel]; const r = tr.getBoundingClientRect();
    openMenu(r.left + 40, r.bottom, it); e.preventDefault();
  }
  else if (e.key === "c" && (e.ctrlKey || e.metaKey) && it && (!inInput || $("#q").selectionStart === $("#q").selectionEnd)) { copy(it.path); e.preventDefault(); }
});

// ---------- controles ----------
$("#q").addEventListener("input", searchSoon);
$("#filter").addEventListener("change", search);
$$(".options-row input[type=checkbox]").forEach((c) => c.addEventListener("change", search));

function renderChips() {
  const box = $("#cad-chips");
  box.replaceChildren();
  for (const x of state.cad) {
    box.append(el("span", { class: "chip" + (state.cadOn.has(x) ? " on" : ""), role: "button", tabindex: "0",
      title: "Filtrar por ." + x.toUpperCase(),
      onclick: () => { state.cadOn.has(x) ? state.cadOn.delete(x) : state.cadOn.add(x); renderChips(); search(); },
      onkeydown: (e) => { if (e.key === " " || e.key === "Enter") { e.preventDefault(); e.target.click(); } },
    }, "." + x.toUpperCase()));
  }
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

// Pestañas
$$(".tab").forEach((t) => t.addEventListener("click", () => {
  state.tab = t.dataset.tab;
  $$(".tab").forEach((x) => { x.classList.toggle("active", x === t); x.setAttribute("aria-selected", x === t); });
  $("#tab-files").classList.toggle("hidden", state.tab !== "files");
  $("#tab-web").classList.toggle("hidden", state.tab !== "web");
  $("#q").placeholder = state.tab === "web" ? "Filtrar ficheros enlazados…  (ej.: ext:pdf  o  cad:)" : "Buscar ficheros y carpetas…  (ej.: plano ext:dwg size:>1mb)";
  search();
}));

// Diálogos
$$("dialog [data-close]").forEach((b) => b.addEventListener("click", () => b.closest("dialog").close()));
$$("dialog").forEach((d) => d.addEventListener("close", () => $("#q").focus()));
$("#btn-help").addEventListener("click", () => $("#dlg-help").showModal());
$("#btn-advanced").addEventListener("click", () => $("#dlg-advanced").showModal());
$("#adv-form").addEventListener("submit", (e) => {
  e.preventDefault();
  const f = Object.fromEntries(new FormData(e.target));
  const q = [];
  const quote = (w) => (/\s/.test(w) ? `"${w}"` : w);
  if (f.all.trim()) q.push(...f.all.trim().split(/\s+/));
  if (f.any.trim()) q.push(f.any.trim().split(/\s+/).join("|"));
  if (f.none.trim()) q.push(...f.none.trim().split(/\s+/).map((w) => "!" + w));
  if (f.ext.trim()) q.push("ext:" + f.ext.replace(/[\s,]+/g, ";").replace(/\./g, ""));
  if (f.kind) q.push(f.kind + ":");
  if (f.inpath.trim()) q.push("path:" + quote(f.inpath.trim()));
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
function openSources(type) {
  $("#dlg-sources").showModal(); refreshSources(); loadDrives(); loadAutostart();
  if (typeof type === "string") {
    $(`input[name=stype][value=${type === "ftp" ? "ftp" : "local"}]`).click();
    $("#drive-help").classList.toggle("hidden", type !== "drive");
    (type === "ftp" ? $("#ftp-host") : $("#src-path")).focus();
    $("#src-form").scrollIntoView({ block: "nearest" });
  }
}
async function loadAutostart() {
  try { $("#opt-autostart").checked = (await api("/api/autostart")).enabled; } catch { /* nada */ }
}
$("#opt-autostart").addEventListener("change", async (e) => {
  try { await api("/api/autostart", { method: "POST", body: { enabled: e.target.checked } }); toast(e.target.checked ? "BUSCAR se iniciará al encender el equipo" : "Arranque automático desactivado"); }
  catch (err) { toast(err.message, true); e.target.checked = !e.target.checked; }
});
$("#btn-quit").addEventListener("click", async () => {
  if (!confirm("¿Cerrar BUSCAR? Dejará de indexar y la búsqueda no funcionará hasta que lo vuelvas a abrir.")) return;
  await api("/api/quit", { method: "POST" }).catch(() => {});
  document.body.replaceChildren(el("div", { class: "welcome" }, el("h2", {}, "BUSCAR se ha cerrado"), el("p", {}, "Para volver a usarlo, abre de nuevo el programa BUSCAR.")));
});
$("#btn-sources").addEventListener("click", openSources);

async function refreshSources() {
  const [s, st] = await Promise.all([api("/api/sources"), api("/api/status")]);
  state.sources = s.sources;
  const stat = Object.fromEntries(st.sources.map((x) => [x.id, x]));
  state.indexing = st.sources.some((x) => x.indexing);
  const list = $("#sources-list");
  list.replaceChildren();
  if (!s.sources.length) list.append(el("p", { class: "hint" }, "No hay orígenes. Añade una unidad, una carpeta de red o un servidor FTP."));
  for (const src of s.sources) {
    const x = stat[src.id] || {};
    const where = src.type === "ftp" ? `ftp://${src.host}${src.port && src.port !== 21 ? ":" + src.port : ""}${src.path}` : src.path;
    list.append(el("div", { class: "src" },
      el("div", { class: "name" }, src.type === "ftp" ? "🌐 " : "💽 ", src.name, src.name !== where ? el("span", { class: "count" }, "  " + where) : null),
      el("div", { class: "acts" },
        el("label", { class: "toggle", title: "Activar o desactivar" }, el("input", { type: "checkbox", checked: src.enabled, onchange: (e) => toggleSource(src, e.target.checked) }), "Activo"),
        el("button", { onclick: () => api(`/api/sources/${src.id}/reindex`, { method: "POST" }).then(refreshSources), disabled: !src.enabled }, "Reindexar"),
        el("button", { onclick: () => removeSource(src) }, "Quitar")),
      el("div", { class: "meta" }, x.indexing ? el("span", {}, el("span", { class: "spin" }), ` ${({ leyendo: "Leyendo", ordenando: "Ordenando", guardando: "Guardando" })[x.phase] || "Indexando"}: ${nf(x.progress || 0)} elementos  `,
          el("button", { onclick: () => api(`/api/sources/${src.id}/stop`, { method: "POST" }).then(refreshSources) }, "Detener"), "  ") : null,
        x.lastScan && !x.lastScan.startsWith("0001") ? `${nf(x.files || 0)} ficheros · ${nf(x.folders || 0)} carpetas · última vez ${new Date(x.lastScan).toLocaleString("es-ES")}${x.duration ? ` (tardó ${x.duration})` : ""}` : (src.enabled ? "" : "Desactivado"),
        x.errors ? ` · ${x.errors} sin acceso` : ""),
      x.lastError ? el("div", { class: "err" }, x.lastError) : null));
  }
  if ($("#dlg-sources").open && state.indexing) { clearTimeout(refreshSources.t); refreshSources.t = setTimeout(refreshSources, 1500); }
}
async function toggleSource(src, on) {
  const full = state.sources.find((s) => s.id === src.id);
  await api(`/api/sources/${src.id}`, { method: "PUT", body: { ...full, enabled: on } }).catch((e) => toast(e.message, true));
  refreshSources(); search();
}
async function removeSource(src) {
  if (!confirm(`¿Quitar "${src.name}" del índice? (no se borra ningún fichero)`)) return;
  await api(`/api/sources/${src.id}`, { method: "DELETE" });
  refreshSources(); search();
}
async function loadDrives() {
  const r = await api("/api/drives");
  const box = $("#drive-list");
  box.replaceChildren(...(r.drives || []).map((d) => el("span", { class: "chip", role: "button", tabindex: "0", title: d.path, onclick: () => { $("#src-path").value = d.path; } }, d.label)));
}
$$("input[name=stype]").forEach((r) => r.addEventListener("change", () => {
  const ftp = $("input[name=stype]:checked").value === "ftp";
  $(".src-local").classList.toggle("hidden", ftp);
  $(".src-ftp").classList.toggle("hidden", !ftp);
}));
$("#src-browse").addEventListener("click", () => browse($("#src-path").value));
async function browse(path) {
  const b = $("#browser");
  b.classList.remove("hidden");
  try {
    const r = await api("/api/browse?" + new URLSearchParams({ path: path || "" }));
    b.replaceChildren();
    if (r.drives) {
      for (const d of r.drives) b.append(el("div", { onclick: () => browse(d.path) }, "💽 " + d.label));
      return;
    }
    $("#src-path").value = r.path;
    b.append(el("div", { class: "cur" }, el("span", {}, r.path), el("button", { type: "button", onclick: () => b.classList.add("hidden") }, "Usar esta carpeta")));
    b.append(el("div", { onclick: () => browse(r.parent) }, "⬆️ .."));
    const sep = state.info?.separator || "/";
    for (const d of r.dirs) b.append(el("div", { onclick: () => browse(r.path.endsWith(sep) ? r.path + d : r.path + sep + d) }, "📁 " + d));
  } catch (e) { b.replaceChildren(el("div", { class: "error" }, e.message)); }
}
$("#src-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  const type = $("input[name=stype]:checked").value;
  const body = { type, name: $("#src-name").value, exclude: $("#src-exclude").value.split(";").map((s) => s.trim()).filter(Boolean) };
  if (type === "local") body.path = $("#src-path").value;
  else Object.assign(body, { host: $("#ftp-host").value, port: +$("#ftp-port").value || 21, user: $("#ftp-user").value, password: $("#ftp-pass").value, path: $("#ftp-path").value || "/" });
  $("#src-error").textContent = "";
  try {
    await api("/api/sources", { method: "POST", body });
    e.target.reset(); $("#browser").classList.add("hidden");
    $(".src-local").classList.remove("hidden"); $(".src-ftp").classList.add("hidden");
    refreshSources(); pollStatus();
  } catch (err) { $("#src-error").textContent = err.message; }
});

// Estado de indexado en la barra inferior
async function pollStatus() {
  clearTimeout(pollStatus.t);
  try {
    const st = await api("/api/status");
    const was = state.indexing;
    const run = st.sources.filter((x) => x.indexing);
    state.indexing = run.length > 0;
    let msg = `${nf(state.total)} objetos · ${nf(st.total)} indexados`;
    if (run.length) msg += ` · indexando: ${nf(run.reduce((a, x) => a + (x.progress || 0), 0))} elementos leídos`;
    if (state.tab === "files") setStatus(msg);
    renderBusy(st.sources);
    if (was && !state.indexing) search();
  } catch { /* servicio caído */ setStatus("No hay conexión con el programa BUSCAR. ¿Está en marcha?"); }
  pollStatus.t = setTimeout(pollStatus, state.indexing ? 1000 : 10000);
}

// ---------- web ----------
$("#web-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  stopWebPoll();
  try {
    const r = await api("/api/web/crawl", { method: "POST", body: {
      url: $("#web-url").value, depth: +$("#web-depth").value, maxPages: +$("#web-max").value,
      sameHost: $("#web-same").checked, text: $("#web-text").value } });
    state.webJob = r.id;
    $("#web-stop").classList.remove("hidden");
    pollWeb();
  } catch (err) { toast(err.message, true); }
});
$("#web-stop").addEventListener("click", async () => { if (state.webJob) await api(`/api/web/jobs/${state.webJob}`, { method: "DELETE" }); });
function stopWebPoll() { clearTimeout(state.webTimer); }
async function pollWeb() {
  if (!state.webJob) return;
  try {
    const p = params(); p.delete("sort");
    const j = await api(`/api/web/jobs/${state.webJob}?` + p);
    renderWeb(j);
    if (!j.done) state.webTimer = setTimeout(pollWeb, 1000);
    else $("#web-stop").classList.add("hidden");
  } catch (e) { toast(e.message, true); }
}
function renderWebFiles() { if (state.webJob) { stopWebPoll(); pollWeb(); } }
function renderWeb(j) {
  const text = j.request.text.trim();
  state.webFiles = j.files.map((f) => ({ kind: "web", name: f.name, path: f.url, dir: f.from, from: f.from, ext: f.ext }));
  const tb = $("#web-files tbody");
  tb.replaceChildren(...state.webFiles.map((f, i) => el("tr", { "data-i": i, title: f.path },
    el("td", {}, el("span", { class: "ico" }, icon(f)), el("a", { href: f.path, target: "_blank", rel: "noopener" }, f.name)),
    el("td", {}, f.ext ? f.ext.toUpperCase() : ""),
    el("td", { class: "c-path" }, f.from))));
  $("#web-files-count").textContent = `(${nf(state.webFiles.length)})`;
  let pages = j.pages;
  if (text) pages = [...pages].sort((a, b) => b.matches - a.matches);
  const withText = text ? pages.filter((p) => p.matches > 0).length : null;
  $("#web-pages-count").textContent = `(${nf(j.pages.length)} visitadas${text ? ` · ${withText} con el texto` : ""}${j.done ? "" : " · rastreando…"})`;
  const box = $("#web-pages");
  box.replaceChildren(...pages.filter((p) => !text || p.matches > 0 || p.error).map((p) => el("div", { class: "page" },
    el("div", { class: "t" }, p.title || "(sin título)", p.matches ? el("span", { class: "badge" }, `${p.matches} coincidencias`) : null),
    el("a", { href: p.url, target: "_blank", rel: "noopener" }, p.url),
    p.snippet ? el("div", { class: "s" }, ...highlight(p.snippet, text.split(/\s+/)[0])) : null,
    p.error ? el("div", { class: "e" }, p.error) : null)));
  setStatus(`Web: ${nf(j.visited)} páginas · ${nf(j.files.length)} ficheros${j.error ? " · " + j.error : ""}`);
}
function highlight(s, w) {
  if (!w) return [s];
  const i = s.toLowerCase().indexOf(w.toLowerCase());
  if (i < 0) return [s];
  return [s.slice(0, i), el("mark", {}, s.slice(i, i + w.length)), s.slice(i + w.length)];
}
$("#web-files tbody").addEventListener("contextmenu", (e) => {
  const tr = e.target.closest("tr"); if (!tr) return;
  e.preventDefault(); openMenu(e.clientX, e.clientY, state.webFiles[+tr.dataset.i]);
});

// ---------- arranque ----------
(async function init() {
  try {
    const [info, f, s] = await Promise.all([api("/api/info"), api("/api/filters"), api("/api/sources")]);
    state.info = info; state.cad = f.cad; state.sources = s.sources;
    document.title = `BUSCAR — ${info.host}`;
    $("#filter").replaceChildren(...f.filters.map((x) => el("option", { value: x.id }, x.name)));
    loadUI(); renderChips();
    await search();
    pollStatus();
    if (!s.sources.length) openSources();
  } catch (e) { setStatus("No se puede conectar con el servicio BUSCAR: " + e.message); }
})();
