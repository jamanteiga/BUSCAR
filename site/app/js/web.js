// BUSCAR — rastreo de un sitio web desde el navegador.
// El navegador solo puede leer páginas de otros sitios si estos lo permiten (CORS).

const PAGE_EXT = new Set(["", "html", "htm", "php", "asp", "aspx", "jsp", "cfm", "shtml", "xhtml", "cgi", "pl"]);

const extOf = (path) => {
  const b = path.split("/").pop();
  const i = b.lastIndexOf(".");
  return i > 0 ? b.slice(i + 1).toLowerCase() : "";
};

export function normalizeURL(input) {
  let s = input.trim();
  if (!/^[a-z]+:\/\//i.test(s)) s = (location.protocol === "https:" ? "https://" : "http://") + s;
  const u = new URL(s);
  if (u.protocol !== "http:" && u.protocol !== "https:") throw new Error("Solo se admiten direcciones http o https");
  return u;
}

/**
 * Rastrea desde req.url hasta req.depth niveles.
 * onUpdate(state) se llama con { pages, files, visited, done, error }.
 */
export async function crawl(req, onUpdate, signal) {
  const start = normalizeURL(req.url);
  const maxPages = Math.min(Math.max(req.maxPages || 100, 1), 1000);
  const depth = Math.min(Math.max(req.depth || 0, 0), 10);
  const terms = (req.text || "").toLowerCase().split(/\s+/).filter(Boolean);
  const st = { pages: [], files: [], visited: 0, done: false, error: "" };
  const seenFile = new Set();
  const seen = new Set([start.href]);
  let level = [start];
  const addFile = (u, from) => {
    if (seenFile.has(u.href)) return;
    seenFile.add(u.href);
    let name = decodeURIComponent(u.pathname.split("/").pop() || u.hostname);
    st.files.push({ url: u.href, name, ext: extOf(u.pathname), from });
  };
  // Mixed content: una página https no puede pedir http.
  if (location.protocol === "https:" && start.protocol === "http:") {
    st.error = "Esta página se sirve por https y el navegador bloquea las direcciones http. Prueba con https:// si el sitio lo admite.";
  }

  for (let d = 0; level.length && d <= depth && !signal.aborted; d++) {
    const next = [];
    const batch = level.slice(0, Math.max(0, maxPages - st.visited));
    st.visited += batch.length;
    await Promise.all(batch.map(async (u) => {
      const page = { url: u.href, title: "", depth: d, matches: 0, snippet: "", error: "" };
      st.pages.push(page);
      try {
        const r = await fetch(u.href, { signal, mode: "cors", credentials: "omit", redirect: "follow" });
        if (!r.ok) throw new Error(`${r.status} ${r.statusText}`);
        const ct = r.headers.get("content-type") || "";
        if (ct && !ct.includes("html")) { addFile(u, u.href); page.error = `No es una página (${ct})`; return; }
        const html = await r.text();
        const doc = new DOMParser().parseFromString(html, "text/html");
        const base = new URL(r.url || u.href);
        page.title = doc.title.trim();
        for (const el of doc.querySelectorAll("a[href], area[href], img[src], iframe[src], embed[src], source[src]")) {
          let l;
          try { l = new URL(el.getAttribute("href") || el.getAttribute("src"), base); } catch { continue; }
          if (!/^(https?|ftp):$/.test(l.protocol)) continue;
          l.hash = "";
          const isLink = el.tagName === "A" || el.tagName === "AREA" || el.tagName === "IFRAME";
          if (l.protocol === "ftp:" || !isLink || !PAGE_EXT.has(extOf(l.pathname))) addFile(l, u.href);
          else if (d < depth && (!req.sameHost || l.host === start.host) && !seen.has(l.href)) { seen.add(l.href); next.push(l); }
        }
        if (terms.length) {
          doc.querySelectorAll("script,style,noscript").forEach((n) => n.remove());
          const text = (doc.body ? doc.body.textContent : "").replace(/\s+/g, " ");
          const lower = text.toLowerCase();
          let total = 0, all = true;
          for (const t of terms) { const c = lower.split(t).length - 1; if (!c) all = false; total += c; }
          if (all) {
            page.matches = total;
            const i = lower.indexOf(terms[0]);
            page.snippet = (i > 80 ? "…" : "") + text.slice(Math.max(0, i - 80), i + terms[0].length + 80) + "…";
          }
        }
      } catch (err) {
        if (err.name === "AbortError") return;
        page.error = err instanceof TypeError
          ? "El sitio no permite que otras webs lean su contenido (CORS) o no responde"
          : err.message;
      }
      onUpdate({ ...st });
    }));
    level = next;
  }
  st.done = true;
  onUpdate({ ...st });
  return st;
}
