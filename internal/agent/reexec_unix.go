//go:build unix

package agent

import (
	"os"
	"syscall"
)

func reexecSelf(exePath string) error {
	return syscall.Exec(exePath, os.Args, os.Environ())
}
