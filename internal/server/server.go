// Package server expone la interfaz web y la API HTTP de BUSCAR.
package server

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jamanteiga/buscar/internal/autostart"
	"github.com/jamanteiga/buscar/internal/config"
	"github.com/jamanteiga/buscar/internal/crawl"
	"github.com/jamanteiga/buscar/internal/index"
	"github.com/jamanteiga/buscar/internal/meta"
	"github.com/jamanteiga/buscar/internal/opener"
	"github.com/jamanteiga/buscar/internal/webcrawl"
)

//go:embed ui
var uiFS embed.FS

// Version de la aplicación.
var Version = "dev"

// Server es el servicio local.
type Server struct {
	cfg   *config.Store
	ix    *index.Index
	token string

	mu       sync.Mutex
	running  map[string]context.CancelFunc
	jobs     map[string]*webcrawl.Job
	saveMu   sync.Mutex
	loopback bool
}

// New crea el servidor.
func New(cfg *config.Store, ix *index.Index, token string) *Server {
	return &Server{cfg: cfg, ix: ix, token: token, running: map[string]context.CancelFunc{}, jobs: map[string]*webcrawl.Job{}}
}

// Handler devuelve el manejador HTTP completo.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	sub, _ := fs.Sub(uiFS, "ui")
	mux.Handle("GET /", http.FileServer(http.FS(sub)))

	mux.HandleFunc("GET /api/info", s.info)
	mux.HandleFunc("GET /api/filters", s.filters)
	mux.HandleFunc("GET /api/search", s.search)
	mux.HandleFunc("GET /api/status", s.status)
	mux.HandleFunc("GET /api/sources", s.listSources)
	mux.HandleFunc("POST /api/sources", s.addSource)
	mux.HandleFunc("PUT /api/sources/{id}", s.updateSource)
	mux.HandleFunc("DELETE /api/sources/{id}", s.deleteSource)
	mux.HandleFunc("POST /api/sources/{id}/reindex", s.reindexOne)
	mux.HandleFunc("POST /api/reindex", s.reindexAll)
	mux.HandleFunc("POST /api/sources/{id}/stop", s.stopOne)
	mux.HandleFunc("POST /api/autostart", s.setAutostart)
	mux.HandleFunc("GET /api/autostart", s.getAutostart)
	mux.HandleFunc("POST /api/quit", s.quit)
	mux.HandleFunc("GET /api/drives", s.drives)
	mux.HandleFunc("GET /api/browse", s.browse)
	mux.HandleFunc("GET /api/meta", s.meta)
	mux.HandleFunc("POST /api/action", s.action)
	mux.HandleFunc("GET /api/download", s.download)
	mux.HandleFunc("POST /api/web/crawl", s.webCrawl)
	mux.HandleFunc("GET /api/web/jobs/{id}", s.webJob)
	mux.HandleFunc("DELETE /api/web/jobs/{id}", s.webCancel)
	return s.guard(mux)
}

// guard aplica las protecciones: solo localhost sin token, cabecera
// anti-CSRF en peticiones que modifican, y comprobación de Host.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		local := isLoopback(r.RemoteAddr)
		if local && !hostIsLocal(r.Host) {
			// Protección frente a DNS rebinding.
			http.Error(w, "Host no permitido", http.StatusForbidden)
			return
		}
		if !local {
			if t := r.URL.Query().Get("token"); t != "" && t == s.token {
				http.SetCookie(w, &http.Cookie{Name: "buscar_token", Value: s.token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			} else if c, err := r.Cookie("buscar_token"); err != nil || c.Value != s.token {
				if r.Header.Get("X-Buscar-Token") != s.token {
					http.Error(w, "Acceso remoto: abre la URL con ?token=... que muestra el servicio al arrancar", http.StatusUnauthorized)
					return
				}
			}
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("X-Buscar") != "1" {
			http.Error(w, "Falta la cabecera X-Buscar", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isLoopback(addr string) bool {
	h, _, err := net.SplitHostPort(addr)
	if err != nil {
		h = addr
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func hostIsLocal(host string) bool {
	h, _, err := net.SplitHostPort(host)
	if err != nil {
		h = host
	}
	h = strings.Trim(h, "[]")
	if strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, err error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func (s *Server) info(w http.ResponseWriter, r *http.Request) {
	host, _ := os.Hostname()
	writeJSON(w, map[string]any{
		"name": "BUSCAR", "version": Version, "os": runtime.GOOS, "arch": runtime.GOARCH,
		"host": host, "total": s.ix.Total(), "separator": string(filepath.Separator),
	})
}

func (s *Server) filters(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"filters": index.Filters, "cad": index.CADExtensions})
}

type item struct {
	Source string `json:"source"`
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Dir    string `json:"dir"`
	Path   string `json:"path"`
	Ext    string `json:"ext"`
	Size   int64  `json:"size"`
	MTime  int64  `json:"mtime"`
	IsDir  bool   `json:"isDir"`
}

func toItem(e *index.Entry) item {
	k := "local"
	if strings.HasPrefix(e.Dir, "ftp://") {
		k = "ftp"
	}
	return item{e.Source, k, e.Name, e.Dir, e.Path(), e.Ext(), e.Size, e.MTime, e.IsDir}
}

func boolQ(r *http.Request, k string) bool {
	v := r.URL.Query().Get(k)
	return v == "1" || v == "true"
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	query := q.Get("q")
	if f := index.FilterQuery(q.Get("filter")); f != "" {
		query = f + " " + query
	}
	if exts := q.Get("ext"); exts != "" {
		query = "ext:" + exts + " " + query
	}
	off, _ := strconv.Atoi(q.Get("offset"))
	lim, _ := strconv.Atoi(q.Get("limit"))
	if lim <= 0 || lim > 5000 {
		lim = 500
	}
	var srcs []string
	if v := q.Get("sources"); v != "" {
		srcs = strings.Split(v, ",")
	}
	res, err := s.ix.Search(query, index.Options{
		MatchCase: boolQ(r, "case"), MatchPath: boolQ(r, "path"), WholeWord: boolQ(r, "word"),
		Regex: boolQ(r, "regex"), Sources: srcs, Sort: q.Get("sort"), Desc: boolQ(r, "desc"),
		Offset: off, Limit: lim,
	})
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	items := make([]item, len(res.Items))
	for i := range res.Items {
		items[i] = toItem(&res.Items[i])
	}
	writeJSON(w, map[string]any{"total": res.Total, "elapsed": res.Elapsed, "items": items})
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"total": s.ix.Total(), "sources": s.ix.Status()})
}

// publicSource oculta la contraseña FTP.
func publicSource(src config.Source) config.Source {
	if src.Password != "" {
		src.Password = "********"
	}
	return src
}

func (s *Server) listSources(w http.ResponseWriter, r *http.Request) {
	c := s.cfg.Get()
	out := make([]config.Source, len(c.Sources))
	for i, src := range c.Sources {
		out[i] = publicSource(src)
	}
	writeJSON(w, map[string]any{"sources": out, "rescanMinutes": c.RescanMinutes, "defaultExclude": c.DefaultExclude})
}

func validate(src *config.Source) error {
	src.Name = strings.TrimSpace(src.Name)
	src.Path = strings.TrimSpace(src.Path)
	src.Host = strings.TrimSpace(src.Host)
	switch src.Type {
	case config.SourceLocal:
		if src.Path == "" {
			return errors.New("indica la unidad o carpeta")
		}
		st, err := os.Stat(src.Path)
		if err != nil {
			return fmt.Errorf("no se puede acceder a %s: %v", src.Path, err)
		}
		if !st.IsDir() {
			return fmt.Errorf("%s no es una carpeta", src.Path)
		}
		if src.Name == "" {
			src.Name = src.Path
		}
	case config.SourceFTP:
		h := strings.TrimPrefix(src.Host, "ftp://")
		if i := strings.IndexByte(h, '/'); i >= 0 {
			if src.Path == "" {
				src.Path = h[i:]
			}
			h = h[:i]
		}
		if hh, p, err := net.SplitHostPort(h); err == nil {
			h = hh
			if n, err := strconv.Atoi(p); err == nil && src.Port == 0 {
				src.Port = n
			}
		}
		src.Host = h
		if src.Host == "" {
			return errors.New("indica el servidor FTP (nombre o IP)")
		}
		if src.Path == "" {
			src.Path = "/"
		}
		if src.Name == "" {
			src.Name = "ftp://" + src.Host
			if src.Port != 0 && src.Port != 21 {
				src.Name += ":" + strconv.Itoa(src.Port)
			}
			src.Name += src.Path
		}
	default:
		return errors.New("tipo de origen no válido")
	}
	return nil
}

func (s *Server) addSource(w http.ResponseWriter, r *http.Request) {
	var src config.Source
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&src); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err := validate(&src); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	src.ID = config.NewID()
	src.Enabled = true
	if err := s.cfg.Update(func(c *config.Config) error { c.Sources = append(c.Sources, src); return nil }); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.Reindex(src.ID)
	writeJSON(w, publicSource(src))
}

func (s *Server) updateSource(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in config.Source
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	var out config.Source
	err := s.cfg.Update(func(c *config.Config) error {
		for i := range c.Sources {
			if c.Sources[i].ID != id {
				continue
			}
			in.ID = id
			in.Type = c.Sources[i].Type
			if in.Password == "********" {
				in.Password = c.Sources[i].Password
			}
			if err := validate(&in); err != nil {
				return err
			}
			c.Sources[i] = in
			out = in
			return nil
		}
		return errors.New("origen no encontrado")
	})
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if out.Enabled {
		s.Reindex(id)
	} else {
		s.cancel(id)
		s.ix.Remove(id)
	}
	writeJSON(w, publicSource(out))
}

func (s *Server) deleteSource(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	err := s.cfg.Update(func(c *config.Config) error {
		for i := range c.Sources {
			if c.Sources[i].ID == id {
				c.Sources = append(c.Sources[:i], c.Sources[i+1:]...)
				return nil
			}
		}
		return errors.New("origen no encontrado")
	})
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	s.cancel(id)
	s.ix.Remove(id)
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) reindexOne(w http.ResponseWriter, r *http.Request) {
	s.Reindex(r.PathValue("id"))
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) getAutostart(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]bool{"enabled": autostart.Enabled()})
}

func (s *Server) setAutostart(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err := autostart.Set(in.Enabled); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, map[string]bool{"enabled": autostart.Enabled()})
}

// Quit se llama al pulsar «Cerrar BUSCAR» en la interfaz.
var Quit = func() {}

func (s *Server) quit(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]bool{"ok": true})
	go func() { time.Sleep(200 * time.Millisecond); Quit() }()
}

func (s *Server) stopOne(w http.ResponseWriter, r *http.Request) {
	s.StopIndexing(r.PathValue("id"))
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) reindexAll(w http.ResponseWriter, r *http.Request) {
	s.ReindexAll()
	writeJSON(w, map[string]bool{"ok": true})
}

// ReindexStale indexa los orígenes que nunca se han indexado o cuyo índice es
// más antiguo que el intervalo de reindexado.
func (s *Server) ReindexStale() {
	c := s.cfg.Get()
	last := map[string]time.Time{}
	for _, st := range s.ix.Status() {
		last[st.ID] = st.LastScan
	}
	for _, src := range c.Sources {
		t, ok := last[src.ID]
		if src.Enabled && (!ok || t.IsZero() || (c.RescanMinutes > 0 && time.Since(t) > time.Duration(c.RescanMinutes)*time.Minute)) {
			s.Reindex(src.ID)
		}
	}
}

// ReindexAll vuelve a indexar todos los orígenes activos.
func (s *Server) ReindexAll() {
	for _, src := range s.cfg.Get().Sources {
		if src.Enabled {
			s.Reindex(src.ID)
		}
	}
}

func (s *Server) cancel(id string) {
	s.mu.Lock()
	if c, ok := s.running[id]; ok {
		c()
		delete(s.running, id)
	}
	s.mu.Unlock()
}

// Reindex lanza (o relanza) el indexado de un origen en segundo plano.
func (s *Server) Reindex(id string) {
	var src *config.Source
	c := s.cfg.Get()
	for i := range c.Sources {
		if c.Sources[i].ID == id {
			src = &c.Sources[i]
		}
	}
	if src == nil || !src.Enabled {
		return
	}
	s.cancel(id)
	ctx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	s.running[id] = cancel
	s.mu.Unlock()
	s.ix.SetIndexing(id, true)
	go func(src config.Source) {
		start := time.Now()
		res, err := crawl.Run(ctx, src, c.DefaultExclude, func(phase string, n int, cur string) {
			if ctx.Err() == nil {
				s.ix.SetProgress(id, phase, n, cur)
			}
		})
		s.mu.Lock()
		if s.running[id] != nil && ctx.Err() == nil {
			delete(s.running, id)
		}
		s.mu.Unlock()
		if ctx.Err() != nil {
			return // cancelado: otro indexado lo sustituye o el usuario lo detuvo
		}
		if err != nil || res.Store == nil {
			// Se conserva el índice anterior si el origen no está disponible.
			msg := "error desconocido"
			if err != nil {
				msg = err.Error()
			}
			s.ix.SetError(id, res.Errors+1, msg)
			log.Printf("origen %s (%s): %s", src.Name, id, msg)
			return
		}
		took := time.Since(start)
		s.ix.SetProgress(id, "guardando", res.Store.Len(), "")
		s.ix.Put(id, res.Store, res.Errors, res.LastErr, took)
		files, folders := res.Store.Counts()
		log.Printf("origen %s indexado: %d ficheros y %d carpetas en %s (%d sin acceso)", src.Name, files, folders, took.Round(time.Millisecond), res.Errors)
		s.saveSource(id)
		runtime.GC()
		debug.FreeOSMemory() // devolver al sistema la memoria del índice anterior
	}(*src)
}

// StopIndexing detiene el indexado en curso de un origen.
func (s *Server) StopIndexing(id string) {
	s.cancel(id)
	s.ix.SetIndexing(id, false)
}

func (s *Server) saveSource(id string) {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	if err := s.ix.SaveSource(id); err != nil {
		log.Printf("no se pudo guardar el índice: %v", err)
	}
}

// Scheduler reindexa periódicamente según la configuración.
func (s *Server) Scheduler(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	last := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if s.cfg.Get().RescanMinutes > 0 && time.Since(last) >= 5*time.Minute {
				last = time.Now()
				s.ReindexStale()
			}
		}
	}
}

// drives sugiere unidades y puntos de montaje del equipo.
func (s *Server) drives(w http.ResponseWriter, r *http.Request) {
	var out []map[string]string
	add := func(p, label string) {
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			out = append(out, map[string]string{"path": p, "label": label})
		}
	}
	if runtime.GOOS == "windows" {
		for c := 'A'; c <= 'Z'; c++ {
			add(string(c)+`:\`, "Unidad "+string(c)+":")
		}
	} else {
		add("/", "Raíz del sistema (/)")
		if h, err := os.UserHomeDir(); err == nil {
			add(h, "Carpeta personal")
		}
		for _, base := range []string{"/mnt", "/media", "/Volumes", "/run/media"} {
			ents, _ := os.ReadDir(base)
			for _, e := range ents {
				p := filepath.Join(base, e.Name())
				if e.IsDir() {
					add(p, p)
					if base == "/media" || base == "/run/media" {
						sub, _ := os.ReadDir(p)
						for _, s2 := range sub {
							if s2.IsDir() {
								add(filepath.Join(p, s2.Name()), filepath.Join(p, s2.Name()))
							}
						}
					}
				}
			}
		}
	}
	writeJSON(w, map[string]any{"drives": out})
}

// browse lista las subcarpetas de una ruta (para elegir qué indexar).
func (s *Server) browse(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	if p == "" {
		s.drives(w, r)
		return
	}
	ents, err := os.ReadDir(p)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	var dirs []string
	for _, e := range ents {
		if e.IsDir() {
			dirs = append(dirs, e.Name())
		}
	}
	sort.Slice(dirs, func(i, j int) bool { return strings.ToLower(dirs[i]) < strings.ToLower(dirs[j]) })
	parent := filepath.Dir(filepath.Clean(p))
	if parent == filepath.Clean(p) {
		parent = ""
	}
	writeJSON(w, map[string]any{"path": filepath.Clean(p), "parent": parent, "dirs": dirs})
}

// allowedLocal comprueba que la ruta pertenece a un origen local configurado.
func (s *Server) allowedLocal(p string) (string, bool) {
	if p == "" {
		return "", false
	}
	clean := filepath.Clean(p)
	for _, src := range s.cfg.Get().Sources {
		if src.Type != config.SourceLocal {
			continue
		}
		root := filepath.Clean(src.Path)
		rel, err := filepath.Rel(root, clean)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return clean, true
		}
	}
	return "", false
}

func (s *Server) findFTP(id string) (config.Source, bool) {
	for _, src := range s.cfg.Get().Sources {
		if src.ID == id && src.Type == config.SourceFTP {
			return src, true
		}
	}
	return config.Source{}, false
}

func (s *Server) meta(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	srcID := r.URL.Query().Get("source")
	if strings.HasPrefix(p, "ftp://") {
		e, ok := s.ix.Lookup(srcID, p)
		if !ok {
			fail(w, http.StatusNotFound, errors.New("elemento no encontrado en el índice"))
			return
		}
		f := []meta.Field{
			{Group: "General", Name: "Nombre", Value: e.Name},
			{Group: "General", Name: "Carpeta", Value: e.Dir},
			{Group: "General", Name: "Ruta completa", Value: e.Path()},
			{Group: "General", Name: "Origen", Value: "Servidor FTP"},
			{Group: "Fechas", Name: "Modificado", Value: time.Unix(e.MTime, 0).Local().Format("02/01/2006 15:04:05")},
		}
		if e.IsDir {
			f = append(f, meta.Field{Group: "General", Name: "Tipo", Value: "Carpeta"})
		} else {
			f = append(f,
				meta.Field{Group: "General", Name: "Extensión", Value: "." + e.Ext()},
				meta.Field{Group: "General", Name: "Tipo", Value: mime.TypeByExtension("." + e.Ext())},
				meta.Field{Group: "General", Name: "Tamaño", Value: fmt.Sprintf("%s (%d bytes)", meta.HumanSize(e.Size), e.Size)})
		}
		writeJSON(w, map[string]any{"path": p, "fields": f})
		return
	}
	clean, ok := s.allowedLocal(p)
	if !ok {
		fail(w, http.StatusForbidden, errors.New("la ruta no pertenece a ningún origen indexado"))
		return
	}
	fields, err := meta.Read(clean, boolQ(r, "hash"))
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, map[string]any{"path": clean, "fields": fields})
}

func (s *Server) action(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Action string `json:"action"`
		Path   string `json:"path"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	clean, ok := s.allowedLocal(in.Path)
	if !ok {
		fail(w, http.StatusForbidden, errors.New("solo se pueden abrir elementos de orígenes locales indexados"))
		return
	}
	var err error
	switch in.Action {
	case "open":
		err = opener.Open(clean)
	case "execute":
		err = opener.Execute(clean)
	case "reveal":
		err = opener.Reveal(clean)
	default:
		err = errors.New("acción no válida")
	}
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// download envía el fichero al navegador (local o desde FTP).
func (s *Server) download(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	if strings.HasPrefix(p, "ftp://") {
		src, ok := s.findFTP(r.URL.Query().Get("source"))
		if !ok {
			fail(w, http.StatusNotFound, errors.New("origen FTP no encontrado"))
			return
		}
		base := crawl.FTPURL(src)
		if !strings.HasPrefix(p, base+"/") {
			fail(w, http.StatusForbidden, errors.New("ruta fuera del origen"))
			return
		}
		remote := path.Clean(strings.TrimPrefix(p, base))
		c, err := crawl.DialFTP(r.Context(), src)
		if err != nil {
			fail(w, http.StatusBadGateway, err)
			return
		}
		defer c.Quit()
		resp, err := c.Retr(remote)
		if err != nil {
			fail(w, http.StatusBadGateway, err)
			return
		}
		defer resp.Close()
		setDisposition(w, path.Base(remote))
		_, _ = io.Copy(w, resp)
		return
	}
	clean, ok := s.allowedLocal(p)
	if !ok {
		fail(w, http.StatusForbidden, errors.New("la ruta no pertenece a ningún origen indexado"))
		return
	}
	f, err := os.Open(clean)
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		fail(w, http.StatusBadRequest, errors.New("no es un fichero"))
		return
	}
	if !boolQ(r, "inline") {
		setDisposition(w, filepath.Base(clean))
	}
	http.ServeContent(w, r, filepath.Base(clean), st.ModTime(), f)
}

func setDisposition(w http.ResponseWriter, name string) {
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
}

func (s *Server) webCrawl(w http.ResponseWriter, r *http.Request) {
	var req webcrawl.Request
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	j, err := webcrawl.Start(config.NewID(), req)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	s.mu.Lock()
	// Conservar solo los últimos trabajos.
	if len(s.jobs) > 20 {
		for id, old := range s.jobs {
			if old.Snapshot().Done {
				delete(s.jobs, id)
			}
		}
	}
	s.jobs[j.ID] = j
	s.mu.Unlock()
	writeJSON(w, map[string]string{"id": j.ID})
}

func (s *Server) webJob(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	j, ok := s.jobs[r.PathValue("id")]
	s.mu.Unlock()
	if !ok {
		fail(w, http.StatusNotFound, errors.New("rastreo no encontrado"))
		return
	}
	snap := j.Snapshot()
	q := r.URL.Query()
	query := q.Get("q")
	if f := index.FilterQuery(q.Get("filter")); f != "" {
		query = f + " " + query
	}
	if exts := q.Get("ext"); exts != "" {
		query = "ext:" + exts + " " + query
	}
	if strings.TrimSpace(query) != "" {
		m, err := index.Compile(query, index.Options{})
		if err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
		files := snap.Files[:0:0]
		for _, f := range snap.Files {
			if m(index.NewCand(f.Name, f.URL, false, 0, 0)) {
				files = append(files, f)
			}
		}
		snap.Files = files
	}
	writeJSON(w, snap)
}

func (s *Server) webCancel(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	j, ok := s.jobs[r.PathValue("id")]
	s.mu.Unlock()
	if ok {
		j.Cancel()
	}
	writeJSON(w, map[string]bool{"ok": ok})
}
