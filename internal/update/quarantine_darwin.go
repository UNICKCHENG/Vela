package update

import (
	"fmt"
	"time"

	"golang.org/x/sys/unix"
)

// Keep Gatekeeper's normal checks for downloaded software, just as a browser does.
func markDownload(path string) error {
	value := fmt.Sprintf("0081;%x;Vela;", time.Now().Unix())
	return unix.Setxattr(path, "com.apple.quarantine", []byte(value), 0)
}
