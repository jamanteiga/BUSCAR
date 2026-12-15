package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jamanteiga/buscar/internal/config"
	"github.com/jamanteiga/buscar/internal/index"
)

func setup(t *testing.T) (*Server, http.Handler, string) {
	t.Helper()
	data, root := t.TempDir(), t.TempDir()
	os.MkdirAll(filepath.Join(root, "Proyecto", "Planos"), 0o755)
	os.WriteFile(filepath.Join(root, "Proyecto", "Planos", "Brida.dwg"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(root, "Proyecto", "Eje.ipt"), []byte("yy"), 0o644)
	os.WriteFile(filepath.Join(root, "notas.txt"), []byte("hola"), 0o644)
	cfg, err := config.Load(data)
	if err != nil {
		t.Fatal(err)
	}
	s := New(cfg, index.New(data), "secreto-de-prueba-123")
	return s, s.Handler(), root
}

func do(h http.Handler, method, url, body string, hdr map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, url, strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:5000"
	r.Host = "localhost:7878"
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

var xb = map[string]string{"X-Buscar": "1", "Content-Type": "application/json"}

func TestFlow(t *testing.T) {
	s, h, root := setup(t)
	// Sin cabecera anti-CSRF se rechaza.
	if w := do(h, "POST", "/api/sources", `{}`, nil); w.Code != http.StatusForbidden {
		t.Fatalf("sin X-Buscar: %d", w.Code)
	}
	body, _ := json.Marshal(config.Source{Type: "local", Path: root})
	if w := do(h, "POST", "/api/sources", string(body), xb); w.Code != 200 {
		t.Fatalf("añadir origen: %d %s", w.Code, w.Body)
	}
	deadline := time.Now().Add(5 * time.Second)
	for s.ix.Total() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	w := do(h, "GET", "/api/search?filter=cad", "", nil)
	var res struct {
		Total int    `json:"total"`
		Items []item `json:"items"`
	}
	json.Unmarshal(w.Body.Bytes(), &res)
	if res.Total != 2 {
		t.Fatalf("filtro CAD: %d %s", res.Total, w.Body)
	}
	w = do(h, "GET", "/api/search?q=&ext=dwg", "", nil)
	json.Unmarshal(w.Body.Bytes(), &res)
	if res.Total != 1 || res.Items[0].Name != "Brida.dwg" {
		t.Fatalf("ext=dwg: %s", w.Body)
	}

	// Metadatos de un fichero indexado.
	w = do(h, "GET", "/api/meta?hash=1&path="+filepath.Join(root, "notas.txt"), "", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "SHA-256") || !strings.Contains(w.Body.String(), "notas.txt") {
		t.Fatalf("meta: %d %s", w.Code, w.Body)
	}
	// Fuera de los orígenes no se permite.
	if w := do(h, "GET", "/api/meta?path=/etc/passwd", "", nil); w.Code != http.StatusForbidden {
		t.Fatalf("meta fuera de origen: %d", w.Code)
	}
	if w := do(h, "POST", "/api/action", `{"action":"open","path":"/etc/passwd"}`, xb); w.Code != http.StatusForbidden {
		t.Fatalf("acción fuera de origen: %d", w.Code)
	}
	esc, _ := json.Marshal(map[string]string{"action": "open", "path": filepath.Join(root, "..", "x")})
	if w := do(h, "POST", "/api/action", string(esc), xb); w.Code != http.StatusForbidden {
		t.Fatalf("acción con ..: %d", w.Code)
	}
	// Descarga.
	w = do(h, "GET", "/api/download?path="+filepath.Join(root, "notas.txt"), "", nil)
	if w.Code != 200 || w.Body.String() != "hola" {
		t.Fatalf("descarga: %d %q", w.Code, w.Body)
	}
}

func TestGuard(t *testing.T) {
	_, h, _ := setup(t)
	// DNS rebinding: Host ajeno desde localhost.
	r := httptest.NewRequest("GET", "/api/info", nil)
	r.RemoteAddr = "127.0.0.1:1"
	r.Host = "malo.example"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("host ajeno: %d", w.Code)
	}
	// Acceso remoto sin token.
	r = httptest.NewRequest("GET", "/api/info", nil)
	r.RemoteAddr = "192.168.1.50:1"
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("remoto sin token: %d", w.Code)
	}
	r = httptest.NewRequest("GET", "/api/info?token=secreto-de-prueba-123", nil)
	r.RemoteAddr = "192.168.1.50:1"
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("remoto con token: %d", w.Code)
	}
}
