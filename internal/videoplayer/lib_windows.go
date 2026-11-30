//go:build windows

package videoplayer

import "golang.org/x/sys/windows"

func openSharedLib(path string) (uintptr, error) {
	h, err := windows.LoadLibrary(path)
	return uintptr(h), err
}
