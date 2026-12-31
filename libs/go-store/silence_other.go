//go:build !linux

// Systems that only people use who develop.

package store

import "syscall"

// endInSilence changes nothing: there a connection ends when the system itself gives it up.
func endInSilence(string, string, syscall.RawConn) error { return nil }
