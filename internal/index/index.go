// Package index mantiene el índice de ficheros y carpetas de cada origen en
// una estructura compacta (unos 50 bytes por elemento), preparada para
// decenas de millones de entradas, y la guarda en disco para arrancar rápido.
package index

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
	"unsafe"
)

// NoParent indica que un elemento cuelga directamente de la raíz del origen.
const NoParent = math.MaxUint32

const (
	flagDir     = 1 << 0
	flagVirtual = 1 << 1 // carpeta intermedia que no se muestra (orígenes creados desde rutas)
)

// Entry es un elemento ya materializado para mostrarlo.
type Entry struct {
	Source string
	Dir    string // carpeta contenedora (ruta completa)
	Name   string
	Size   int64
	MTime  int64 // segundos Unix
	IsDir  bool
}

// Path devuelve la ruta completa.
func (e *Entry) Path() string { return joinPath(e.Dir, e.Name) }

// Ext devuelve la extensión en minúsculas sin punto.
func (e *Entry) Ext() string {
	if e.IsDir {
		return ""
	}
	return strings.ToLower(extOf(e.Name))
}

func joinPath(dir, name string) string {
	if dir == "" {
		return name
	}
	if strings.Contains(dir, "://") {
		return strings.TrimSuffix(dir, "/") + "/" + name
	}
	return filepath.Join(dir, name)
}

func extOf(name string) string {
	i := strings.LastIndexByte(name, '.')
	if i <= 0 || i == len(name)-1 {
		return ""
	}
	return name[i+1:]
}

// ---------- almacén compacto de un origen ----------

// Store es el índice inmutable de un origen. Cada elemento es un nodo con su
// nombre (en un único bloque de bytes), su carpeta padre, tamaño, fecha y tipo.
type Store struct {
	Root   string // ruta raíz del origen (ej. "D:\", "/mnt/red", "ftp://host:21/")
	names  []byte
	off    []uint32 // inicio del nombre de cada nodo; off[n] = len(names)
	parent []uint32
	size   []int64
	mtime  []uint32
	flags  []uint8
	order  []uint32 // nodos visibles ordenados por nombre (carpetas primero)
}

// Len devuelve el número de nodos.
func (s *Store) Len() int { return len(s.parent) }

func (s *Store) name(i uint32) string {
	b := s.names[s.off[i]:s.off[i+1]]
	if len(b) == 0 {
		return ""
	}
	return unsafe.String(&b[0], len(b)) // sin copiar: names no cambia
}

func (s *Store) isDir(i uint32) bool { return s.flags[i]&flagDir != 0 }

// DirOf devuelve la carpeta contenedora completa de un nodo.
func (s *Store) DirOf(i uint32) string {
	var parts []string
	for p := s.parent[i]; p != NoParent; p = s.parent[p] {
		parts = append(parts, s.name(p))
	}
	slices.Reverse(parts)
	if strings.Contains(s.Root, "://") {
		d := strings.TrimSuffix(s.Root, "/")
		for _, x := range parts {
			d += "/" + x
		}
		return d
	}
	if s.Root == "" {
		return filepath.Join(parts...)
	}
	return filepath.Join(append([]string{s.Root}, parts...)...)
}

// PathOf devuelve la ruta completa de un nodo.
func (s *Store) PathOf(i uint32) string { return joinPath(s.DirOf(i), s.name(i)) }

func (s *Store) entry(src string, i uint32) Entry {
	return Entry{Source: src, Dir: s.DirOf(i), Name: strings.Clone(s.name(i)), Size: s.size[i], MTime: int64(s.mtime[i]), IsDir: s.isDir(i)}
}

// Counts devuelve ficheros y carpetas visibles.
func (s *Store) Counts() (files, folders int) {
	for _, f := range s.flags {
		switch {
		case f&flagVirtual != 0:
		case f&flagDir != 0:
			folders++
		default:
			files++
		}
	}
	return
}

// Builder construye un Store. Es seguro para uso concurrente.
type Builder struct {
	mu sync.Mutex
	s  *Store
}

// NewBuilder crea un constructor para la raíz indicada.
func NewBuilder(root string) *Builder {
	return &Builder{s: &Store{Root: root, off: []uint32{0}}}
}

// Child es un elemento a añadir.
type Child struct {
	Name  string
	Size  int64
	MTime int64
	IsDir bool
}

// ErrTooBig indica que el bloque de nombres supera 4 GB.
var ErrTooBig = errors.New("el origen es demasiado grande para un solo índice (más de 4 GB de nombres); divídelo en varias carpetas")

// Add añade los hijos de parent y devuelve el índice del primero.
func (b *Builder) Add(parent uint32, kids []Child) (uint32, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.addLocked(parent, kids, 0)
}

func (b *Builder) addLocked(parent uint32, kids []Child, extra uint8) (uint32, error) {
	s := b.s
	first := uint32(len(s.parent))
	for _, k := range kids {
		if uint64(len(s.names))+uint64(len(k.Name)) >= math.MaxUint32 {
			return first, ErrTooBig
		}
		s.names = append(s.names, k.Name...)
		s.off = append(s.off, uint32(len(s.names)))
		s.parent = append(s.parent, parent)
		s.size = append(s.size, k.Size)
		mt := k.MTime
		if mt < 0 {
			mt = 0
		} else if mt > math.MaxUint32 {
			mt = math.MaxUint32
		}
		s.mtime = append(s.mtime, uint32(mt))
		f := extra
		if k.IsDir {
			f |= flagDir
		}
		s.flags = append(s.flags, f)
	}
	return first, nil
}

// Count devuelve los nodos añadidos hasta ahora.
func (b *Builder) Count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.s.parent)
}

// Finish ordena el índice y devuelve el Store terminado.
func (b *Builder) Finish() *Store {
	s := b.s
	s.names = slices.Clip(s.names)
	s.off, s.parent, s.size, s.mtime, s.flags = slices.Clip(s.off), slices.Clip(s.parent), slices.Clip(s.size), slices.Clip(s.mtime), slices.Clip(s.flags)
	s.buildOrder()
	return s
}

// cmpName compara dos nodos por nombre sin distinguir mayúsculas (carpetas primero).
func (s *Store) cmpName(a, b uint32) int {
	da, db := s.isDir(a), s.isDir(b)
	if da != db {
		if da {
			return -1
		}
		return 1
	}
	return compareFold(s.name(a), s.name(b))
}

// buildOrder ordena por nombre en paralelo (trozos ordenados y luego mezclados).
func (s *Store) buildOrder() {
	n := len(s.parent)
	ord := make([]uint32, 0, n)
	for i := 0; i < n; i++ {
		if s.flags[i]&flagVirtual == 0 {
			ord = append(ord, uint32(i))
		}
	}
	p := runtime.GOMAXPROCS(0)
	if len(ord) < 100000 || p == 1 {
		slices.SortFunc(ord, s.cmpName)
		s.order = ord
		return
	}
	chunk := (len(ord) + p - 1) / p
	var parts [][]uint32
	for i := 0; i < len(ord); i += chunk {
		parts = append(parts, ord[i:min(i+chunk, len(ord))])
	}
	var wg sync.WaitGroup
	for _, part := range parts {
		wg.Add(1)
		go func(x []uint32) { defer wg.Done(); slices.SortFunc(x, s.cmpName) }(part)
	}
	wg.Wait()
	for len(parts) > 1 {
		next := make([][]uint32, (len(parts)+1)/2)
		var wg2 sync.WaitGroup
		for i := 0; i < len(parts); i += 2 {
			if i+1 == len(parts) {
				next[i/2] = parts[i]
				continue
			}
			wg2.Add(1)
			go func(i int) {
				defer wg2.Done()
				a, b := parts[i], parts[i+1]
				out := make([]uint32, 0, len(a)+len(b))
				for len(a) > 0 && len(b) > 0 {
					if s.cmpName(b[0], a[0]) < 0 {
						out, b = append(out, b[0]), b[1:]
					} else {
						out, a = append(out, a[0]), a[1:]
					}
				}
				next[i/2] = append(append(out, a...), b...)
			}(i)
		}
		wg2.Wait()
		parts = next
	}
	s.order = parts[0]
}

// FromEntries crea un Store a partir de entradas con rutas completas
// (pruebas y orígenes pequeños). Las carpetas intermedias que no figuran
// como entradas se crean ocultas.
func FromEntries(root string, es []Entry) *Store {
	b := NewBuilder(root)
	dirs := map[string]uint32{}
	norm := func(p string) string {
		return strings.Trim(strings.ReplaceAll(strings.TrimPrefix(p, root), `\`, "/"), "/")
	}
	// Primero las carpetas reales, para poder usarlas como padres.
	var ensure func(rel string) uint32
	ensure = func(rel string) uint32 {
		if rel == "" {
			return NoParent
		}
		if i, ok := dirs[rel]; ok {
			return i
		}
		parent, name := uint32(NoParent), rel
		if j := strings.LastIndexByte(rel, '/'); j >= 0 {
			parent, name = ensure(rel[:j]), rel[j+1:]
		}
		b.mu.Lock()
		i, _ := b.addLocked(parent, []Child{{Name: name, IsDir: true}}, flagVirtual)
		b.mu.Unlock()
		dirs[rel] = i
		return i
	}
	for _, e := range es {
		if !e.IsDir {
			continue
		}
		rel := norm(joinPath(e.Dir, e.Name))
		if i, ok := dirs[rel]; ok {
			b.s.flags[i] &^= flagVirtual
			b.s.mtime[i] = uint32(max(e.MTime, 0))
			continue
		}
		p := ensure(norm(e.Dir))
		i, _ := b.Add(p, []Child{{Name: e.Name, MTime: e.MTime, IsDir: true}})
		dirs[rel] = i
	}
	for _, e := range es {
		if e.IsDir {
			continue
		}
		b.Add(ensure(norm(e.Dir)), []Child{{Name: e.Name, Size: e.Size, MTime: e.MTime}})
	}
	return b.Finish()
}

// ---------- índice completo ----------

// SourceStatus describe el estado de indexado de un origen.
type SourceStatus struct {
	ID        string    `json:"id"`
	Files     int       `json:"files"`
	Folders   int       `json:"folders"`
	Indexing  bool      `json:"indexing"`
	Phase     string    `json:"phase,omitempty"`    // leyendo | ordenando | guardando
	Progress  int       `json:"progress,omitempty"` // elementos leídos en el indexado en curso
	Current   string    `json:"current,omitempty"`  // carpeta que se está leyendo
	LastScan  time.Time `json:"lastScan"`
	Duration  string    `json:"duration,omitempty"`
	LastError string    `json:"lastError,omitempty"`
	Errors    int       `json:"errors"`
}

// Index es el índice completo, seguro para uso concurrente.
type Index struct {
	mu     sync.RWMutex
	stores map[string]*Store
	status map[string]*SourceStatus
	dir    string
	gen    uint64

	cacheMu sync.Mutex
	cache   *cached
}

// New crea un índice vacío que se guardará en dir.
func New(dir string) *Index {
	return &Index{stores: map[string]*Store{}, status: map[string]*SourceStatus{}, dir: dir}
}

// SetIndexing marca un origen como en curso.
func (ix *Index) SetIndexing(id string, on bool) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	st := ix.statusLocked(id)
	st.Indexing = on
	st.Phase, st.Progress, st.Current = "", 0, ""
	if on {
		st.Phase = "leyendo"
	}
}

// SetProgress actualiza el progreso de un indexado en curso.
func (ix *Index) SetProgress(id, phase string, n int, current string) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	st := ix.statusLocked(id)
	st.Phase, st.Progress, st.Current = phase, n, current
}

func (ix *Index) statusLocked(id string) *SourceStatus {
	st, ok := ix.status[id]
	if !ok {
		st = &SourceStatus{ID: id}
		ix.status[id] = st
	}
	return st
}

// Put sustituye el índice de un origen.
func (ix *Index) Put(id string, s *Store, errCount int, lastErr string, took time.Duration) {
	files, folders := s.Counts()
	ix.mu.Lock()
	ix.stores[id] = s
	st := ix.statusLocked(id)
	st.Files, st.Folders = files, folders
	st.LastScan = time.Now()
	st.Indexing, st.Phase, st.Progress, st.Current = false, "", 0, ""
	st.Errors, st.LastError = errCount, lastErr
	if took > 0 {
		st.Duration = took.Round(time.Second).String()
	}
	ix.gen++
	ix.mu.Unlock()
}

// Replace sustituye un origen a partir de entradas (orígenes pequeños y pruebas).
func (ix *Index) Replace(id string, es []Entry, errCount int, lastErr string) {
	root := ""
	if len(es) > 0 && strings.HasPrefix(es[0].Dir, "/") {
		root = "/"
	}
	ix.Put(id, FromEntries(root, es), errCount, lastErr, 0)
}

// SetError registra un error sin cambiar el índice.
func (ix *Index) SetError(id string, errCount int, lastErr string) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	st := ix.statusLocked(id)
	st.Indexing, st.Phase, st.Progress, st.Current = false, "", 0, ""
	st.Errors, st.LastError = errCount, lastErr
}

// Remove elimina un origen del índice.
func (ix *Index) Remove(id string) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	delete(ix.stores, id)
	delete(ix.status, id)
	ix.gen++
	os.Remove(filepath.Join(ix.dir, "index-"+id+".bin"))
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

// Total devuelve el número total de elementos indexados.
func (ix *Index) Total() int {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	n := 0
	for _, s := range ix.stores {
		n += len(s.order)
	}
	return n
}

// Lookup busca un elemento por origen y ruta completa.
func (ix *Index) Lookup(source, path string) (Entry, bool) {
	ix.mu.RLock()
	s := ix.stores[source]
	ix.mu.RUnlock()
	if s == nil {
		return Entry{}, false
	}
	base := path[strings.LastIndexAny(path, `/\`)+1:]
	for i := uint32(0); i < uint32(s.Len()); i++ {
		if s.flags[i]&flagVirtual == 0 && s.name(i) == base && s.PathOf(i) == path {
			return s.entry(source, i), true
		}
	}
	return Entry{}, false
}

// ---------- guardado en disco ----------

const magic = "BUSCARIX2"

// SaveSource guarda un origen en dir/index-<id>.bin.
func (ix *Index) SaveSource(id string) error {
	ix.mu.RLock()
	s := ix.stores[id]
	var stc SourceStatus
	if st := ix.status[id]; st != nil {
		stc = *st
	}
	ix.mu.RUnlock()
	if s == nil {
		return nil
	}
	path := filepath.Join(ix.dir, "index-"+id+".bin")
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	w := bufio.NewWriterSize(f, 1<<20)
	err = writeStore(w, s, &stc)
	if err == nil {
		err = w.Flush()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

func writeStr(w io.Writer, s string) error {
	if err := binary.Write(w, binary.LittleEndian, uint32(len(s))); err != nil {
		return err
	}
	_, err := io.WriteString(w, s)
	return err
}

func readStr(r io.Reader) (string, error) {
	var n uint32
	if err := binary.Read(r, binary.LittleEndian, &n); err != nil {
		return "", err
	}
	if n > 1<<20 {
		return "", errors.New("cadena demasiado larga")
	}
	b := make([]byte, n)
	_, err := io.ReadFull(r, b)
	return string(b), err
}

func asBytes[T uint32 | int64 | uint8](x []T) []byte {
	if len(x) == 0 {
		return nil
	}
	return unsafe.Slice((*byte)(unsafe.Pointer(&x[0])), len(x)*int(unsafe.Sizeof(x[0])))
}

var littleEndian = func() bool { x := uint16(1); return *(*byte)(unsafe.Pointer(&x)) == 1 }()

func writeStore(w io.Writer, s *Store, st *SourceStatus) error {
	if !littleEndian {
		return errors.New("guardar el índice solo está soportado en procesadores little endian")
	}
	if _, err := io.WriteString(w, magic); err != nil {
		return err
	}
	if err := writeStr(w, s.Root); err != nil {
		return err
	}
	for _, v := range []any{uint64(len(s.parent)), uint64(len(s.names)), uint64(len(s.order)), st.LastScan.Unix(), int64(st.Errors)} {
		if err := binary.Write(w, binary.LittleEndian, v); err != nil {
			return err
		}
	}
	if err := writeStr(w, st.LastError); err != nil {
		return err
	}
	if err := writeStr(w, st.Duration); err != nil {
		return err
	}
	for _, b := range [][]byte{s.names, asBytes(s.off), asBytes(s.parent), asBytes(s.size), asBytes(s.mtime), asBytes(s.flags), asBytes(s.order)} {
		if _, err := w.Write(b); err != nil {
			return err
		}
	}
	return nil
}

func readStore(r io.Reader) (*Store, SourceStatus, error) {
	var st SourceStatus
	if !littleEndian {
		return nil, st, errors.New("procesador no soportado")
	}
	m := make([]byte, len(magic))
	if _, err := io.ReadFull(r, m); err != nil || string(m) != magic {
		return nil, st, errors.New("formato de índice desconocido")
	}
	s := &Store{}
	var err error
	if s.Root, err = readStr(r); err != nil {
		return nil, st, err
	}
	var n, nb, no uint64
	var last, errs int64
	for _, p := range []any{&n, &nb, &no, &last, &errs} {
		if err := binary.Read(r, binary.LittleEndian, p); err != nil {
			return nil, st, err
		}
	}
	if n >= 1<<32 || nb >= 1<<32 || no > n {
		return nil, st, errors.New("índice dañado")
	}
	st.LastScan, st.Errors = time.Unix(last, 0), int(errs)
	if st.LastError, err = readStr(r); err != nil {
		return nil, st, err
	}
	if st.Duration, err = readStr(r); err != nil {
		return nil, st, err
	}
	s.names = make([]byte, nb)
	s.off = make([]uint32, n+1)
	s.parent = make([]uint32, n)
	s.size = make([]int64, n)
	s.mtime = make([]uint32, n)
	s.flags = make([]uint8, n)
	s.order = make([]uint32, no)
	for _, b := range [][]byte{s.names, asBytes(s.off), asBytes(s.parent), asBytes(s.size), asBytes(s.mtime), asBytes(s.flags), asBytes(s.order)} {
		if _, err := io.ReadFull(r, b); err != nil {
			return nil, st, err
		}
	}
	// Comprobaciones básicas para no fallar con un fichero dañado.
	if s.off[n] != uint32(nb) {
		return nil, st, errors.New("índice dañado")
	}
	for i := uint64(0); i < n; i++ {
		if s.off[i] > s.off[i+1] || (s.parent[i] != NoParent && uint64(s.parent[i]) >= n) {
			return nil, st, errors.New("índice dañado")
		}
	}
	for _, o := range s.order {
		if uint64(o) >= n {
			return nil, st, errors.New("índice dañado")
		}
	}
	return s, st, nil
}

// Load lee los índices guardados de los orígenes indicados.
func (ix *Index) Load(ids []string) error {
	var errs []string
	for _, id := range ids {
		f, err := os.Open(filepath.Join(ix.dir, "index-"+id+".bin"))
		if err != nil {
			continue
		}
		s, st, err := readStore(bufio.NewReaderSize(f, 1<<20))
		f.Close()
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", id, err))
			continue
		}
		files, folders := s.Counts()
		st.ID, st.Files, st.Folders = id, files, folders
		ix.mu.Lock()
		ix.stores[id] = s
		ix.status[id] = &st
		ix.gen++
		ix.mu.Unlock()
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

// ---------- comparación sin distinguir mayúsculas ----------

func lowerASCII(c byte) byte {
	if 'A' <= c && c <= 'Z' {
		return c + 32
	}
	return c
}

// compareFold compara sin distinguir mayúsculas (ASCII rápido; Unicode si hace falta).
func compareFold(a, b string) int {
	n := min(len(a), len(b))
	for i := 0; i < n; i++ {
		ca, cb := a[i], b[i]
		if ca >= utf8.RuneSelf || cb >= utf8.RuneSelf {
			return strings.Compare(strings.ToLower(a[i:]), strings.ToLower(b[i:]))
		}
		ca, cb = lowerASCII(ca), lowerASCII(cb)
		if ca != cb {
			if ca < cb {
				return -1
			}
			return 1
		}
	}
	return len(a) - len(b)
}

// containsFold indica si s contiene needle (que ya está en minúsculas).
func containsFold(s, needle string) bool {
	if needle == "" {
		return true
	}
	for i := 0; i < len(needle); i++ {
		if needle[i] >= utf8.RuneSelf {
			return strings.Contains(strings.ToLower(s), needle)
		}
	}
	// Con un texto buscado ASCII, los bytes no ASCII del nombre nunca coinciden,
	// así que basta con comparar ASCII sin distinguir mayúsculas.
	n := len(needle)
	first := needle[0]
	for i := 0; i+n <= len(s); i++ {
		if lowerASCII(s[i]) != first {
			continue
		}
		j := 1
		for j < n && lowerASCII(s[i+j]) == needle[j] {
			j++
		}
		if j == n {
			return true
		}
	}
	return false
}

// extIn comprueba la extensión de un candidato contra un conjunto en minúsculas.
func extIn(e *Cand, set map[string]bool) bool {
	if e.IsDir {
		return false
	}
	x := extOf(e.Name)
	if x == "" || len(x) > 16 {
		return false
	}
	var buf [16]byte
	ascii := true
	for i := 0; i < len(x); i++ {
		if x[i] >= utf8.RuneSelf {
			ascii = false
		}
		buf[i] = lowerASCII(x[i])
	}
	if ascii {
		return set[string(buf[:len(x)])]
	}
	return set[strings.ToLower(x)]
}

// Base devuelve el nombre de una ruta (local o FTP).
func Base(p string) string {
	if strings.Contains(p, "://") {
		return p[strings.LastIndexByte(strings.TrimSuffix(p, "/"), '/')+1:]
	}
	return filepath.Base(p)
}
