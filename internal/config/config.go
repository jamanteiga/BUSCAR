// Package config guarda la configuración de BUSCAR (orígenes a indexar,
// dirección de escucha, etc.) en un fichero JSON en la carpeta del usuario.
package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

// Tipos de origen soportados.
const (
	SourceLocal = "local" // unidad local, carpeta o unidad de red montada / ruta UNC
	SourceFTP   = "ftp"   // servidor FTP
)

// Source es un origen que se indexa.
type Source struct {
	ID       string   `json:"id"`
	Type     string   `json:"type"`
	Name     string   `json:"name"`
	Path     string   `json:"path"`               // ruta local o UNC, o ruta inicial en FTP
	Host     string   `json:"host,omitempty"`     // solo FTP
	Port     int      `json:"port,omitempty"`     // solo FTP
	User     string   `json:"user,omitempty"`     // solo FTP
	Password string   `json:"password,omitempty"` // solo FTP
	Exclude  []string `json:"exclude,omitempty"`  // patrones de carpetas a excluir
	Workers  int      `json:"workers,omitempty"`  // lectores en paralelo (0 = automático)
	Enabled  bool     `json:"enabled"`
}

// Config es la configuración completa.
type Config struct {
	Listen         string   `json:"listen"`
	Sources        []Source `json:"sources"`
	RescanMinutes  int      `json:"rescanMinutes"`  // 0 = sin reindexado automático (por defecto cada 12 h)
	DefaultExclude []string `json:"defaultExclude"` // carpetas excluidas siempre
}

// Store gestiona la carga y guardado concurrente de la configuración.
type Store struct {
	mu   sync.RWMutex
	path string
	cfg  Config
}

// Dir devuelve la carpeta de datos de BUSCAR.
func Dir() (string, error) {
	if d := os.Getenv("BUSCAR_HOME"); d != "" {
		return d, os.MkdirAll(d, 0o700)
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	d := filepath.Join(base, "buscar")
	return d, os.MkdirAll(d, 0o700)
}

func defaults() Config {
	return Config{
		Listen:        "127.0.0.1:7878",
		RescanMinutes: 720,
		DefaultExclude: []string{
			"$Recycle.Bin", "System Volume Information", ".git", "node_modules",
			"/proc", "/sys", "/dev", "/run",
		},
	}
}

// Load abre (o crea) la configuración en dir.
func Load(dir string) (*Store, error) {
	s := &Store{path: filepath.Join(dir, "config.json"), cfg: defaults()}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, s.save()
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &s.cfg); err != nil {
		return nil, err
	}
	if s.cfg.Listen == "" {
		s.cfg.Listen = defaults().Listen
	}
	return s, nil
}

// Get devuelve una copia de la configuración.
func (s *Store) Get() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c := s.cfg
	c.Sources = append([]Source(nil), s.cfg.Sources...)
	c.DefaultExclude = append([]string(nil), s.cfg.DefaultExclude...)
	return c
}

// Update aplica fn a la configuración y la guarda.
func (s *Store) Update(fn func(*Config) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := fn(&s.cfg); err != nil {
		return err
	}
	return s.save()
}

func (s *Store) save() error {
	b, err := json.MarshalIndent(s.cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// NewID genera un identificador corto aleatorio.
func NewID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
