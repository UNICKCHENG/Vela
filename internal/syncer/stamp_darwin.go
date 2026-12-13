package syncer

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

func fileStamp(file string) (string, error) {
	st, err := os.Lstat(file)
	if err != nil || !st.Mode().IsRegular() {
		return "", errors.New("本地文件已变化，请重新检查")
	}
	data := st.Sys().(*syscall.Stat_t)
	return fmt.Sprintf("%d-%d-%d", data.Ino, data.Ctimespec.Sec, data.Ctimespec.Nsec), nil
}
