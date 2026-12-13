package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRotatingFileWriter(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "server.log")
	w, err := newRotatingFileWriter(logPath, 1, 2)
	if err != nil {
		t.Fatalf("newRotatingFileWriter: %v", err)
	}
	// Override maxBytes small for fast test
	w.maxBytes = 50

	line := strings.Repeat("A", 30) + "\n"
	for i := 0; i < 5; i++ {
		if _, err := w.Write([]byte(line)); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	if _, err := os.Stat(logPath); err != nil {
		t.Fatalf("expected active log file: %v", err)
	}
	if _, err := os.Stat(logPath + ".1"); err != nil {
		t.Fatalf("expected rotated .1 file: %v", err)
	}
	if _, err := os.Stat(logPath + ".3"); err == nil {
		t.Fatalf("expected maxBackups=2 to prevent .3 file")
	}
}
