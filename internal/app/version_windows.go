package app

import (
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func init() {
	// Windows 11 still reports major version 10; its builds start at 22000.
	systemName = "Windows 10"
	if windows.RtlGetVersion().BuildNumber >= 22000 {
		systemName = "Windows 11"
	}
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, registry.QUERY_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	if release, _, err := k.GetStringValue("DisplayVersion"); err == nil && release != "" {
		systemName += " " + release
	}
}
