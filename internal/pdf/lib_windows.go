//go:build windows

package pdf

import "golang.org/x/sys/windows"

func openSharedLib(path string) (uintptr, error) {
	h, err := windows.LoadLibrary(path)
	return uintptr(h), err
}
