// Package crawl recorre los orígenes (discos locales, unidades de red y FTP)
// y construye su índice compacto.
package crawl

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jamanteiga/buscar/internal/config"
	"github.com/jamanteiga/buscar/internal/index"
	"github.com/jlaffaye/ftp"
)

// Progress se llama de vez en cuando durante el rastreo.
type Progress func(phase string, count int, current string)

// Result del rastreo de un origen.
type Result struct {
	Store   *index.Store
	Errors  int
	LastErr string
}

// Run rastrea un origen.
func Run(ctx context.Context, src config.Source, defaultExclude []string, prog Progress) (Result, error) {
	excl := append(append([]string(nil), defaultExclude...), src.Exclude...)
	switch src.Type {
	case config.SourceLocal, "":
		return walkLocal(ctx, src.Path, excl, src.Workers, prog)
	case config.SourceFTP:
		return walkFTP(ctx, src, excl, prog)
	}
	return Result{}, fmt.Errorf("tipo de origen desconocido: %s", src.Type)
}

func excluded(full, name string, excl []string) bool {
	for _, x := range excl {
		if x == "" {
			continue
		}
		if strings.ContainsAny(x, `/\`) {
			if strings.EqualFold(filepath.Clean(full), filepath.Clean(x)) {
				return true
			}
			continue
		}
		if ok, _ := filepath.Match(strings.ToLower(x), strings.ToLower(name)); ok {
			return true
		}
	}
	return false
}

type dirJob struct {
	node uint32
	path string
}

// walkLocal recorre una carpeta con varios lectores en paralelo (útil en
// discos SSD y, sobre todo, en unidades de red).
func walkLocal(ctx context.Context, root string, excl []string, workers int, prog Progress) (Result, error) {
	root = filepath.Clean(root)
	if st, err := os.Stat(root); err != nil {
		return Result{}, fmt.Errorf("no se puede acceder a %s: %v", root, err)
	} else if !st.IsDir() {
		return Result{}, fmt.Errorf("%s no es una carpeta", root)
	}
	if workers <= 0 {
		workers = 16
	}
	b := index.NewBuilder(root)

	var (
		mu      sync.Mutex
		cond    = sync.NewCond(&mu)
		queue   = []dirJob{{index.NoParent, root}}
		active  int
		errs    int64
		lastErr atomic.Value
		current atomic.Value
		fatal   error
	)
	current.Store(root)
	lastErr.Store("")

	done := make(chan struct{})
	go func() { // informe de progreso
		t := time.NewTicker(300 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				if prog != nil {
					prog("leyendo", b.Count(), current.Load().(string))
				}
			}
		}
	}()

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				mu.Lock()
				for len(queue) == 0 && active > 0 && fatal == nil && ctx.Err() == nil {
					cond.Wait()
				}
				if len(queue) == 0 || fatal != nil || ctx.Err() != nil {
					mu.Unlock()
					cond.Broadcast()
					return
				}
				// LIFO: recorrido en profundidad, que mantiene la cola pequeña.
				job := queue[len(queue)-1]
				queue = queue[:len(queue)-1]
				active++
				mu.Unlock()

				current.Store(job.path)
				kids, subdirs, err := readDir(job.path, excl)
				if err != nil {
					atomic.AddInt64(&errs, 1)
					lastErr.Store(err.Error())
				}
				var newJobs []dirJob
				if len(kids) > 0 {
					first, aerr := b.Add(job.node, kids)
					if aerr != nil {
						mu.Lock()
						fatal = aerr
						mu.Unlock()
					}
					for _, k := range subdirs {
						newJobs = append(newJobs, dirJob{first + uint32(k), filepath.Join(job.path, kids[k].Name)})
					}
				}
				mu.Lock()
				queue = append(queue, newJobs...)
				active--
				mu.Unlock()
				cond.Broadcast()
			}
		}()
	}
	// Despierta a los trabajadores si se cancela.
	go func() {
		select {
		case <-ctx.Done():
			cond.Broadcast()
		case <-done:
		}
	}()
	wg.Wait()
	close(done)
	if fatal != nil {
		return Result{}, fatal
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if prog != nil {
		prog("ordenando", b.Count(), "")
	}
	return Result{Store: b.Finish(), Errors: int(errs), LastErr: lastErr.Load().(string)}, nil
}

// readDir lee una carpeta y devuelve sus elementos y qué posiciones son carpetas.
func readDir(dir string, excl []string) ([]index.Child, []int, error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	var kids []index.Child
	var subdirs []int
	var firstErr error
	for {
		ents, err := f.ReadDir(4096)
		for _, d := range ents {
			name := d.Name()
			isDir := d.IsDir()
			if isDir && excluded(filepath.Join(dir, name), name, excl) {
				continue
			}
			// En Windows, Info() no hace otra llamada al sistema; en Unix hace lstat.
			info, ierr := d.Info()
			k := index.Child{Name: name, IsDir: isDir}
			if ierr == nil {
				k.MTime = info.ModTime().Unix()
				if !isDir {
					k.Size = info.Size()
				}
			} else if firstErr == nil {
				firstErr = ierr
			}
			if isDir {
				subdirs = append(subdirs, len(kids))
			}
			kids = append(kids, k)
		}
		if err == io.EOF || len(ents) == 0 {
			break
		}
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			break
		}
	}
	return kids, subdirs, firstErr
}

// FTPURL construye la URL base ftp://host:puerto de un origen.
func FTPURL(src config.Source) string {
	port := src.Port
	if port == 0 {
		port = 21
	}
	u := url.URL{Scheme: "ftp", Host: net.JoinHostPort(src.Host, strconv.Itoa(port))}
	if src.User != "" && src.User != "anonymous" {
		u.User = url.User(src.User)
	}
	return u.String()
}

// DialFTP abre una conexión FTP autenticada.
func DialFTP(ctx context.Context, src config.Source) (*ftp.ServerConn, error) {
	port := src.Port
	if port == 0 {
		port = 21
	}
	c, err := ftp.Dial(net.JoinHostPort(src.Host, strconv.Itoa(port)), ftp.DialWithContext(ctx), ftp.DialWithTimeout(15*time.Second))
	if err != nil {
		return nil, fmt.Errorf("no se puede conectar al FTP %s: %v", src.Host, err)
	}
	user, pass := src.User, src.Password
	if user == "" {
		user, pass = "anonymous", "anonymous"
	}
	if err := c.Login(user, pass); err != nil {
		c.Quit()
		return nil, fmt.Errorf("error de autenticación FTP: %v", err)
	}
	return c, nil
}

func walkFTP(ctx context.Context, src config.Source, excl []string, prog Progress) (Result, error) {
	var res Result
	c, err := DialFTP(ctx, src)
	if err != nil {
		return res, err
	}
	defer c.Quit()
	root := src.Path
	if root == "" {
		root = "/"
	}
	b := index.NewBuilder(strings.TrimSuffix(FTPURL(src)+path.Clean("/"+root), "/") + "/")
	stack := []dirJob{{index.NoParent, root}}
	last := time.Now()
	for len(stack) > 0 {
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		job := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		list, err := c.List(job.path)
		if err != nil {
			res.Errors++
			res.LastErr = err.Error()
			continue
		}
		var kids []index.Child
		var subdirs []int
		for _, it := range list {
			if it.Name == "." || it.Name == ".." {
				continue
			}
			isDir := it.Type == ftp.EntryTypeFolder
			if isDir && excluded(path.Join(job.path, it.Name), it.Name, excl) {
				continue
			}
			k := index.Child{Name: it.Name, MTime: it.Time.Unix(), IsDir: isDir}
			if !isDir {
				k.Size = int64(it.Size)
			}
			if isDir {
				subdirs = append(subdirs, len(kids))
			}
			kids = append(kids, k)
		}
		if len(kids) == 0 {
			continue
		}
		first, err := b.Add(job.node, kids)
		if err != nil {
			return res, err
		}
		for _, k := range subdirs {
			stack = append(stack, dirJob{first + uint32(k), path.Join(job.path, kids[k].Name)})
		}
		if prog != nil && time.Since(last) > 300*time.Millisecond {
			last = time.Now()
			prog("leyendo", b.Count(), job.path)
		}
	}
	if prog != nil {
		prog("ordenando", b.Count(), "")
	}
	res.Store = b.Finish()
	return res, nil
}
