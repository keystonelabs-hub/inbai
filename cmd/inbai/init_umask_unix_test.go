//go:build unix

package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func setUmask(t *testing.T, mask int) {
	t.Helper()
	old := syscall.Umask(mask)
	t.Cleanup(func() { syscall.Umask(old) })
}

func modeOf(t *testing.T, path string) os.FileMode {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Mode().Perm()
}

func TestWriteStackFilesUnderStrictUmask(t *testing.T) {
	setUmask(t, 0o077)
	dir := filepath.Join(t.TempDir(), "stack")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeStackFiles(dir, "A=b\n", ""); err != nil {
		t.Fatal(err)
	}
	if got := modeOf(t, filepath.Join(dir, "initdb")); got != 0o755 {
		t.Errorf("initdb mode %o, want 755", got)
	}
	if got := modeOf(t, filepath.Join(dir, "initdb", "01-inbai.sql")); got != 0o644 {
		t.Errorf("01-inbai.sql mode %o, want 644", got)
	}
	if got := modeOf(t, filepath.Join(dir, ".env")); got != 0o600 {
		t.Errorf(".env mode %o, want 600", got)
	}
}

func TestWriteStackFilesRepairsModesLeftByEarlierRun(t *testing.T) {
	setUmask(t, 0o077)
	dir := filepath.Join(t.TempDir(), "stack")
	initdb := filepath.Join(dir, "initdb")
	sql := filepath.Join(initdb, "01-inbai.sql")
	if err := os.MkdirAll(initdb, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(initdb, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sql, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(sql, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeStackFiles(dir, "A=b\n", ""); err != nil {
		t.Fatal(err)
	}
	if got := modeOf(t, initdb); got != 0o755 {
		t.Errorf("initdb mode %o, want 755", got)
	}
	if got := modeOf(t, sql); got != 0o644 {
		t.Errorf("01-inbai.sql mode %o, want 644", got)
	}
}

func TestInRecoveryUpFailureNamesLogsCommand(t *testing.T) {
	recordCompose(t, func(context.Context, []string, []string) error { return errors.New("postgres is unhealthy") })
	dir := t.TempDir()
	stack := dockerStack{dir: dir, recoveryURL: "http://recovery", httpsURL: "https://normal", recoveryPassword: "pw"}
	err := stack.inRecovery(context.Background(), []string{"up", "-d"}, func() error { return nil })
	if err == nil {
		t.Fatal("want an error")
	}
	want := "See why with: docker compose -f \"" + filepath.Join(dir, "compose.yaml") + "\" logs postgres stalwart"
	if !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "postgres is unhealthy") {
		t.Errorf("error lacks the logs hint: %v", err)
	}
}
