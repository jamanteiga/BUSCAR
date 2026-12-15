package index

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Options son las opciones de búsqueda (equivalentes al menú "Buscar").
type Options struct {
	MatchCase bool
	MatchPath bool // comparar con la ruta completa en vez del nombre
	WholeWord bool
	Regex     bool
	Sources   []string // limitar a estos orígenes (vacío = todos)
	Sort      string   // name | path | size | date | ext
	Desc      bool
	Offset    int
	Limit     int
}

// Result es la respuesta a una búsqueda.
type Result struct {
	Total   int     `json:"total"`
	Items   []Entry `json:"-"`
	Elapsed string  `json:"elapsed"`
}

// Filters predefinidos (equivalente al menú "Filtros"). La clave es el ID.
var Filters = []Filter{
	{ID: "all", Name: "Todo", Query: ""},
	{ID: "audio", Name: "Audio", Query: "ext:aac;ac3;aif;aifc;aiff;au;cda;dts;fla;flac;it;m1a;m2a;m3u;m4a;mid;midi;mka;mod;mp2;mp3;mpa;ogg;opus;ra;rmi;spc;snd;umx;voc;wav;wma;xm"},
	{ID: "compressed", Name: "Comprimido", Query: "ext:7z;ace;arj;bz2;cab;gz;gzip;jar;r00;r01;r02;rar;tar;tgz;txz;xz;z;zip;zst"},
	{ID: "document", Name: "Documento", Query: "ext:c;chm;cpp;csv;cxx;doc;docm;docx;dot;dotm;dotx;h;hpp;htm;html;hxx;ini;java;js;json;lua;md;mht;mhtml;odp;ods;odt;pdf;potx;potm;ppam;ppsm;ppsx;pps;ppt;pptm;pptx;py;rtf;sldm;sldx;thmx;txt;vsd;wpd;wps;wri;xlam;xls;xlsb;xlsm;xlsx;xltm;xltx;xml;yaml;yml"},
	{ID: "executable", Name: "Ejecutable", Query: "ext:app;bat;cmd;com;exe;msi;msix;ps1;sh;appimage;run;bin;command"},
	{ID: "folder", Name: "Carpeta", Query: "folder:"},
	{ID: "picture", Name: "Imagen", Query: "ext:ani;bmp;gif;ico;jpe;jpeg;jpg;pcx;png;psd;tga;tif;tiff;webp;wmf;svg;heic;raw;cr2;nef"},
	{ID: "video", Name: "Vídeo", Query: "ext:3g2;3gp;3gp2;3gpp;amr;amv;asf;avi;bdmv;bik;d2v;divx;drc;dsa;dsm;dss;dsv;evo;f4v;flc;fli;flic;flv;hdmov;ifo;ivf;m1v;m2p;m2t;m2ts;m2v;m4b;m4p;m4v;mkv;mp2v;mp4;mp4v;mpe;mpeg;mpg;mpls;mpv2;mpv4;mov;mts;ogm;ogv;pss;pva;qt;ram;ratdvd;rm;rmm;rmvb;roq;rpm;smil;smk;swf;tp;tpr;ts;vob;vp6;webm;wm;wmp;wmv"},
	{ID: "cad", Name: "CAD", Query: "ext:" + strings.Join(CADExtensions, ";")},
}

// CADExtensions son los formatos CAD pedidos expresamente.
var CADExtensions = []string{"ipt", "iam", "drw", "dwg", "dgn", "sldprt", "sldasm", "slddrw", "ipj"}

// Filter es un filtro predefinido.
type Filter struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Query string `json:"query"`
}

// FilterQuery devuelve la consulta de un filtro por ID.
func FilterQuery(id string) string {
	for _, f := range Filters {
		if f.ID == id {
			return f.Query
		}
	}
	return ""
}

type matcher func(e *Entry, full string) bool

type term struct {
	neg bool
	alt []matcher // OR
}

// Compile traduce una consulta a una función de coincidencia.
func Compile(q string, opt Options) (func(e *Entry) bool, error) {
	toks := tokenize(q)
	var terms []term
	for _, tk := range toks {
		t := term{}
		if strings.HasPrefix(tk, "!") && len(tk) > 1 {
			t.neg = true
			tk = tk[1:]
		}
		for _, part := range splitOr(tk) {
			m, err := compileTerm(part, opt)
			if err != nil {
				return nil, err
			}
			if m != nil {
				t.alt = append(t.alt, m)
			}
		}
		if len(t.alt) > 0 {
			terms = append(terms, t)
		}
	}
	needFull := opt.MatchPath || strings.Contains(q, "path:") || strings.Contains(q, `\`) || strings.Contains(q, "/")
	return func(e *Entry) bool {
		full := ""
		if needFull {
			full = e.Path()
		}
		for _, t := range terms {
			ok := false
			for _, m := range t.alt {
				if m(e, full) {
					ok = true
					break
				}
			}
			if ok == t.neg {
				return false
			}
		}
		return true
	}, nil
}

// tokenize separa por espacios respetando comillas.
func tokenize(q string) []string {
	var out []string
	var b strings.Builder
	inQ := false
	for _, r := range q {
		switch {
		case r == '"':
			inQ = !inQ
			b.WriteRune(r)
		case unicode.IsSpace(r) && !inQ:
			if b.Len() > 0 {
				out = append(out, b.String())
				b.Reset()
			}
		default:
			b.WriteRune(r)
		}
	}
	if b.Len() > 0 {
		out = append(out, b.String())
	}
	return out
}

func splitOr(tk string) []string {
	var out []string
	var b strings.Builder
	inQ := false
	for _, r := range tk {
		if r == '"' {
			inQ = !inQ
			continue
		}
		if r == '|' && !inQ {
			out = append(out, b.String())
			b.Reset()
			continue
		}
		b.WriteRune(r)
	}
	return append(out, b.String())
}

func compileTerm(s string, opt Options) (matcher, error) {
	if s == "" {
		return nil, nil
	}
	if i := strings.IndexByte(s, ':'); i > 0 {
		key, val := strings.ToLower(s[:i]), s[i+1:]
		switch key {
		case "ext":
			set := map[string]bool{}
			for _, x := range strings.Split(val, ";") {
				x = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(x), "."))
				if x != "" {
					set[x] = true
				}
			}
			return func(e *Entry, _ string) bool { return set[e.Ext()] }, nil
		case "file":
			inner, err := compileTerm(val, opt)
			return func(e *Entry, f string) bool { return !e.IsDir && (inner == nil || inner(e, f)) }, err
		case "folder":
			inner, err := compileTerm(val, opt)
			return func(e *Entry, f string) bool { return e.IsDir && (inner == nil || inner(e, f)) }, err
		case "path":
			o := opt
			o.MatchPath = true
			return compileText(val, o)
		case "case":
			o := opt
			o.MatchCase = true
			return compileText(val, o)
		case "regex":
			o := opt
			o.Regex = true
			return compileText(val, o)
		case "size":
			return compileSize(val)
		case "dm", "datemodified":
			return compileDate(val)
		case "source":
			return func(e *Entry, _ string) bool { return strings.EqualFold(e.Source, val) }, nil
		case "cad":
			return compileTerm("ext:"+strings.Join(CADExtensions, ";"), opt)
		}
		// En Windows "C:" o "C:\..." es una ruta, no un modificador: seguir como texto.
	}
	return compileText(s, opt)
}

func compileText(s string, opt Options) (matcher, error) {
	if s == "" {
		return nil, nil
	}
	// Un texto con separadores de carpeta se compara con la ruta completa
	// (salvo en expresiones regulares, donde \ es un escape).
	pathy := opt.MatchPath || (!opt.Regex && strings.ContainsAny(s, `\/`))
	var re *regexp.Regexp
	var err error
	switch {
	case opt.Regex:
		p := s
		if !opt.MatchCase {
			p = "(?i)" + p
		}
		re, err = regexp.Compile(p)
	case strings.ContainsAny(s, "*?"):
		p := wildcardToRegex(s)
		if !opt.MatchCase {
			p = "(?i)" + p
		}
		re, err = regexp.Compile(p)
	case opt.WholeWord:
		p := `(^|[^\pL\pN])` + regexp.QuoteMeta(s) + `($|[^\pL\pN])`
		if !opt.MatchCase {
			p = "(?i)" + p
		}
		re, err = regexp.Compile(p)
	}
	if err != nil {
		return nil, fmt.Errorf("expresión no válida %q: %v", s, err)
	}
	if re != nil {
		return func(e *Entry, full string) bool {
			if pathy {
				return re.MatchString(full)
			}
			return re.MatchString(e.Name)
		}, nil
	}
	// En rutas se aceptan / y \ indistintamente (Windows y Unix).
	slash := func(x string) string { return strings.ReplaceAll(x, `\`, "/") }
	if opt.MatchCase {
		ss := slash(s)
		return func(e *Entry, full string) bool {
			if pathy {
				return strings.Contains(slash(full), ss)
			}
			return strings.Contains(e.Name, s)
		}, nil
	}
	ls := strings.ToLower(s)
	lss := slash(ls)
	return func(e *Entry, full string) bool {
		if pathy {
			return strings.Contains(slash(strings.ToLower(full)), lss)
		}
		return strings.Contains(e.lower, ls)
	}, nil
}

// wildcardToRegex: con comodines la coincidencia es del nombre completo.
func wildcardToRegex(s string) string {
	var b strings.Builder
	b.WriteString("^")
	for _, r := range s {
		switch r {
		case '*':
			b.WriteString(".*")
		case '?':
			b.WriteString(".")
		default:
			b.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	b.WriteString("$")
	return b.String()
}

// ParseSize interpreta "10mb", "1.5 GB", "300" (bytes).
func ParseSize(s string) (int64, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	mult := float64(1)
	for _, u := range []struct {
		suf string
		m   float64
	}{{"tb", 1 << 40}, {"gb", 1 << 30}, {"mb", 1 << 20}, {"kb", 1 << 10}, {"t", 1 << 40}, {"g", 1 << 30}, {"m", 1 << 20}, {"k", 1 << 10}, {"b", 1}} {
		if strings.HasSuffix(s, u.suf) {
			mult = u.m
			s = strings.TrimSpace(strings.TrimSuffix(s, u.suf))
			break
		}
	}
	switch s {
	case "empty":
		return 0, nil
	}
	f, err := strconv.ParseFloat(strings.ReplaceAll(s, ",", "."), 64)
	if err != nil {
		return 0, fmt.Errorf("tamaño no válido %q", s)
	}
	return int64(f * mult), nil
}

func compileSize(v string) (matcher, error) {
	lo, hi, err := parseRange(v, func(s string) (int64, error) {
		switch strings.ToLower(s) {
		case "empty":
			return 0, nil
		case "tiny":
			return 10 << 10, nil
		case "small":
			return 100 << 10, nil
		case "medium":
			return 1 << 20, nil
		case "large":
			return 16 << 20, nil
		case "huge":
			return 128 << 20, nil
		}
		return ParseSize(s)
	})
	if err != nil {
		return nil, err
	}
	return func(e *Entry, _ string) bool { return !e.IsDir && e.Size >= lo && e.Size <= hi }, nil
}

func compileDate(v string) (matcher, error) {
	now := time.Now()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	var lo, hi int64
	switch strings.ToLower(v) {
	case "today", "hoy":
		lo, hi = day.Unix(), day.AddDate(0, 0, 1).Unix()-1
	case "yesterday", "ayer":
		lo, hi = day.AddDate(0, 0, -1).Unix(), day.Unix()-1
	case "thisweek", "lastweek", "estasemana":
		lo, hi = day.AddDate(0, 0, -7).Unix(), now.Unix()
	case "thismonth", "estemes":
		lo, hi = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location()).Unix(), now.Unix()
	case "thisyear", "esteano":
		lo, hi = time.Date(now.Year(), 1, 1, 0, 0, 0, 0, now.Location()).Unix(), now.Unix()
	default:
		var err error
		lo, hi, err = parseRange(v, func(s string) (int64, error) {
			for _, layout := range []string{"2006-01-02", "02/01/2006", "2006-01-02T15:04"} {
				if t, err := time.ParseInLocation(layout, s, now.Location()); err == nil {
					return t.Unix(), nil
				}
			}
			return 0, fmt.Errorf("fecha no válida %q (usa AAAA-MM-DD)", s)
		})
		if err != nil {
			return nil, err
		}
		// Una fecha exacta abarca el día entero.
		if !strings.ContainsAny(v, "<>") && !strings.Contains(v, "..") {
			hi = lo + 86399
		} else if strings.Contains(v, "..") || strings.HasPrefix(v, "<=") {
			hi += 86399
		}
	}
	return func(e *Entry, _ string) bool { return e.MTime >= lo && e.MTime <= hi }, nil
}

// parseRange admite: "x", ">x", ">=x", "<x", "<=x", "a..b", "a-b".
func parseRange(v string, parse func(string) (int64, error)) (int64, int64, error) {
	const maxI = int64(^uint64(0) >> 1)
	switch {
	case strings.HasPrefix(v, ">="):
		x, err := parse(v[2:])
		return x, maxI, err
	case strings.HasPrefix(v, ">"):
		x, err := parse(v[1:])
		return x + 1, maxI, err
	case strings.HasPrefix(v, "<="):
		x, err := parse(v[2:])
		return 0, x, err
	case strings.HasPrefix(v, "<"):
		x, err := parse(v[1:])
		return 0, x - 1, err
	case strings.Contains(v, ".."):
		p := strings.SplitN(v, "..", 2)
		a, err := parse(p[0])
		if err != nil {
			return 0, 0, err
		}
		b, err := parse(p[1])
		return a, b, err
	}
	x, err := parse(v)
	return x, x, err
}

// Search ejecuta una consulta sobre el índice.
func (ix *Index) Search(q string, opt Options) (Result, error) {
	start := time.Now()
	m, err := Compile(q, opt)
	if err != nil {
		return Result{}, err
	}
	srcOK := func(string) bool { return true }
	if len(opt.Sources) > 0 {
		set := map[string]bool{}
		for _, s := range opt.Sources {
			set[s] = true
		}
		srcOK = func(s string) bool { return set[s] }
	}
	ix.mu.RLock()
	var hits []Entry
	for id, es := range ix.entries {
		if !srcOK(id) {
			continue
		}
		for i := range es {
			if m(&es[i]) {
				hits = append(hits, es[i])
			}
		}
	}
	ix.mu.RUnlock()

	sortEntries(hits, opt.Sort, opt.Desc)
	total := len(hits)
	if opt.Limit <= 0 {
		opt.Limit = 500
	}
	if opt.Offset > total {
		opt.Offset = total
	}
	end := opt.Offset + opt.Limit
	if end > total {
		end = total
	}
	return Result{Total: total, Items: hits[opt.Offset:end], Elapsed: time.Since(start).Round(time.Microsecond).String()}, nil
}

func sortEntries(es []Entry, by string, desc bool) {
	var less func(a, b *Entry) bool
	switch by {
	case "path":
		less = func(a, b *Entry) bool { return strings.ToLower(a.Dir) < strings.ToLower(b.Dir) }
	case "size":
		less = func(a, b *Entry) bool { return a.Size < b.Size }
	case "date":
		less = func(a, b *Entry) bool { return a.MTime < b.MTime }
	case "ext":
		less = func(a, b *Entry) bool { return a.Ext() < b.Ext() }
	default:
		less = func(a, b *Entry) bool {
			if a.IsDir != b.IsDir {
				return a.IsDir
			}
			return a.lower < b.lower
		}
	}
	sort.SliceStable(es, func(i, j int) bool {
		if desc {
			return less(&es[j], &es[i])
		}
		return less(&es[i], &es[j])
	})
}

// Base devuelve el nombre de una ruta (local o FTP).
func Base(p string) string {
	if strings.HasPrefix(p, "ftp://") {
		return p[strings.LastIndexByte(strings.TrimSuffix(p, "/"), '/')+1:]
	}
	return filepath.Base(p)
}
