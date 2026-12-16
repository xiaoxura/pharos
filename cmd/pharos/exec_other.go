//go:build !unix

package main

import "errors"

func execSelf() error {
	return errors.New("self-exec restart is only supported on Unix platforms")
}
