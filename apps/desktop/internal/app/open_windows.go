//go:build windows

package app

import "golang.org/x/sys/windows"

// shellOpen opens path with its default handler. It calls the Windows API
// directly because cmd.exe would interpret characters such as & in the filename.
func shellOpen(path string) error {
	file, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, nil, file, nil, nil, windows.SW_SHOWNORMAL)
}
