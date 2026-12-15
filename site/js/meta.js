// BUSCAR — metadatos de solo lectura de un fichero (nunca se modifica).

const CAD_NAMES = {
  ipt: "Pieza de Autodesk Inventor", iam: "Ensamblaje de Autodesk Inventor", idw: "Plano de Autodesk Inventor",
  ipj: "Proyecto de Autodesk Inventor", drw: "Plano CAD (DRW)", dwg: "Dibujo AutoCAD (DWG)",
  dgn: "Diseño MicroStation (DGN)", sldprt: "Pieza de SolidWorks", sldasm: "Ensamblaje de SolidWorks",
  slddrw: "Plano de SolidWorks",
};

export function human(n) {
  if (n < 1024) return n + " B";
  const u = ["KB", "MB", "GB", "TB", "PB"];
  let i = -1;
  do { n /= 1024; i++; } while (n >= 1024 && i < u.length - 1);
  return n.toLocaleString("es-ES", { maximumFractionDigits: 1 }) + " " + u[i];
}
export const fmtDate = (ms) => (ms ? new Date(ms).toLocaleString("es-ES") : "");

/** Firma (primeros bytes) para identificar el formato real. */
function signature(b) {
  const hex = [...b.slice(0, 8)].map((x) => x.toString(16).padStart(2, "0")).join("");
  const ascii = String.fromCharCode(...b.slice(0, 8));
  if (hex.startsWith("d0cf11e0a1b11ae1")) return "Documento compuesto OLE2 (Office antiguo, Inventor, SolidWorks…)";
  if (hex.startsWith("504b0304")) return "Archivo ZIP (o formato basado en ZIP: Office, etc.)";
  if (ascii.startsWith("%PDF")) return "PDF " + String.fromCharCode(...b.slice(5, 8));
  if (ascii.startsWith("AC10")) return "AutoCAD DWG, versión " + ascii.slice(0, 6);
  if (hex.startsWith("89504e47")) return "Imagen PNG";
  if (hex.startsWith("ffd8ff")) return "Imagen JPEG";
  if (ascii.startsWith("GIF8")) return "Imagen GIF";
  if (ascii.startsWith("MZ")) return "Ejecutable de Windows";
  if (hex.startsWith("7f454c46")) return "Ejecutable ELF (Linux/Unix)";
  if (ascii.startsWith("Rar!")) return "Archivo RAR";
  if (hex.startsWith("377abcaf")) return "Archivo 7-Zip";
  return "";
}

/**
 * Lee los metadatos de un File. Devuelve una lista de { group, name, value }.
 * withHash: calcula SHA-1 y SHA-256 (lee el fichero entero).
 */
export async function readMeta(file, entry, sourceName, withHash = false) {
  const out = [];
  const add = (group, name, value) => { if (value !== undefined && value !== null && value !== "") out.push({ group, name, value: String(value) }); };
  const ext = entry.ext;
  add("General", "Nombre", entry.name);
  add("General", "Carpeta", entry.dir);
  add("General", "Origen", sourceName);
  add("General", "Extensión", ext ? "." + ext : "");
  add("General", "Tipo", CAD_NAMES[ext] || file.type || "Desconocido");
  add("General", "Tamaño", `${human(file.size)} (${file.size.toLocaleString("es-ES")} bytes)`);
  add("Fechas", "Modificado", fmtDate(file.lastModified));
  add("Fechas", "Indexado como", fmtDate(entry.mtime));

  const head = new Uint8Array(await file.slice(0, 16).arrayBuffer());
  add("Contenido", "Formato detectado", signature(head));
  add("Contenido", "Primeros bytes", [...head].map((x) => x.toString(16).padStart(2, "0")).join(" "));

  if (file.type.startsWith("image/") || /^(png|jpe?g|gif|bmp|webp|ico|avif)$/.test(ext)) {
    try {
      const bmp = await createImageBitmap(file);
      add("Imagen", "Dimensiones", `${bmp.width} × ${bmp.height} píxeles`);
      add("Imagen", "Megapíxeles", (bmp.width * bmp.height / 1e6).toFixed(1));
      bmp.close();
    } catch { /* no decodificable */ }
  }
  if (/^(docx|docm|xlsx|xlsm|pptx|pptm|dotx|xltx|potx|vsdx)$/.test(ext)) {
    for (const f of await officeProps(file)) out.push(f);
  }
  if (ext === "pdf") {
    for (const f of await pdfInfo(file)) out.push(f);
  }
  if (withHash) {
    const buf = await file.arrayBuffer();
    for (const alg of ["SHA-1", "SHA-256"]) {
      const h = await crypto.subtle.digest(alg, buf);
      add("Huellas", alg, [...new Uint8Array(h)].map((x) => x.toString(16).padStart(2, "0")).join(""));
    }
  }
  return out;
}

// ---------- propiedades de Office (docProps/core.xml y app.xml dentro del ZIP) ----------
const OFFICE_LABELS = {
  title: "Título", subject: "Asunto", creator: "Autor", keywords: "Palabras clave", description: "Descripción",
  lastModifiedBy: "Modificado por", revision: "Revisión", created: "Creado", modified: "Modificado",
  category: "Categoría", Application: "Aplicación", Company: "Empresa", Pages: "Páginas", Words: "Palabras",
  Slides: "Diapositivas", TotalTime: "Tiempo de edición (min)", AppVersion: "Versión de la aplicación",
  Manager: "Responsable", lastPrinted: "Última impresión", contentStatus: "Estado",
};

async function officeProps(file) {
  const out = [];
  try {
    for (const name of ["docProps/core.xml", "docProps/app.xml"]) {
      const xml = await readZipEntry(file, name);
      if (!xml) continue;
      const doc = new DOMParser().parseFromString(xml, "application/xml");
      for (const el of doc.documentElement.children) {
        const v = el.textContent.trim();
        if (v && !el.children.length) out.push({ group: "Documento", name: OFFICE_LABELS[el.localName] || el.localName, value: v });
      }
    }
  } catch { /* ZIP no válido */ }
  return out;
}

/** Lee un fichero de un ZIP (solo almacenado o deflate) usando el directorio central. */
export async function readZipEntry(file, wanted) {
  const tailLen = Math.min(file.size, 65557);
  const tail = new DataView(await file.slice(file.size - tailLen).arrayBuffer());
  let eocd = -1;
  for (let i = tailLen - 22; i >= 0; i--) if (tail.getUint32(i, true) === 0x06054b50) { eocd = i; break; }
  if (eocd < 0) return null;
  const cdSize = tail.getUint32(eocd + 12, true), cdOff = tail.getUint32(eocd + 16, true);
  const cd = new DataView(await file.slice(cdOff, cdOff + cdSize).arrayBuffer());
  const dec = new TextDecoder();
  for (let p = 0; p + 46 <= cd.byteLength && cd.getUint32(p, true) === 0x02014b50;) {
    const method = cd.getUint16(p + 10, true), csize = cd.getUint32(p + 20, true);
    const nlen = cd.getUint16(p + 28, true), xlen = cd.getUint16(p + 30, true), clen = cd.getUint16(p + 32, true);
    const loff = cd.getUint32(p + 42, true);
    const name = dec.decode(new Uint8Array(cd.buffer, cd.byteOffset + p + 46, nlen));
    if (name === wanted) {
      const lh = new DataView(await file.slice(loff, loff + 30).arrayBuffer());
      const start = loff + 30 + lh.getUint16(26, true) + lh.getUint16(28, true);
      const data = file.slice(start, start + csize);
      if (method === 0) return await data.text();
      if (method === 8) return await new Response(data.stream().pipeThrough(new DecompressionStream("deflate-raw"))).text();
      return null;
    }
    p += 46 + nlen + xlen + clen;
  }
  return null;
}

// ---------- PDF: versión y diccionario /Info básico ----------
async function pdfInfo(file) {
  const out = [];
  const tail = await file.slice(Math.max(0, file.size - 4096)).text();
  const head = await file.slice(0, 1024).text();
  const v = /%PDF-(\d\.\d)/.exec(head);
  if (v) out.push({ group: "PDF", name: "Versión", value: v[1] });
  const sample = await file.slice(0, Math.min(file.size, 4 << 20)).text();
  const pages = /\/Type\s*\/Pages[^>]*?\/Count\s+(\d+)/.exec(sample);
  if (pages) out.push({ group: "PDF", name: "Páginas", value: pages[1] });
  if (/\/Encrypt/.test(tail)) out.push({ group: "PDF", name: "Cifrado", value: "Sí" });
  for (const [k, label] of [["Title", "Título"], ["Author", "Autor"], ["Creator", "Creado con"], ["Producer", "Generado por"], ["CreationDate", "Fecha de creación"], ["ModDate", "Fecha de modificación"]]) {
    const m = new RegExp(`/${k}\\s*\\(([^)]{1,200})\\)`).exec(sample);
    if (m) out.push({ group: "PDF", name: label, value: m[1] });
  }
  return out;
}
