// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeClientConfig writes a config file with stored client credentials at path.
func writeClientConfig(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"domain":"example.com","clientId":"stored-client","clientSecret":"x"}`), 0o600); err != nil {
		t.Fatal(err)
	}
}

// login --clear writes the config file, so the file that lost the client id is the one used.
func TestConfigFileComesFromTheFlagThenINBAI_CONFIG(t *testing.T) {
	cases := []struct {
		name   string
		flag   bool
		env    bool
		want   string
		notice bool
	}{
		{name: "neither", want: "default"},
		{name: "variable", env: true, want: "variable", notice: true},
		{name: "flag wins", flag: true, env: true, want: "flag"},
		{name: "flag", flag: true, want: "flag"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("XDG_CONFIG_HOME", home)
			t.Setenv("AppData", home)
			dir, err := os.UserConfigDir()
			if err != nil {
				t.Fatal(err)
			}
			files := map[string]string{
				"default":  filepath.Join(dir, "inbai", "config.json"),
				"variable": filepath.Join(t.TempDir(), "variable.json"),
				"flag":     filepath.Join(t.TempDir(), "flag.json"),
			}
			for _, path := range files {
				writeClientConfig(t, path)
			}
			args := []string{"login", "--clear"}
			if tc.flag {
				args = append(args, "--config", files["flag"])
			}
			// An empty value counts as not set.
			env := map[string]string{"INBAI_CONFIG": ""}
			if tc.env {
				env["INBAI_CONFIG"] = files["variable"]
			}
			var stdout, stderr bytes.Buffer
			if code := run(args, &stdout, &stderr, func(k string) string { return env[k] }); code != 0 {
				t.Fatalf("exit %d: %s", code, stderr.String())
			}
			for name, path := range files {
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if cleared := !strings.Contains(string(raw), "stored-client"); cleared != (name == tc.want) {
					t.Errorf("%s file: written = %v, want the %s file written", name, cleared, tc.want)
				}
			}
			notice := "Using the config file in INBAI_CONFIG: " + files["variable"] + "\n"
			if strings.Contains(stderr.String(), notice) != tc.notice {
				t.Errorf("stderr = %q, want the notice: %v", stderr.String(), tc.notice)
			}
		})
	}
}

func TestServiceInstallReadsINBAI_CONFIG(t *testing.T) {
	cfg := serviceTestConfig(t, "http://127.0.0.1:9911")
	useServiceHost(t, fakeServiceHostValue("linux", &fakeRun{}))
	var stdout, stderr bytes.Buffer
	env := func(k string) string {
		if k == "INBAI_CONFIG" {
			return cfg
		}
		return ""
	}
	if code := run([]string{"service", "install", "--dry-run"}, &stdout, &stderr, env); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "ListenStream=127.0.0.1:9911\n") {
		t.Errorf("the units are not made from the file INBAI_CONFIG names:\n%s", stdout.String())
	}
	if !strings.Contains(stderr.String(), "Using the config file in INBAI_CONFIG: "+cfg+"\n") {
		t.Errorf("stderr does not name the file: %q", stderr.String())
	}
}
