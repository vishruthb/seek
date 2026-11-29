//go:build !unix

package main

func checkPrivateFile(string) error { return nil }
