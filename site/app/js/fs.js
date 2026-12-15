// BUSCAR — orígenes, indexado y almacenamiento en el navegador (IndexedDB).
import { prepare } from "./engine.js";

export const supportsFSA = typeof window !== "undefined" && "showDirectoryPicker" in window;

// ---------- IndexedDB ----------
let dbp = null;
function db() {
  if (!dbp) {
    dbp = new Promise((resolve, reject) => {
      const r = indexedDB.open("buscar", 1);
      r.onupgradeneeded = () => {
        r.result.createObjectStore("sources", { keyPath: "id" });
        r.result.createObjectStore("entries");
      };
      r.onsuccess = () => resolve(r.result);
      r.onerror = () => reject(r.error);
    });
  }
  return dbp;
}
async function tx(store, mode, fn) {
  const d = await db();
  return new Promise((resolve, reject) => {
    const t = d.transaction(store, mode);
    const req = fn(t.objectStore(store));
    t.oncomplete = () => resolve(req && req.result);
    t.onerror = () => reject(t.error);
    t.onabort = () => reject(t.error || new Error("Operación cancelada"));
  });
}
export const listSources = () => tx("sources", "readonly", (s) => s.getAll());
export const putSource = (src) => tx("sources", "readwrite", (s) => s.put(src));
export async function deleteSource(id) {
  await tx("sources", "readwrite", (s) => s.delete(id));
  await tx("entries", "readwrite", (s) => s.delete(id));
}
export async function loadEntries(id) {
  const raw = (await tx("entries", "readonly", (s) => s.get(id))) || [];
  return raw.map((e) => prepare({ src: id, dir: e[0], name: e[1], size: e[2], mtime: e[3], isDir: !!e[4] }));
}
function saveEntries(id, list) {
  // Formato compacto para ocupar menos espacio.
  const raw = list.map((e) => [e.dir, e.name, e.size, e.mtime, e.isDir ? 1 : 0]);
  return tx("entries", "readwrite", (s) => s.put(raw, id));
}

/**
 * Límite de elementos por origen. Por encima, el navegador se queda sin memoria
 * (cada elemento ocupa unos cientos de bytes y el índice entero vive en la pestaña).
 */
export const MAX_ENTRIES = 2_000_000;

export const newId = () => Math.random().toString(36).slice(2, 10);

// ---------- permisos ----------
export async function hasPermission(src) {
  if (src.kind !== "fsa" || !src.handle) return !!sessionFiles.get(src.id);
  return (await src.handle.queryPermission({ mode: "read" })) === "granted";
}
/** Pide permiso de lectura (necesita un clic del usuario). */
export async function requestPermission(src) {
  if (src.kind !== "fsa") return !!sessionFiles.get(src.id);
  if ((await src.handle.queryPermission({ mode: "read" })) === "granted") return true;
  return (await src.handle.requestPermission({ mode: "read" })) === "granted";
}

// ---------- añadir orígenes ----------

/** Elige una carpeta con la API de acceso a ficheros (Chrome, Edge, Opera). */
export async function pickDirectory() {
  const handle = await window.showDirectoryPicker({ id: "buscar", mode: "read" });
  return { id: newId(), kind: "fsa", name: handle.name, handle, added: Date.now() };
}

// Ficheros elegidos con <input webkitdirectory> (cualquier navegador). Solo
// se pueden abrir mientras la página siga abierta.
const sessionFiles = new Map(); // id origen -> Map(ruta -> File)

export function sourceFromFileList(files) {
  const first = files[0];
  const root = first ? first.webkitRelativePath.split("/")[0] : "carpeta";
  return { id: newId(), kind: "files", name: root, added: Date.now(), files };
}

// ---------- indexado ----------

/**
 * Indexa un origen. onProgress({files, folders, path}) se llama de vez en cuando.
 * Devuelve las entradas preparadas. signal permite cancelar.
 */
export async function indexSource(src, { onProgress, signal } = {}) {
  const list = [];
  let errors = 0, lastError = "", truncated = false;
  const report = throttle((path) => onProgress && onProgress({ files: list.length, path, errors }), 150);

  if (src.kind === "fsa") {
    if (!(await requestPermission(src))) throw new Error("No hay permiso para leer la carpeta");
    // Recorrido con varias carpetas en paralelo: un trabajador termina cuando
    // la cola está vacía y ningún otro sigue leyendo (que podría añadir más).
    const queue = [{ h: src.handle, path: src.handle.name }];
    let active = 0;
    const worker = async () => {
      for (;;) {
        if (signal && signal.aborted) throw new DOMException("Cancelado", "AbortError");
        if (list.length >= MAX_ENTRIES) { truncated = true; queue.length = 0; }
        if (!queue.length) {
          if (!active) return;
          await new Promise((r) => setTimeout(r, 5));
          continue;
        }
        const { h, path } = queue.shift();
        active++;
        try {
          const files = [];
          try {
            for await (const child of h.values()) {
              if (child.kind === "directory") {
                list.push({ src: src.id, dir: path, name: child.name, size: 0, mtime: 0, isDir: true });
                queue.push({ h: child, path: path + "/" + child.name });
              } else files.push(child);
            }
          } catch (err) { errors++; lastError = `${path}: ${err.message}`; }
          for (let i = 0; i < files.length; i += 32) {
            await Promise.all(files.slice(i, i + 32).map(async (fh) => {
              try {
                const f = await fh.getFile();
                list.push({ src: src.id, dir: path, name: fh.name, size: f.size, mtime: f.lastModified, isDir: false });
              } catch (err) { errors++; lastError = `${path}/${fh.name}: ${err.message}`; }
            }));
          }
          report(path);
        } finally { active--; }
      }
    };
    await Promise.all(Array.from({ length: 8 }, worker));
  } else {
    // Por partes, cediendo el control al navegador para que la página no se congele.
    const map = new Map();
    const dirs = new Set();
    const all = src.files;
    let lastYield = performance.now();
    const n = Math.min(all.length, MAX_ENTRIES);
    if (all.length > MAX_ENTRIES) truncated = true;
    for (let k = 0; k < n; k++) {
      const f = all[k];
      const parts = f.webkitRelativePath.split("/");
      const name = parts.pop();
      const dir = parts.join("/");
      for (let i = 1; i < parts.length; i++) {
        const d = parts.slice(0, i + 1).join("/");
        if (!dirs.has(d)) { dirs.add(d); list.push({ src: src.id, dir: parts.slice(0, i).join("/"), name: parts[i], size: 0, mtime: 0, isDir: true }); }
      }
      list.push({ src: src.id, dir, name, size: f.size, mtime: f.lastModified, isDir: false });
      map.set(dir + "/" + name, f);
      // Leer el tamaño y la fecha de cada fichero es lento (el navegador consulta
      // el disco), así que se cede el control cada ~40 ms.
      if ((k & 63) === 63 && performance.now() - lastYield > 40) {
        if (signal && signal.aborted) throw new DOMException("Cancelado", "AbortError");
        onProgress && onProgress({ files: list.length, path: dir, errors, total: all.length, done: k + 1 });
        await new Promise((r) => setTimeout(r, 0));
        lastYield = performance.now();
      }
    }
    sessionFiles.set(src.id, map);
  }

  onProgress && onProgress({ files: list.length, path: "", errors, phase: "save" });
  await new Promise((r) => setTimeout(r, 0));
  const files = list.filter((e) => !e.isDir).length;
  if (truncated) lastError = `Se alcanzó el límite de ${MAX_ENTRIES.toLocaleString("es-ES")} elementos: solo se ha indexado una parte. Elige carpetas más pequeñas.`;
  src.stats = { files, folders: list.length - files, lastScan: Date.now(), errors, lastError, truncated };
  const stored = { ...src };
  delete stored.files; // los File no se guardan
  await putSource(stored);
  await saveEntries(src.id, list);
  return list.map(prepare);
}

function throttle(fn, ms) {
  let last = 0;
  return (...a) => { const t = Date.now(); if (t - last > ms) { last = t; fn(...a); } };
}

// ---------- acceso a un fichero indexado ----------

/** Devuelve el File de una entrada (pide permiso si hace falta). */
export async function getFile(src, entry) {
  const rel = entry.dir ? entry.dir + "/" + entry.name : entry.name;
  if (src.kind !== "fsa") {
    const f = sessionFiles.get(src.id)?.get(rel);
    if (!f) throw new Error("Esta carpeta se añadió sin acceso permanente: vuelve a elegirla en Orígenes para abrir sus ficheros.");
    return f;
  }
  if (!(await requestPermission(src))) throw new Error("Permiso de lectura denegado");
  const parts = rel.split("/").slice(1); // el primer segmento es la carpeta raíz
  let h = src.handle;
  const name = parts.pop();
  for (const p of parts) h = await h.getDirectoryHandle(p);
  return (await h.getFileHandle(name)).getFile();
}

/** Cuenta el contenido directo de una carpeta indexada. */
export function folderStats(entries, entry) {
  const path = entry.dir ? entry.dir + "/" + entry.name : entry.name;
  let files = 0, folders = 0, size = 0, deep = 0;
  for (const e of entries) {
    if (e.src !== entry.src) continue;
    if (e.dir === path) { if (e.isDir) folders++; else files++; }
    if (!e.isDir && (e.dir === path || e.dir.startsWith(path + "/"))) { size += e.size; deep++; }
  }
  return { files, folders, size, deep };
}
