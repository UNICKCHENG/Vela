package app

import "syscall"

func init() {
	systemName = "macOS"
	if version, err := syscall.Sysctl("kern.osproductversion"); err == nil && version != "" {
		systemName += " " + version
	}
}
