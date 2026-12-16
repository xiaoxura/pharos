//go:build !unix

package agent

import "os"

func reexecSelf(_ string) error {
	os.Exit(0)
	return nil
}
