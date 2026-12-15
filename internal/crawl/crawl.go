// Package crawl recorre los orígenes (discos locales, unidades de red y FTP)
// y genera las entradas del índice.
package crawl

import (
	"context"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jamanteiga/buscar/internal/config"
	"github.com/jamanteiga/buscar/internal/index"
	"github.com/jlaffaye/ftp"
)

// Result del rastreo de un origen.
type Result struct {
	Entries []index.Entry
	Errors  int
	LastErr string
}

// Run rastrea un origen.
func Run(ctx context.Context, src config.Source, defaultExclude []string) (Result, error) {
	excl := append(append([]string(nil), defaultExclude...), src.Exclude...)
	switch src.Type {
	case config.SourceLocal, "":
		return walkLocal(ctx, src.Path, excl)
	case config.SourceFTP:
		return walkFTP(ctx, src, excl)
	}
	return Result{}, fmt.Errorf("tipo de origen desconocido: %s", src.Type)
}

func excluded(full, name string, excl []string) bool {
	for _, x := range excl {
		if x == "" {
			continue
		}
		if strings.ContainsAny(x, `/\`) {
			if full == x || strings.EqualFold(filepath.Clean(full), filepath.Clean(x)) {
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

func walkLocal(ctx context.Context, root string, excl []string) (Result, error) {
	var res Result
	root = filepath.Clean(root)
	if _, err := os.Stat(root); err != nil {
		return res, fmt.Errorf("no se puede acceder a %s: %v", root, err)
	}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			res.Errors++
			res.LastErr = err.Error()
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if p == root {
			return nil
		}
		if d.IsDir() && excluded(p, d.Name(), excl) {
			return fs.SkipDir
		}
		info, err := d.Info()
		if err != nil {
			res.Errors++
			res.LastErr = err.Error()
			return nil
		}
		e := index.Entry{Dir: filepath.Dir(p), Name: d.Name(), MTime: info.ModTime().Unix(), IsDir: d.IsDir()}
		if !d.IsDir() {
			e.Size = info.Size()
		}
		res.Entries = append(res.Entries, e)
		// No seguir enlaces simbólicos a carpetas (WalkDir ya no los sigue).
		return nil
	})
	if err != nil && ctx.Err() == nil {
		return res, err
	}
	return res, ctx.Err()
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

func walkFTP(ctx context.Context, src config.Source, excl []string) (Result, error) {
	var res Result
	c, err := DialFTP(ctx, src)
	if err != nil {
		return res, err
	}
	defer c.Quit()
	base := FTPURL(src)
	root := src.Path
	if root == "" {
		root = "/"
	}
	stack := []string{root}
	for len(stack) > 0 {
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		dir := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		list, err := c.List(dir)
		if err != nil {
			res.Errors++
			res.LastErr = err.Error()
			continue
		}
		for _, it := range list {
			if it.Name == "." || it.Name == ".." {
				continue
			}
			full := path.Join(dir, it.Name)
			isDir := it.Type == ftp.EntryTypeFolder
			if isDir && excluded(full, it.Name, excl) {
				continue
			}
			e := index.Entry{Dir: base + dir, Name: it.Name, MTime: it.Time.Unix(), IsDir: isDir}
			if !isDir {
				e.Size = int64(it.Size)
			}
			res.Entries = append(res.Entries, e)
			if isDir {
				stack = append(stack, full)
			}
		}
	}
	return res, nil
}
