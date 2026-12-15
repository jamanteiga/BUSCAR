// Package meta lee (solo lectura) los metadatos de un fichero: datos del
// sistema de ficheros, tipo, permisos, propietario, y propiedades genéricas
// de imágenes y documentos de Office. Nunca modifica el fichero.
package meta

import (
	"archive/zip"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"hash"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Field es un metadato (grupo, nombre, valor).
type Field struct {
	Group string `json:"group"`
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Read devuelve todos los metadatos disponibles de path. Si withHash es
// true calcula también MD5, SHA-1 y SHA-256 (puede tardar en ficheros grandes).
func Read(path string, withHash bool) ([]Field, error) {
	var out []Field
	add := func(g, n, v string) {
		if v != "" {
			out = append(out, Field{g, n, v})
		}
	}
	lst, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	info := lst
	if lst.Mode()&os.ModeSymlink != 0 {
		if t, err := os.Readlink(path); err == nil {
			add("General", "Destino del enlace", t)
		}
		if st, err := os.Stat(path); err == nil {
			info = st
		}
	}

	g := "General"
	add(g, "Nombre", info.Name())
	add(g, "Carpeta", filepath.Dir(path))
	add(g, "Ruta completa", path)
	if info.IsDir() {
		add(g, "Tipo", "Carpeta")
	} else {
		ext := strings.ToLower(filepath.Ext(path))
		add(g, "Extensión", ext)
		add(g, "Tipo", describeType(path, ext))
		add(g, "Tamaño", fmt.Sprintf("%s (%d bytes)", HumanSize(info.Size()), info.Size()))
	}

	g = "Fechas"
	add(g, "Modificado", fmtTime(info.ModTime()))
	for _, f := range platformFields(info) {
		out = append(out, f)
	}

	g = "Permisos"
	add(g, "Modo", info.Mode().String())
	add(g, "Octal", fmt.Sprintf("%04o", info.Mode().Perm()))
	add(g, "Solo lectura", siNo(info.Mode().Perm()&0o200 == 0))
	add(g, "Oculto", siNo(strings.HasPrefix(info.Name(), ".") || hiddenAttr(info)))

	if info.IsDir() {
		if ents, err := os.ReadDir(path); err == nil {
			files, dirs := 0, 0
			for _, e := range ents {
				if e.IsDir() {
					dirs++
				} else {
					files++
				}
			}
			add("Contenido", "Ficheros", fmt.Sprint(files))
			add("Contenido", "Subcarpetas", fmt.Sprint(dirs))
		}
		return out, nil
	}

	out = append(out, imageFields(path)...)
	out = append(out, officeFields(path)...)
	if withHash {
		out = append(out, hashFields(path)...)
	}
	return out, nil
}

func siNo(b bool) string {
	if b {
		return "Sí"
	}
	return "No"
}

func fmtTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Local().Format("02/01/2006 15:04:05")
}

// HumanSize formatea bytes en KB/MB/GB.
func HumanSize(n int64) string {
	const u = 1024
	if n < u {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(u), 0
	for m := n / u; m >= u; m /= u {
		div *= u
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

var cadNames = map[string]string{
	".ipt":    "Pieza de Autodesk Inventor",
	".iam":    "Ensamblaje de Autodesk Inventor",
	".idw":    "Plano de Autodesk Inventor",
	".ipj":    "Proyecto de Autodesk Inventor",
	".drw":    "Plano CAD (DRW)",
	".dwg":    "Dibujo AutoCAD (DWG)",
	".dgn":    "Diseño MicroStation (DGN)",
	".sldprt": "Pieza de SolidWorks",
	".sldasm": "Ensamblaje de SolidWorks",
	".slddrw": "Plano de SolidWorks",
}

func describeType(path, ext string) string {
	if n, ok := cadNames[ext]; ok {
		return n
	}
	if t := mime.TypeByExtension(ext); t != "" {
		return t
	}
	f, err := os.Open(path)
	if err != nil {
		return "Fichero"
	}
	defer f.Close()
	buf := make([]byte, 512)
	n, _ := f.Read(buf)
	return http.DetectContentType(buf[:n])
}

func imageFields(path string) []Field {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	cfg, format, err := image.DecodeConfig(f)
	if err != nil {
		return nil
	}
	return []Field{
		{"Imagen", "Formato", strings.ToUpper(format)},
		{"Imagen", "Dimensiones", fmt.Sprintf("%d x %d píxeles", cfg.Width, cfg.Height)},
	}
}

// officeFields lee docProps/core.xml y app.xml de documentos OOXML
// (docx, xlsx, pptx...), que son metadatos genéricos del documento.
func officeFields(path string) []Field {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".docx", ".docm", ".xlsx", ".xlsm", ".pptx", ".pptm", ".dotx", ".xltx", ".potx", ".vsdx":
	default:
		return nil
	}
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil
	}
	defer zr.Close()
	var out []Field
	for _, zf := range zr.File {
		if zf.Name != "docProps/core.xml" && zf.Name != "docProps/app.xml" {
			continue
		}
		rc, err := zf.Open()
		if err != nil {
			continue
		}
		out = append(out, flatXML(io.LimitReader(rc, 1<<20))...)
		rc.Close()
	}
	return out
}

var officeLabels = map[string]string{
	"title": "Título", "subject": "Asunto", "creator": "Autor", "keywords": "Palabras clave",
	"description": "Descripción", "lastModifiedBy": "Modificado por", "revision": "Revisión",
	"created": "Creado", "modified": "Modificado", "category": "Categoría",
	"Application": "Aplicación", "Company": "Empresa", "Pages": "Páginas", "Words": "Palabras",
	"Slides": "Diapositivas", "TotalTime": "Tiempo de edición (min)", "AppVersion": "Versión de la aplicación",
	"Manager": "Responsable", "lastPrinted": "Última impresión", "contentStatus": "Estado",
}

func flatXML(r io.Reader) []Field {
	var out []Field
	dec := xml.NewDecoder(r)
	var cur string
	depth := 0
	for {
		tok, err := dec.Token()
		if err != nil {
			return out
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			cur = t.Name.Local
		case xml.EndElement:
			depth--
			cur = ""
		case xml.CharData:
			v := strings.TrimSpace(string(t))
			if v == "" || cur == "" || depth != 2 {
				continue
			}
			name := officeLabels[cur]
			if name == "" {
				name = cur
			}
			out = append(out, Field{"Documento", name, v})
		}
	}
}

func hashFields(path string) []Field {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	hs := []hash.Hash{md5.New(), sha1.New(), sha256.New()}
	if _, err := io.Copy(io.MultiWriter(hs[0], hs[1], hs[2]), f); err != nil {
		return nil
	}
	return []Field{
		{"Huellas", "MD5", hex.EncodeToString(hs[0].Sum(nil))},
		{"Huellas", "SHA-1", hex.EncodeToString(hs[1].Sum(nil))},
		{"Huellas", "SHA-256", hex.EncodeToString(hs[2].Sum(nil))},
	}
}
