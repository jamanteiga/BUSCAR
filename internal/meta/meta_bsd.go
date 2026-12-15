//go:build darwin || freebsd || netbsd

package meta

import (
	"os"
	"syscall"
	"time"
)

func platformFields(info os.FileInfo) []Field {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return nil
	}
	out := []Field{
		{"Fechas", "Creado", fmtTime(time.Unix(int64(st.Birthtimespec.Sec), int64(st.Birthtimespec.Nsec)))},
		{"Fechas", "Último acceso", fmtTime(time.Unix(int64(st.Atimespec.Sec), int64(st.Atimespec.Nsec)))},
		{"Fechas", "Cambio de estado", fmtTime(time.Unix(int64(st.Ctimespec.Sec), int64(st.Ctimespec.Nsec)))},
	}
	return append(out, unixOwner(st)...)
}
