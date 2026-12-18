package src

import (
	"os"
	"syscall"
)

func fileID(_ *os.File, st os.FileInfo) identity {
	id := st.Sys().(*syscall.Stat_t)
	return identity{uint64(id.Dev), id.Ino, id.Ctimespec.Nano()}
}

func pathVersion(path string) ([2]int64, identity, bool) {
	st, err := os.Stat(path)
	if err != nil {
		return [2]int64{}, identity{}, false
	}
	sig, id := signature(nil, st)
	return sig, id, true
}
