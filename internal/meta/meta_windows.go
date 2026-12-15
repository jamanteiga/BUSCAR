//go:build windows

package meta

import (
	"os"
	"strings"
	"syscall"
	"time"
)

func hiddenAttr(info os.FileInfo) bool {
	if d, ok := info.Sys().(*syscall.Win32FileAttributeData); ok {
		return d.FileAttributes&syscall.FILE_ATTRIBUTE_HIDDEN != 0
	}
	return false
}

func platformFields(info os.FileInfo) []Field {
	d, ok := info.Sys().(*syscall.Win32FileAttributeData)
	if !ok {
		return nil
	}
	out := []Field{
		{"Fechas", "Creado", fmtTime(time.Unix(0, d.CreationTime.Nanoseconds()))},
		{"Fechas", "Último acceso", fmtTime(time.Unix(0, d.LastAccessTime.Nanoseconds()))},
	}
	names := []struct {
		bit  uint32
		name string
	}{
		{syscall.FILE_ATTRIBUTE_READONLY, "Solo lectura"},
		{syscall.FILE_ATTRIBUTE_HIDDEN, "Oculto"},
		{syscall.FILE_ATTRIBUTE_SYSTEM, "Sistema"},
		{syscall.FILE_ATTRIBUTE_ARCHIVE, "Archivo"},
		{0x800, "Comprimido"},
		{0x4000, "Cifrado"},
		{syscall.FILE_ATTRIBUTE_REPARSE_POINT, "Punto de reanálisis"},
		{0x1000, "Sin conexión"},
	}
	var attrs []string
	for _, n := range names {
		if d.FileAttributes&n.bit != 0 {
			attrs = append(attrs, n.name)
		}
	}
	if len(attrs) > 0 {
		out = append(out, Field{"Atributos de Windows", "Atributos", strings.Join(attrs, ", ")})
	}
	return out
}
