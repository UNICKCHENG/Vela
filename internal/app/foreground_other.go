//go:build !windows

package app

// Only Windows keeps a later process's window from coming to the front.
func allowForeground() {}
