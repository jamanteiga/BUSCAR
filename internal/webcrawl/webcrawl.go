// Package webcrawl recorre un sitio web desde una URL hasta la profundidad
// indicada: lista los ficheros enlazados y busca texto dentro de las páginas.
package webcrawl

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
)

// Request es una petición de rastreo.
type Request struct {
	URL      string `json:"url"`
	Depth    int    `json:"depth"`    // 0 = solo la página indicada
	SameHost bool   `json:"sameHost"` // no salir del dominio inicial
	MaxPages int    `json:"maxPages"`
	Text     string `json:"text"` // texto a buscar dentro de las páginas
}

// Page es una página visitada.
type Page struct {
	URL     string `json:"url"`
	Title   string `json:"title"`
	Depth   int    `json:"depth"`
	Matches int    `json:"matches"`
	Snippet string `json:"snippet,omitempty"`
	Error   string `json:"error,omitempty"`
}

// Link es un fichero enlazado desde una página.
type Link struct {
	URL  string `json:"url"`
	Name string `json:"name"`
	Ext  string `json:"ext"`
	From string `json:"from"`
}

// Job es un rastreo en curso o terminado.
type Job struct {
	ID       string    `json:"id"`
	Req      Request   `json:"request"`
	Started  time.Time `json:"started"`
	Done     bool      `json:"done"`
	Error    string    `json:"error,omitempty"`
	Pages    []Page    `json:"pages"`
	Files    []Link    `json:"files"`
	Visited  int       `json:"visited"`
	Queued   int       `json:"queued"`
	cancel   context.CancelFunc
	mu       sync.Mutex
	seenFile map[string]bool
}

// View es una copia del estado de un trabajo para enviarla al navegador.
type View struct {
	ID      string    `json:"id"`
	Req     Request   `json:"request"`
	Started time.Time `json:"started"`
	Done    bool      `json:"done"`
	Error   string    `json:"error,omitempty"`
	Pages   []Page    `json:"pages"`
	Files   []Link    `json:"files"`
	Visited int       `json:"visited"`
	Queued  int       `json:"queued"`
}

// Snapshot devuelve una copia segura del trabajo.
func (j *Job) Snapshot() View {
	j.mu.Lock()
	defer j.mu.Unlock()
	return View{ID: j.ID, Req: j.Req, Started: j.Started, Done: j.Done, Error: j.Error,
		Pages: append([]Page(nil), j.Pages...), Files: append([]Link(nil), j.Files...),
		Visited: j.Visited, Queued: j.Queued}
}

// Cancel detiene el rastreo.
func (j *Job) Cancel() { j.cancel() }

var pageExt = map[string]bool{"": true, "html": true, "htm": true, "php": true, "asp": true, "aspx": true,
	"jsp": true, "cfm": true, "shtml": true, "xhtml": true, "cgi": true, "pl": true}

// Start lanza un rastreo en segundo plano.
func Start(id string, req Request) (*Job, error) {
	u, err := url.Parse(strings.TrimSpace(req.URL))
	if err != nil || u.Host == "" {
		// Permitir "ejemplo.com" o "192.168.1.10" sin esquema.
		u, err = url.Parse("http://" + strings.TrimSpace(req.URL))
		if err != nil || u.Host == "" {
			return nil, fmt.Errorf("URL no válida")
		}
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("solo se admiten direcciones http o https")
	}
	req.URL = u.String()
	if req.Depth < 0 {
		req.Depth = 0
	}
	if req.Depth > 10 {
		req.Depth = 10
	}
	if req.MaxPages <= 0 || req.MaxPages > 2000 {
		req.MaxPages = 200
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	j := &Job{ID: id, Req: req, Started: time.Now(), cancel: cancel, seenFile: map[string]bool{}}
	go j.run(ctx, u)
	return j, nil
}

type item struct {
	u     *url.URL
	depth int
}

func (j *Job) run(ctx context.Context, start *url.URL) {
	defer j.cancel()
	client := &http.Client{Timeout: 20 * time.Second}
	seen := map[string]bool{start.String(): true}
	level := []item{{start, 0}}
	terms := strings.Fields(strings.ToLower(j.Req.Text))
	for len(level) > 0 && ctx.Err() == nil {
		var next []item
		var mu sync.Mutex
		sem := make(chan struct{}, 4)
		var wg sync.WaitGroup
		for _, it := range level {
			j.mu.Lock()
			if j.Visited >= j.Req.MaxPages {
				j.mu.Unlock()
				break
			}
			j.Visited++
			j.mu.Unlock()
			wg.Add(1)
			sem <- struct{}{}
			go func(it item) {
				defer wg.Done()
				defer func() { <-sem }()
				links := j.visit(ctx, client, it, terms)
				if it.depth >= j.Req.Depth {
					return
				}
				mu.Lock()
				defer mu.Unlock()
				for _, l := range links {
					if j.Req.SameHost && !strings.EqualFold(l.Host, start.Host) {
						continue
					}
					k := l.String()
					if !seen[k] {
						seen[k] = true
						next = append(next, item{l, it.depth + 1})
					}
				}
			}(it)
		}
		wg.Wait()
		j.mu.Lock()
		j.Queued = len(next)
		j.mu.Unlock()
		level = next
	}
	j.mu.Lock()
	j.Done = true
	j.Queued = 0
	if ctx.Err() == context.DeadlineExceeded {
		j.Error = "tiempo máximo de rastreo alcanzado"
	}
	j.mu.Unlock()
}

// visit descarga una página, registra su resultado y devuelve los enlaces a otras páginas.
func (j *Job) visit(ctx context.Context, client *http.Client, it item, terms []string) []*url.URL {
	p := Page{URL: it.u.String(), Depth: it.depth}
	defer func() {
		j.mu.Lock()
		j.Pages = append(j.Pages, p)
		j.mu.Unlock()
	}()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.URL, nil)
	if err != nil {
		p.Error = err.Error()
		return nil
	}
	req.Header.Set("User-Agent", "BUSCAR/1.0 (rastreador local)")
	resp, err := client.Do(req)
	if err != nil {
		p.Error = err.Error()
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		p.Error = resp.Status
		return nil
	}
	ct := resp.Header.Get("Content-Type")
	if ct != "" && !strings.Contains(ct, "html") {
		// No es una página: se registra como fichero.
		j.addFile(it.u, p.URL)
		p.Error = "no es una página HTML (" + ct + ")"
		return nil
	}
	doc, err := html.Parse(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		p.Error = err.Error()
		return nil
	}
	base := resp.Request.URL
	var text strings.Builder
	var pages []*url.URL
	var walk func(n *html.Node, skip bool)
	walk = func(n *html.Node, skip bool) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "script", "style", "noscript":
				skip = true
			case "title":
				if n.FirstChild != nil && p.Title == "" {
					p.Title = strings.TrimSpace(n.FirstChild.Data)
				}
			}
			for _, a := range n.Attr {
				if (a.Key == "href" && (n.Data == "a" || n.Data == "area")) || (a.Key == "src" && (n.Data == "img" || n.Data == "iframe" || n.Data == "embed" || n.Data == "source")) {
					l, err := base.Parse(strings.TrimSpace(a.Val))
					if err != nil || (l.Scheme != "http" && l.Scheme != "https" && l.Scheme != "ftp") {
						continue
					}
					l.Fragment = ""
					ext := extOf(l.Path)
					if l.Scheme == "ftp" || !pageExt[ext] || n.Data != "a" && n.Data != "area" && n.Data != "iframe" {
						j.addFile(l, p.URL)
					} else {
						pages = append(pages, l)
					}
				}
			}
		}
		if n.Type == html.TextNode && !skip {
			text.WriteString(n.Data)
			text.WriteByte(' ')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, skip)
		}
	}
	walk(doc, false)
	if len(terms) > 0 {
		body := strings.Join(strings.Fields(text.String()), " ")
		lower := strings.ToLower(body)
		all := true
		for _, t := range terms {
			c := strings.Count(lower, t)
			if c == 0 {
				all = false
			}
			p.Matches += c
		}
		if !all {
			p.Matches = 0
		} else {
			p.Snippet = snippet(body, lower, terms[0])
		}
	}
	return pages
}

func (j *Job) addFile(u *url.URL, from string) {
	k := u.String()
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.seenFile[k] {
		return
	}
	j.seenFile[k] = true
	name, _ := url.PathUnescape(path.Base(u.Path))
	if name == "/" || name == "." {
		name = u.Host
	}
	j.Files = append(j.Files, Link{URL: k, Name: name, Ext: extOf(u.Path), From: from})
}

func extOf(p string) string {
	b := path.Base(p)
	i := strings.LastIndexByte(b, '.')
	if i <= 0 {
		return ""
	}
	return strings.ToLower(b[i+1:])
}

// snippet devuelve el texto alrededor de la primera aparición (lower y
// body tienen la misma longitud en bytes salvo casos raros de Unicode).
func snippet(body, lower, term string) string {
	i := strings.Index(lower, term)
	if i < 0 || len(lower) != len(body) {
		return ""
	}
	a, b := i-80, i+len(term)+80
	if a < 0 {
		a = 0
	}
	if b > len(body) {
		b = len(body)
	}
	for a > 0 && !isStart(body[a]) {
		a--
	}
	for b < len(body) && !isStart(body[b]) {
		b++
	}
	s := body[a:b]
	if a > 0 {
		s = "…" + s
	}
	if b < len(body) {
		s += "…"
	}
	return s
}

func isStart(c byte) bool { return c < 0x80 || c >= 0xC0 }
