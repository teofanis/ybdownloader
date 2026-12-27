//go:build !windows

package app

import "errors"

func shellOpen(string) error {
	return errors.New("shellOpen is only supported on Windows")
}
