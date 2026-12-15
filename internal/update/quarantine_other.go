//go:build !darwin

package update

// Windows has no quarantine attribute to keep: Vela installs the verified
// executable itself instead of handing it to the user to open.
func markDownload(string) error { return nil }
