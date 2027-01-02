//go:build !darwin

package main

import "errors"

func live([]trial, string) error {
	return errors.New("live measurements require the Mac PTY and local Metal helper")
}
