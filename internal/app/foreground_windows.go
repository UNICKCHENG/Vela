package app

import "golang.org/x/sys/windows"

var allowSetForegroundWindow = windows.NewLazySystemDLL("user32.dll").NewProc("AllowSetForegroundWindow")

// allowForeground passes Vela's right to the foreground on to the process it
// starts after quitting, whose window would otherwise open behind others.
// Call it while Vela is in front, as right after a click.
func allowForeground() {
	const anyProcess = ^uint32(0) // ASFW_ANY
	_, _, _ = allowSetForegroundWindow.Call(uintptr(anyProcess))
}
