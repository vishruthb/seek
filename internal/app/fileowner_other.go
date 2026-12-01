//go:build !unix

package app

func checkPrivateFile(string) error { return nil }
