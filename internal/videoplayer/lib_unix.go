//go:build unix

package videoplayer

import "github.com/ebitengine/purego"

func openSharedLib(path string) (uintptr, error) {
	return purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_GLOBAL)
}
