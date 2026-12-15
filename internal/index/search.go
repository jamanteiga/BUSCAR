package index

import (
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

// Cand es el candidato que evalúan las condiciones de búsqueda. Se reutiliza
// para no reservar memoria por cada elemento.
type Cand struct {
	Source string
	Name   string
	IsDir  bool
	Size   int64
	MTime  int64
	store  *Store
	node   uint32
	path   string
}

// Path devuelve la ruta completa (se calcula solo si una condición la necesita).
func (c *Cand) Path() string {
	if c.path == "" && c.store != nil {
		c.path = c.store.PathOf(c.node)
	}
	return c.path
}

// Ext devuelve la extensión en minúsculas.
func (c *Cand) Ext() string {
	if c.IsDir {
		return ""
	}
	return strings.ToLower(extOf(c.Name))
}

// NewCand crea un candidato suelto (por ejemplo, ficheros de una web).
func NewCand(name, path string, isDir bool, size, mtime int64) *Cand {
	return &Cand{Name: name, path: path, IsDir: isDir, Size: size, MTime: mtime}
}

type hits struct {
	id    string
	store *Store
	nodes []uint32 // ordenados según la clave pedida (ascendente)
}

type cached struct {
	key  string
	gen  uint64
	list []hits
	at   time.Time
}

// Search ejecuta una consulta sobre el índice. Recorre todos los elementos en
// paralelo, en el orden por nombre ya calculado, de modo que con el orden por
// nombre no hace falta ordenar los resultados.
func (ix *Index) Search(q string, opt Options) (Result, error) {
	start := time.Now()
	m, err := Compile(q, opt)
	if err != nil {
		return Result{}, err
	}
	ix.mu.RLock()
	gen := ix.gen
	type src struct {
		id string
		s  *Store
	}
	var srcs []src
	want := map[string]bool{}
	for _, s := range opt.Sources {
		want[s] = true
	}
	for id, s := range ix.stores {
		if len(want) == 0 || want[id] {
			srcs = append(srcs, src{id, s})
		}
	}
	ix.mu.RUnlock()
	slices.SortFunc(srcs, func(a, b src) int { return strings.Compare(a.id, b.id) })

	key := q + "\x00" + optKey(opt)
	ix.cacheMu.Lock()
	c := ix.cache
	ix.cacheMu.Unlock()
	var list []hits
	if c != nil && c.key == key && c.gen == gen {
		list = c.list
	} else {
		for _, x := range srcs {
			h := hits{id: x.id, store: x.s, nodes: scan(x.id, x.s, m)}
			sortHits(&h, opt.Sort)
			list = append(list, h)
		}
		ix.cacheMu.Lock()
		ix.cache = &cached{key: key, gen: gen, list: list, at: time.Now()}
		ix.cacheMu.Unlock()
	}

	total := 0
	for _, h := range list {
		total += len(h.nodes)
	}
	if opt.Limit <= 0 {
		opt.Limit = 500
	}
	if opt.Offset < 0 {
		opt.Offset = 0
	}
	items := page(list, opt)
	return Result{Total: total, Items: items, Elapsed: time.Since(start).Round(time.Microsecond).String()}, nil
}

func optKey(o Options) string {
	b := []byte{0, 0, 0, 0, 0}
	for i, v := range []bool{o.MatchCase, o.MatchPath, o.WholeWord, o.Regex, o.Desc} {
		if v {
			b[i] = 1
		}
	}
	return string(b) + o.Sort + "\x00" + strings.Join(o.Sources, ",")
}

// scan evalúa la consulta sobre todos los nodos de un origen en paralelo.
func scan(id string, s *Store, m func(*Cand) bool) []uint32 {
	ord := s.order
	if len(ord) == 0 {
		return nil
	}
	const chunk = 1 << 15
	nChunks := (len(ord) + chunk - 1) / chunk
	results := make([][]uint32, nChunks)
	workers := min(runtime.GOMAXPROCS(0), nChunks)
	var next int
	var mu sync.Mutex
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c := Cand{Source: id, store: s}
			for {
				mu.Lock()
				k := next
				next++
				mu.Unlock()
				if k >= nChunks {
					return
				}
				var out []uint32
				for _, i := range ord[k*chunk : min((k+1)*chunk, len(ord))] {
					c.node, c.path = i, ""
					c.Name = s.name(i)
					c.IsDir = s.flags[i]&flagDir != 0
					c.Size = s.size[i]
					c.MTime = int64(s.mtime[i])
					if m(&c) {
						out = append(out, i)
					}
				}
				results[k] = out
			}
		}()
	}
	wg.Wait()
	n := 0
	for _, r := range results {
		n += len(r)
	}
	all := make([]uint32, 0, n)
	for _, r := range results {
		all = append(all, r...)
	}
	return all
}

// sortHits ordena los resultados según la clave (ya vienen por nombre).
func sortHits(h *hits, by string) {
	s := h.store
	switch by {
	case "size":
		slices.SortStableFunc(h.nodes, func(a, b uint32) int { return cmpInt(s.size[a], s.size[b]) })
	case "date":
		slices.SortStableFunc(h.nodes, func(a, b uint32) int { return cmpInt(int64(s.mtime[a]), int64(s.mtime[b])) })
	case "ext":
		slices.SortStableFunc(h.nodes, func(a, b uint32) int {
			if s.isDir(a) != s.isDir(b) {
				if s.isDir(a) {
					return -1
				}
				return 1
			}
			return compareFold(extOf(s.name(a)), extOf(s.name(b)))
		})
	case "path":
		// Se calcula la ruta de cada carpeta una sola vez.
		dirPath := map[uint32]string{}
		pathOf := func(n uint32) string {
			p := s.parent[n]
			if v, ok := dirPath[p]; ok {
				return v
			}
			v := strings.ToLower(s.DirOf(n))
			dirPath[p] = v
			return v
		}
		keys := make(map[uint32]string, len(h.nodes))
		for _, n := range h.nodes {
			keys[n] = pathOf(n)
		}
		slices.SortStableFunc(h.nodes, func(a, b uint32) int { return strings.Compare(keys[a], keys[b]) })
	}
}

func cmpInt(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// page mezcla los resultados de varios orígenes y devuelve solo la página pedida.
func page(list []hits, opt Options) []Entry {
	if len(list) == 1 {
		h := list[0]
		n := len(h.nodes)
		var out []Entry
		for k := opt.Offset; k < n && len(out) < opt.Limit; k++ {
			idx := k
			if opt.Desc {
				idx = n - 1 - k
			}
			out = append(out, h.store.entry(h.id, h.nodes[idx]))
		}
		return out
	}
	less := func(a hits, i uint32, b hits, j uint32) bool {
		var c int
		switch opt.Sort {
		case "size":
			c = cmpInt(a.store.size[i], b.store.size[j])
		case "date":
			c = cmpInt(int64(a.store.mtime[i]), int64(b.store.mtime[j]))
		case "path":
			c = compareFold(a.store.DirOf(i), b.store.DirOf(j))
		case "ext":
			c = compareFold(extOf(a.store.name(i)), extOf(b.store.name(j)))
		}
		if c == 0 {
			da, db := a.store.isDir(i), b.store.isDir(j)
			if da != db {
				if da {
					c = -1
				} else {
					c = 1
				}
			} else {
				c = compareFold(a.store.name(i), b.store.name(j))
			}
		}
		if opt.Desc {
			return c > 0
		}
		return c < 0
	}
	pos := make([]int, len(list))
	at := func(h int) uint32 {
		n := len(list[h].nodes)
		if opt.Desc {
			return list[h].nodes[n-1-pos[h]]
		}
		return list[h].nodes[pos[h]]
	}
	var out []Entry
	for k := 0; len(out) < opt.Limit; k++ {
		best := -1
		for h := range list {
			if pos[h] >= len(list[h].nodes) {
				continue
			}
			if best < 0 || less(list[h], at(h), list[best], at(best)) {
				best = h
			}
		}
		if best < 0 {
			break
		}
		if k >= opt.Offset {
			out = append(out, list[best].store.entry(list[best].id, at(best)))
		}
		pos[best]++
	}
	return out
}
