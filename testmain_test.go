package main

import (
	"os"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	flashDelay = time.Millisecond
	updateFlashDelay = time.Millisecond
	timingClearDelay = time.Millisecond
	frameInterval = time.Millisecond
	os.Exit(m.Run())
}
