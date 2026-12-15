package webcrawl

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCrawl(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><head><title>Inicio</title></head><body>
			<a href="/planos/">Planos</a> <a href="/docs/manual.pdf">Manual</a>
			<a href="https://otro.example/x.dwg">externo</a><script>var engranaje=1</script></body></html>`)
	})
	mux.HandleFunc("/planos/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><title>Planos</title><body>Lista de planos del engranaje helicoidal.
			<a href="pieza.ipt">pieza</a> <a href="conjunto.IAM">conjunto</a> <a href="/nivel2.html">más</a></body></html>`)
	})
	mux.HandleFunc("/nivel2.html", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><body><a href="profundo.dwg">x</a></body></html>`)
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()

	j, err := Start("t", Request{URL: ts.URL, Depth: 1, SameHost: true, Text: "engranaje"})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for !j.Snapshot().Done && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	v := j.Snapshot()
	if !v.Done {
		t.Fatal("no terminó")
	}
	if v.Visited != 2 {
		t.Errorf("páginas visitadas = %d, se esperaban 2 (profundidad 1)", v.Visited)
	}
	files := map[string]bool{}
	for _, f := range v.Files {
		files[f.Name] = true
	}
	for _, n := range []string{"manual.pdf", "x.dwg", "pieza.ipt", "conjunto.IAM"} {
		if !files[n] {
			t.Errorf("falta el fichero %s en %v", n, v.Files)
		}
	}
	if files["profundo.dwg"] {
		t.Error("no debería pasar de la profundidad 1")
	}
	hits := 0
	for _, p := range v.Pages {
		if p.Matches > 0 {
			hits++
			if p.Title != "Planos" || p.Snippet == "" {
				t.Errorf("coincidencia inesperada: %+v", p)
			}
		}
	}
	if hits != 1 {
		t.Errorf("páginas con el texto = %d, se esperaba 1 (el texto de <script> no cuenta)", hits)
	}
}
