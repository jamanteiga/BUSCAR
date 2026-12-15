package index

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestScale construye un índice sintético grande y mide memoria y tiempos.
// Se ejecuta solo con BUSCAR_SCALE=<millones>, por ejemplo:
//
//	BUSCAR_SCALE=30 go test -run TestScale -v ./internal/index/
func TestScale(t *testing.T) {
	m, _ := strconv.Atoi(os.Getenv("BUSCAR_SCALE"))
	if m <= 0 {
		t.Skip("define BUSCAR_SCALE=<millones> para ejecutarla")
	}
	n := m * 1_000_000
	var before runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)

	t0 := time.Now()
	b := NewBuilder(`D:\`)
	exts := []string{"ipt", "iam", "dwg", "pdf", "docx", "txt", "sldprt", "jpg", "xlsx", "dgn"}
	const perDir = 30
	tops := make([]Child, 1000)
	for i := range tops {
		tops[i] = Child{Name: fmt.Sprintf("Proyecto %04d", i), IsDir: true}
	}
	top, _ := b.Add(NoParent, tops)
	kids := make([]Child, 0, perDir+1)
	for i := 0; i < n; {
		kids = kids[:0]
		kids = append(kids, Child{Name: fmt.Sprintf("Carpeta %07d", i/perDir), IsDir: true, MTime: 1700000000})
		for k := 0; k < perDir && i < n; k++ {
			kids = append(kids, Child{Name: fmt.Sprintf("Pieza_%08d_rev%d.%s", i, k%4, exts[i%len(exts)]), Size: int64(i % 5000000), MTime: 1600000000 + int64(i)})
			i++
		}
		parent := top + uint32((i/perDir)%1000)
		if _, err := b.Add(parent, kids); err != nil {
			t.Fatal(err)
		}
	}
	tBuild := time.Since(t0)
	t0 = time.Now()
	s := b.Finish()
	tSort := time.Since(t0)
	runtime.GC()
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	mem := after.HeapAlloc - before.HeapAlloc
	t.Logf("%d elementos: construcción %s, ordenación %s, memoria %.0f MB (%.1f bytes/elemento)",
		s.Len(), tBuild.Round(time.Millisecond), tSort.Round(time.Millisecond), float64(mem)/1e6, float64(mem)/float64(s.Len()))

	ix := New(t.TempDir())
	ix.Put("d", s, 0, "", 0)
	for _, q := range strings.Fields(os.Getenv("BUSCAR_Q") + " ") {
		for _, srt := range []string{"name", "size"} {
			t0 = time.Now()
			r, err := ix.Search(q, Options{Limit: 100, Sort: srt})
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("búsqueda %-14q orden %-4s → %9d resultados en %s", q, srt, r.Total, time.Since(t0).Round(time.Millisecond))
		}
	}
	t0 = time.Now()
	r, _ := ix.Search("rev3", Options{Limit: 100, Offset: 200000})
	t.Logf("página siguiente (caché) en %s, %d elementos", time.Since(t0).Round(time.Microsecond), len(r.Items))
	t0 = time.Now()
	if err := ix.SaveSource("d"); err != nil {
		t.Fatal(err)
	}
	t.Logf("guardado en %s", time.Since(t0).Round(time.Millisecond))
	t0 = time.Now()
	ix2 := New(ix.dir)
	if err := ix2.Load([]string{"d"}); err != nil {
		t.Fatal(err)
	}
	t.Logf("cargado en %s (%d elementos)", time.Since(t0).Round(time.Millisecond), ix2.Total())
}
