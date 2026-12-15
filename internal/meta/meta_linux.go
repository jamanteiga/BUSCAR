//go:build linux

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
		{"Fechas", "Último acceso", fmtTime(time.Unix(int64(st.Atim.Sec), int64(st.Atim.Nsec)))},
		{"Fechas", "Cambio de estado", fmtTime(time.Unix(int64(st.Ctim.Sec), int64(st.Ctim.Nsec)))},
	}
	return append(out, unixOwner(st)...)
}
