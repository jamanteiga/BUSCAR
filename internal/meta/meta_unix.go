//go:build !windows

package meta

import (
	"fmt"
	"os"
	"os/user"
	"strconv"
	"syscall"
)

func hiddenAttr(os.FileInfo) bool { return false }

func unixOwner(st *syscall.Stat_t) []Field {
	var out []Field
	uid := strconv.FormatUint(uint64(st.Uid), 10)
	gid := strconv.FormatUint(uint64(st.Gid), 10)
	owner := uid
	if u, err := user.LookupId(uid); err == nil {
		owner = fmt.Sprintf("%s (%s)", u.Username, uid)
	}
	group := gid
	if g, err := user.LookupGroupId(gid); err == nil {
		group = fmt.Sprintf("%s (%s)", g.Name, gid)
	}
	out = append(out,
		Field{"Propietario", "Usuario", owner},
		Field{"Propietario", "Grupo", group},
		Field{"Sistema de ficheros", "Inodo", strconv.FormatUint(uint64(st.Ino), 10)},
		Field{"Sistema de ficheros", "Enlaces duros", strconv.FormatUint(uint64(st.Nlink), 10)},
		Field{"Sistema de ficheros", "Dispositivo", strconv.FormatUint(uint64(st.Dev), 10)},
	)
	return out
}
