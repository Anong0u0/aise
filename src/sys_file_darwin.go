package src

import (
	"os"
	"syscall"
)

func fileID(st os.FileInfo) identity {
	id := st.Sys().(*syscall.Stat_t)
	return identity{uint64(id.Dev), id.Ino, id.Ctimespec.Nano()}
}
