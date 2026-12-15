package index

import (
	"testing"
	"time"
)

func sample() *Index {
	ix := New(".")
	now := time.Now().Unix()
	ix.Replace("a", []Entry{
		{Dir: "/proj/motor", Name: "Eje principal.ipt", Size: 2 << 20, MTime: now},
		{Dir: "/proj/motor", Name: "Motor.iam", Size: 5 << 20, MTime: now},
		{Dir: "/proj/planos", Name: "Plano-01.DWG", Size: 300 << 10, MTime: 1700000000},
		{Dir: "/proj/planos", Name: "plano-02.dgn", Size: 10, MTime: 1700000000},
		{Dir: "/proj", Name: "planos", IsDir: true, MTime: now},
		{Dir: "/proj/docs", Name: "informe final.pdf", Size: 1 << 10, MTime: now},
		{Dir: "/proj/sw", Name: "Soporte.SLDPRT", Size: 4 << 20, MTime: now},
	}, 0, "")
	return ix
}

func names(t *testing.T, ix *Index, q string, opt Options) []string {
	t.Helper()
	r, err := ix.Search(q, opt)
	if err != nil {
		t.Fatalf("%q: %v", q, err)
	}
	var out []string
	for _, e := range r.Items {
		out = append(out, e.Name)
	}
	return out
}

func TestSearch(t *testing.T) {
	ix := sample()
	cases := []struct {
		q    string
		opt  Options
		want int
	}{
		{"", Options{}, 7},
		{"plano", Options{}, 3},
		{"plano !dgn", Options{}, 2},
		{"motor|soporte", Options{}, 2},
		{"ext:dwg;dgn", Options{}, 2},
		{"cad:", Options{}, 5},
		{FilterQuery("cad"), Options{}, 5},
		{"folder:", Options{}, 1},
		{"file: plano", Options{}, 2},
		{"*.ipt", Options{}, 1},
		{"plano-0?.*", Options{}, 2},
		{"size:>1mb", Options{}, 3},
		{"size:100kb..1mb", Options{}, 1},
		{"dm:hoy", Options{}, 5},
		{"dm:<2024-01-01", Options{}, 2},
		{`"informe final"`, Options{}, 1},
		{"path:motor", Options{}, 2},
		{"motor", Options{MatchPath: true}, 2},
		{"Plano", Options{MatchCase: true}, 1},
		{"plano", Options{WholeWord: true}, 2},
		{`^plano-\d+`, Options{Regex: true}, 2},
		{"/proj/docs", Options{}, 1},
		{`\proj\docs`, Options{}, 1},
	}
	for _, c := range cases {
		got := names(t, ix, c.q, c.opt)
		if len(got) != c.want {
			t.Errorf("%q %+v: got %d %v, want %d", c.q, c.opt, len(got), got, c.want)
		}
	}
}

func TestSortAndPaging(t *testing.T) {
	ix := sample()
	got := names(t, ix, "", Options{Sort: "size", Desc: true, Limit: 2})
	if len(got) != 2 || got[0] != "Motor.iam" || got[1] != "Soporte.SLDPRT" {
		t.Fatalf("orden por tamaño: %v", got)
	}
	got = names(t, ix, "", Options{Limit: 1})
	if got[0] != "planos" {
		t.Fatalf("las carpetas primero: %v", got)
	}
}

func TestGlob(t *testing.T) {
	for _, c := range []struct {
		name, pat string
		want      bool
	}{
		{"Plano-01.DWG", "*.dwg", true}, {"plano-01.dwg", "plano-0?.*", true}, {"Diseño.ipt", "dise?o.ipt", true},
		{"a.ipt", "*.iam", false}, {"abc", "a*c", true}, {"abc", "a*b", false}, {"aXbXc", "*x*x*", true}, {"", "*", true},
	} {
		if got := globFold(c.name, c.pat); got != c.want {
			t.Errorf("globFold(%q, %q) = %v", c.name, c.pat, got)
		}
	}
}

func TestBadRegex(t *testing.T) {
	if _, err := sample().Search("(", Options{Regex: true}); err == nil {
		t.Fatal("se esperaba error")
	}
}

func TestSaveLoad(t *testing.T) {
	dir := t.TempDir()
	ix := New(dir)
	ix.Replace("x", []Entry{{Dir: "/a", Name: "B.txt", Size: 3}}, 0, "")
	if err := ix.SaveSource("x"); err != nil {
		t.Fatal(err)
	}
	ix2 := New(dir)
	if err := ix2.Load([]string{"x"}); err != nil {
		t.Fatal(err)
	}
	if got := names(t, ix2, "b.txt", Options{}); len(got) != 1 {
		t.Fatalf("tras cargar: %v", got)
	}
}
