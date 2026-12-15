import { test } from "node:test";
import assert from "node:assert/strict";
import { search, prepare, filterQuery, parseSize } from "../site/app/js/engine.js";

const now = Date.now();
const old = new Date(2023, 10, 14).getTime();
const entries = [
  { dir: "proj/motor", name: "Eje principal.ipt", size: 2 << 20, mtime: now },
  { dir: "proj/motor", name: "Motor.iam", size: 5 << 20, mtime: now },
  { dir: "proj/planos", name: "Plano-01.DWG", size: 300 << 10, mtime: old },
  { dir: "proj/planos", name: "plano-02.dgn", size: 10, mtime: old },
  { dir: "proj", name: "planos", isDir: true, size: 0, mtime: now },
  { dir: "proj/docs", name: "informe final.pdf", size: 1 << 10, mtime: now },
  { dir: "proj/sw", name: "Soporte.SLDPRT", size: 4 << 20, mtime: now },
].map((e) => prepare({ src: "a", ...e }));

const cases = [
  ["", {}, 7],
  ["plano", {}, 3],
  ["plano !dgn", {}, 2],
  ["motor|soporte", {}, 2],
  ["ext:dwg;dgn", {}, 2],
  ["cad:", {}, 5],
  [filterQuery("cad"), {}, 5],
  ["folder:", {}, 1],
  ["file: plano", {}, 2],
  ["*.ipt", {}, 1],
  ["plano-0?.*", {}, 2],
  ["size:>1mb", {}, 3],
  ["size:100kb..1mb", {}, 1],
  ["dm:hoy", {}, 5],
  ["dm:<2024-01-01", {}, 2],
  ["dm:2023-11-14", {}, 2],
  ['"informe final"', {}, 1],
  ["path:motor", {}, 2],
  ["motor", { matchPath: true }, 2],
  ["Plano", { matchCase: true }, 1],
  ["plano", { wholeWord: true }, 2],
  ["^plano-\\d+", { regex: true }, 2],
  ["proj/docs", {}, 1],
  ["proj\\docs", {}, 1],
];

for (const [q, opt, want] of cases) {
  test(`consulta ${JSON.stringify(q)} ${JSON.stringify(opt)}`, () => {
    const r = search(entries, q, opt);
    assert.equal(r.total, want, r.items.map((e) => e.name).join(", "));
  });
}

test("orden por tamaño descendente y carpetas primero", () => {
  assert.deepEqual(search(entries, "", { sort: "size", desc: true }).items.slice(0, 2).map((e) => e.name), ["Motor.iam", "Soporte.SLDPRT"]);
  assert.equal(search(entries, "", {}).items[0].name, "planos");
});

test("errores claros", () => {
  assert.throws(() => search(entries, "(", { regex: true }), /Expresión no válida/);
  assert.throws(() => search(entries, "size:>muchos", {}), /Tamaño no válido/);
});

test("tamaños", () => {
  assert.equal(parseSize("1,5 MB"), 1572864);
  assert.equal(parseSize("300"), 300);
});
