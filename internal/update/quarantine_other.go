//go:build !darwin

package update

import "errors"

func markDownload(string) error { return errors.ErrUnsupported }
