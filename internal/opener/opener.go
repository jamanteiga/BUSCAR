// Package opener abre, ejecuta o muestra en su carpeta un fichero usando las
// herramientas del sistema operativo donde se ejecuta el servicio.
package opener

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// Open abre el fichero o carpeta con la aplicación predeterminada.
func Open(path string) error {
	if _, err := os.Stat(path); err != nil {
		return err
	}
	switch runtime.GOOS {
	case "windows":
		return start("rundll32.exe", "url.dll,FileProtocolHandler", path)
	case "darwin":
		return start("open", path)
	default:
		return start("xdg-open", path)
	}
}

// Execute ejecuta el fichero. Si no es un ejecutable, lo abre con la
// aplicación asociada (igual que hacer doble clic).
func Execute(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return Open(path)
	}
	dir := filepath.Dir(path)
	switch runtime.GOOS {
	case "windows":
		ext := strings.ToLower(filepath.Ext(path))
		switch ext {
		case ".exe", ".com":
			return startIn(dir, path)
		case ".bat", ".cmd":
			return startIn(dir, "cmd.exe", "/c", "start", "", path)
		}
		return Open(path)
	default:
		if info.Mode()&0o111 != 0 {
			return startIn(dir, path)
		}
		return Open(path)
	}
}

// Reveal abre la carpeta que contiene el fichero (y lo selecciona si se puede).
func Reveal(path string) error {
	if _, err := os.Stat(path); err != nil {
		return err
	}
	switch runtime.GOOS {
	case "windows":
		return start("explorer.exe", "/select,", path)
	case "darwin":
		return start("open", "-R", path)
	default:
		return start("xdg-open", filepath.Dir(path))
	}
}

func start(name string, args ...string) error { return startIn("", name, args...) }

func startIn(dir, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, nil, nil
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("no se pudo lanzar %s: %v", name, err)
	}
	go cmd.Wait() // evita procesos zombi
	return nil
}
