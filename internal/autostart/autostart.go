// Package autostart activa o desactiva el arranque de BUSCAR al iniciar sesión.
package autostart

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const name = "BUSCAR"

func exe() (string, error) {
	p, err := os.Executable()
	if err != nil {
		return "", err
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	return p, nil
}

func linuxFile() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		h, _ := os.UserHomeDir()
		dir = filepath.Join(h, ".config")
	}
	return filepath.Join(dir, "autostart", "buscar.desktop")
}

func macFile() string {
	h, _ := os.UserHomeDir()
	return filepath.Join(h, "Library", "LaunchAgents", "com.buscar.agent.plist")
}

// Enabled indica si el arranque automático está activado.
func Enabled() bool {
	switch runtime.GOOS {
	case "windows":
		out, err := exec.Command("reg", "query", `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`, "/v", name).CombinedOutput()
		return err == nil && strings.Contains(string(out), name)
	case "darwin":
		_, err := os.Stat(macFile())
		return err == nil
	default:
		_, err := os.Stat(linuxFile())
		return err == nil
	}
}

// Set activa o desactiva el arranque automático.
func Set(on bool) error {
	p, err := exe()
	if err != nil {
		return err
	}
	switch runtime.GOOS {
	case "windows":
		key := `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`
		var cmd *exec.Cmd
		if on {
			cmd = exec.Command("reg", "add", key, "/v", name, "/t", "REG_SZ", "/d", fmt.Sprintf(`"%s" -open=false`, p), "/f")
		} else {
			cmd = exec.Command("reg", "delete", key, "/v", name, "/f")
		}
		if out, err := cmd.CombinedOutput(); err != nil && on {
			return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
		}
		return nil
	case "darwin":
		f := macFile()
		if !on {
			os.Remove(f)
			return nil
		}
		plist := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>com.buscar.agent</string>
<key>ProgramArguments</key><array><string>` + xmlEscape(p) + `</string><string>-open=false</string></array>
<key>RunAtLoad</key><true/>
</dict></plist>
`
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			return err
		}
		return os.WriteFile(f, []byte(plist), 0o644)
	default:
		f := linuxFile()
		if !on {
			os.Remove(f)
			return nil
		}
		desktop := "[Desktop Entry]\nType=Application\nName=BUSCAR\nComment=Buscador de ficheros\nExec=\"" + p + "\" -open=false\nTerminal=false\nX-GNOME-Autostart-enabled=true\n"
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			return err
		}
		return os.WriteFile(f, []byte(desktop), 0o644)
	}
}

func xmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	return r.Replace(s)
}
