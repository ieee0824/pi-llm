//go:build !darwin

package main

import (
	"fmt"
	"io"
)

func withPort(string, func(io.ReadWriter) error) error {
	return fmt.Errorf("USB client requires macOS")
}
