// BUSCAR: servicio local que indexa unidades de disco, unidades de red y
// servidores FTP, y ofrece una interfaz web de búsqueda en el navegador.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/jamanteiga/buscar/internal/config"
	"github.com/jamanteiga/buscar/internal/index"
	"github.com/jamanteiga/buscar/internal/server"
)

func main() {
	listen := flag.String("listen", "", "dirección de escucha (por defecto la de config.json, 127.0.0.1:7878)")
	dataDir := flag.String("data", "", "carpeta de datos (configuración e índice)")
	openBrowser := flag.Bool("open", false, "abrir el navegador al arrancar")
	noScan := flag.Bool("no-scan", false, "no reindexar al arrancar")
	version := flag.Bool("version", false, "mostrar la versión")
	flag.Parse()
	if *version {
		fmt.Println("BUSCAR", server.Version)
		return
	}

	dir := *dataDir
	var err error
	if dir == "" {
		dir, err = config.Dir()
	} else {
		err = os.MkdirAll(dir, 0o700)
	}
	if err != nil {
		log.Fatalf("carpeta de datos: %v", err)
	}
	cfg, err := config.Load(dir)
	if err != nil {
		log.Fatalf("configuración: %v", err)
	}
	ix := index.New(dir)
	if err := ix.Load(); err != nil {
		log.Printf("no se pudo leer el índice guardado (se reconstruirá): %v", err)
	}
	token, err := loadToken(dir)
	if err != nil {
		log.Fatalf("token: %v", err)
	}

	addr := *listen
	if addr == "" {
		addr = cfg.Get().Listen
	}
	srv := server.New(cfg, ix, token)
	httpSrv := &http.Server{Addr: addr, Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatalf("no se puede escuchar en %s: %v", addr, err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go srv.Scheduler(ctx)
	if !*noScan {
		srv.ReindexAll()
	}

	url := "http://" + displayAddr(addr)
	log.Printf("BUSCAR %s escuchando en %s  (datos: %s)", server.Version, url, dir)
	if host, _, _ := net.SplitHostPort(addr); !isLoopbackHost(host) {
		log.Printf("Acceso desde otros equipos: http://<ip-de-este-equipo>:%s/?token=%s", port(addr), token)
	}
	if *openBrowser {
		go openURL(url)
	}

	go func() {
		if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()
	<-ctx.Done()
	log.Print("cerrando…")
	sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(sctx)
	if err := ix.Save(); err != nil {
		log.Printf("no se pudo guardar el índice: %v", err)
	}
}

func loadToken(dir string) (string, error) {
	p := filepath.Join(dir, "token")
	if b, err := os.ReadFile(p); err == nil && len(strings.TrimSpace(string(b))) >= 16 {
		return strings.TrimSpace(string(b)), nil
	}
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	t := hex.EncodeToString(b)
	return t, os.WriteFile(p, []byte(t), 0o600)
}

func isLoopbackHost(h string) bool {
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func displayAddr(addr string) string {
	h, p, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	if h == "" || h == "0.0.0.0" || h == "::" {
		h = "localhost"
	}
	return net.JoinHostPort(h, p)
}

func port(addr string) string {
	_, p, _ := net.SplitHostPort(addr)
	return p
}

func openURL(u string) {
	time.Sleep(300 * time.Millisecond)
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", u)
	case "darwin":
		cmd = exec.Command("open", u)
	default:
		cmd = exec.Command("xdg-open", u)
	}
	_ = cmd.Start()
}
