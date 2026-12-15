// Package index mantiene en memoria el índice de ficheros y carpetas de cada
// origen, y lo guarda comprimido en disco para arrancar rápido.
package index

import (
	"compress/gzip"
	"encoding/gob"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Entry es un fichero o carpeta indexado.
type Entry struct {
	Source string // ID del origen
	Dir    string // carpeta contenedora (ruta completa)
	Name   string
	Size   int64
	MTime  int64 // segundos Unix
	IsDir  bool

	lower string // nombre en minúsculas (no se serializa)
}

// Path devuelve la ruta completa.
func (e *Entry) Path() string {
	if e.Dir == "" {
		return e.Name
	}
	if strings.Contains(e.Dir, "://") {
		return strings.TrimSuffix(e.Dir, "/") + "/" + e.Name
	}
	return filepath.Join(e.Dir, e.Name)
}

// WithLower prepara una entrada creada fuera del índice para buscar en ella.
func WithLower(e Entry) Entry {
	e.lower = strings.ToLower(e.Name)
	return e
}

// Ext devuelve la extensión en minúsculas sin punto.
func (e *Entry) Ext() string {
	if e.IsDir {
		return ""
	}
	i := strings.LastIndexByte(e.Name, '.')
	if i <= 0 || i == len(e.Name)-1 {
		return ""
	}
	return strings.ToLower(e.Name[i+1:])
}

// SourceStatus describe el estado de indexado de un origen.
type SourceStatus struct {
	ID        string    `json:"id"`
	Files     int       `json:"files"`
	Folders   int       `json:"folders"`
	Indexing  bool      `json:"indexing"`
	LastScan  time.Time `json:"lastScan"`
	LastError string    `json:"lastError,omitempty"`
	Errors    int       `json:"errors"`
}

// Index es el índice completo, seguro para uso concurrente.
type Index struct {
	mu      sync.RWMutex
	entries map[string][]Entry // por origen
	status  map[string]*SourceStatus
	file    string
}

// New crea un índice vacío que se guardará en dir.
func New(dir string) *Index {
	return &Index{
		entries: map[string][]Entry{},
		status:  map[string]*SourceStatus{},
		file:    filepath.Join(dir, "index.gob.gz"),
	}
}

type persisted struct {
	Entries map[string][]Entry
	Status  map[string]*SourceStatus
}

// Load lee el índice guardado (si existe).
func (ix *Index) Load() error {
	f, err := os.Open(ix.file)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	var p persisted
	if err := gob.NewDecoder(zr).Decode(&p); err != nil {
		return err
	}
	for _, es := range p.Entries {
		for i := range es {
			es[i].lower = strings.ToLower(es[i].Name)
		}
	}
	for _, st := range p.Status {
		st.Indexing = false
	}
	ix.mu.Lock()
	ix.entries, ix.status = p.Entries, p.Status
	if ix.entries == nil {
		ix.entries = map[string][]Entry{}
	}
	if ix.status == nil {
		ix.status = map[string]*SourceStatus{}
	}
	ix.mu.Unlock()
	return nil
}

// Save guarda el índice en disco.
func (ix *Index) Save() error {
	ix.mu.RLock()
	p := persisted{Entries: ix.entries, Status: ix.status}
	tmp := ix.file + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		ix.mu.RUnlock()
		return err
	}
	zw := gzip.NewWriter(f)
	err = gob.NewEncoder(zw).Encode(p)
	ix.mu.RUnlock()
	if cerr := zw.Close(); err == nil {
		err = cerr
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, ix.file)
}

// SetIndexing marca un origen como en curso.
func (ix *Index) SetIndexing(id string, on bool) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	st := ix.statusLocked(id)
	st.Indexing = on
}

func (ix *Index) statusLocked(id string) *SourceStatus {
	st, ok := ix.status[id]
	if !ok {
		st = &SourceStatus{ID: id}
		ix.status[id] = st
	}
	return st
}

// Replace sustituye todas las entradas de un origen.
func (ix *Index) Replace(id string, es []Entry, errCount int, lastErr string) {
	files, folders := 0, 0
	for i := range es {
		es[i].Source = id
		es[i].lower = strings.ToLower(es[i].Name)
		if es[i].IsDir {
			folders++
		} else {
			files++
		}
	}
	ix.mu.Lock()
	defer ix.mu.Unlock()
	ix.entries[id] = es
	st := ix.statusLocked(id)
	st.Files, st.Folders = files, folders
	st.LastScan = time.Now()
	st.Indexing = false
	st.Errors = errCount
	st.LastError = lastErr
}

// Remove elimina un origen del índice.
func (ix *Index) Remove(id string) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	delete(ix.entries, id)
	delete(ix.status, id)
}

// Status devuelve el estado de todos los orígenes.
func (ix *Index) Status() []SourceStatus {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	out := make([]SourceStatus, 0, len(ix.status))
	for _, st := range ix.status {
		out = append(out, *st)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Total devuelve el número total de entradas indexadas.
func (ix *Index) Total() int {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	n := 0
	for _, es := range ix.entries {
		n += len(es)
	}
	return n
}

// Lookup busca una entrada exacta por origen y ruta.
func (ix *Index) Lookup(source, path string) (Entry, bool) {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	for i := range ix.entries[source] {
		if ix.entries[source][i].Path() == path {
			return ix.entries[source][i], true
		}
	}
	return Entry{}, false
}
