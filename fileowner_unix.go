//go:build unix

package main

import (
	"errors"
	"os"
	"syscall"
)

// checkPrivateFile fails unless path is a regular file owned by the current
// user and not writable by others. Group write is allowed for systems that
// give each user a private group (umask 002).
func checkPrivateFile(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("it is not a regular file")
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); ok && int(stat.Uid) != os.Getuid() {
		return errors.New("another user owns it")
	}
	if info.Mode().Perm()&0o002 != 0 {
		return errors.New("other users can write to it")
	}
	return nil
}
