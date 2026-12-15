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
	"io"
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
	openBrowser := flag.Bool("open", true, "abrir el navegador al arrancar (-open=false para no abrirlo)")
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
		fatal(fmt.Sprintf("Carpeta de datos: %v", err))
	}
	// El registro va también a un fichero (en Windows no hay ventana de consola).
	if lf, err := os.OpenFile(filepath.Join(dir, "buscar.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
		if st, _ := lf.Stat(); st != nil && st.Size() > 5<<20 {
			lf.Truncate(0)
		}
		log.SetOutput(io.MultiWriter(lf, os.Stderr))
	}
	cfg, err := config.Load(dir)
	if err != nil {
		fatal(fmt.Sprintf("Configuración: %v", err))
	}
	ix := index.New(dir)
	var ids []string
	for _, src := range cfg.Get().Sources {
		ids = append(ids, src.ID)
	}
	t0 := time.Now()
	if err := ix.Load(ids); err != nil {
		log.Printf("no se pudo leer parte del índice guardado (se reconstruirá): %v", err)
	}
	log.Printf("índice cargado: %d elementos en %s", ix.Total(), time.Since(t0).Round(time.Millisecond))
	token, err := loadToken(dir)
	if err != nil {
		fatal(fmt.Sprintf("Token: %v", err))
	}

	addr := *listen
	if addr == "" {
		addr = cfg.Get().Listen
	}
	srv := server.New(cfg, ix, token)
	httpSrv := &http.Server{Addr: addr, Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		// ¿Ya hay un BUSCAR funcionando? Entonces solo se abre el navegador.
		url := "http://" + displayAddr(addr)
		if r, herr := (&http.Client{Timeout: 2 * time.Second}).Get(url + "/api/info"); herr == nil {
			r.Body.Close()
			log.Printf("BUSCAR ya está en marcha en %s", url)
			if *openBrowser {
				openURL(url)
			}
			return
		}
		fatal(fmt.Sprintf("No se puede usar la dirección %s: %v", addr, err))
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	server.Quit = stop
	go srv.Scheduler(ctx)
	if !*noScan {
		srv.ReindexStale()
	}

	url := "http://" + displayAddr(addr)
	log.Printf("BUSCAR %s escuchando en %s  (datos: %s)", server.Version, url, dir)
	if host, _, _ := net.SplitHostPort(addr); !isLoopbackHost(host) {
		log.Printf("Acceso desde otros equipos: http://<ip-de-este-equipo>:%s/?token=%s", port(addr), token)
	}
	if *openBrowser {
		go func() { time.Sleep(300 * time.Millisecond); openURL(url) }()
	}

	go func() {
		if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			fatal("Error del servidor: " + err.Error())
		}
	}()
	<-ctx.Done()
	log.Print("cerrando…")
	sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(sctx)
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

// fatal muestra el error y termina (en Windows con un cuadro de diálogo).
func fatal(msg string) {
	log.Print(msg)
	showError(msg)
	os.Exit(1)
}

func openURL(u string) {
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
