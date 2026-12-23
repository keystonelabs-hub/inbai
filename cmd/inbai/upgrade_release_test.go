// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSemverOrder(t *testing.T) {
	// Oldest first.
	order := []string{
		"0.0.0-dev", "0.1.0-1", "0.1.0-beta", "0.1.0-beta.3", "0.1.0-beta.10", "0.1.0-beta.x", "0.1.0-rc.1",
		"0.1.0", "0.1.1", "0.2.0", "0.10.0", "1.0.0", "99999999999999999999.0.0",
	}
	for i, a := range order {
		for j, b := range order {
			v, okV := parseSemver(a)
			w, okW := parseSemver(b)
			if !okV || !okW {
				t.Fatalf("%s or %s does not parse", a, b)
			}
			want := 0
			if i < j {
				want = -1
			} else if i > j {
				want = 1
			}
			if got := v.compare(w); got != want {
				t.Errorf("%s against %s: %d, want %d", a, b, got, want)
			}
		}
	}
	v, _ := parseSemver("1.0.0+one")
	if w, ok := parseSemver("1.0.0+two-2"); !ok || v.compare(w) != 0 {
		t.Error("build metadata counts in the order")
	}
}

func TestParseSemverRefuses(t *testing.T) {
	for _, s := range []string{"", "v1.0.0", "1", "1.0", "1.0.0.0", "1.0.x", "01.0.0", "1.0.0-", "1.0.0-a..b", "1.0.0-01", "1.0.0+", "1.0.0-a_b", "1.0.0/..", "../1.0.0", "1.0.0 ", "latest", "1.0.0-é"} {
		if _, ok := parseSemver(s); ok {
			t.Errorf("%q parses", s)
		}
	}
}

func TestReleaseChecksum(t *testing.T) {
	const name = "inbai_0.2.0_linux_amd64.tar.gz"
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	for title, tc := range map[string]struct{ text, want, err string }{
		"plain":            {b + "  other.tar.gz\n" + a + "  " + name + "\n", a, ""},
		"binary mark":      {a + " *" + name + "\n", a, ""},
		"dot slash":        {a + "  ./" + name, a, ""},
		"upper case":       {strings.ToUpper(a) + "  " + name + "\n", a, ""},
		"first line wins":  {a + "  " + name + "\n" + b + "  " + name + "\n", a, ""},
		"no line":          {a + "  other.tar.gz\n\n" + a + "\n", "", "no line for " + name},
		"longer name":      {a + "  " + name + ".sig\n", "", "no line for"},
		"short hash":       {a[1:] + "  " + name + "\n", "", "no valid SHA-256"},
		"not hex":          {strings.Repeat("z", 64) + "  " + name + "\n", "", "no valid SHA-256"},
		"first is invalid": {"abc  " + name + "\n" + a + "  " + name + "\n", "", "no valid SHA-256"},
	} {
		got, err := releaseChecksum(tc.text, name)
		if got != tc.want || (err == nil) != (tc.err == "") || err != nil && !strings.Contains(err.Error(), tc.err) {
			t.Errorf("%s: %q, %v", title, got, err)
		}
	}
}

// tarEntry is one entry of a release archive that a test builds.
type tarEntry struct {
	name, body string
	kind       byte  // 0 is a regular file
	size       int64 // 0 is the length of body
}

// releaseArchive builds a tar.gz. An entry with a size of its own is the last one, because
// its body is missing.
func releaseArchive(t *testing.T, entries ...tarEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	cut := false
	for _, e := range entries {
		hdr := &tar.Header{Name: e.name, Mode: 0o755, Size: int64(len(e.body)), Typeflag: tar.TypeReg}
		if e.kind != 0 {
			hdr.Typeflag, hdr.Size = e.kind, 0
			if e.kind != tar.TypeDir {
				hdr.Linkname = "LICENSE"
			}
		}
		if e.size != 0 {
			hdr.Size, cut = e.size, true
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(tw, e.body); err != nil {
			t.Fatal(err)
		}
	}
	if !cut {
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestUnpackPrograms(t *testing.T) {
	inbai, inbaid := tarEntry{name: "inbai", body: "new inbai"}, tarEntry{name: "inbaid", body: "new inbaid"}
	for title, tc := range map[string]struct {
		entries []tarEntry
		err     string
	}{
		"release":           {[]tarEntry{inbai, inbaid, {name: "LICENSE", body: "text"}, {name: "README.md", body: "text"}}, ""},
		"dot slash":         {[]tarEntry{{name: "./", kind: tar.TypeDir}, {name: "./inbai", body: "new inbai"}, {name: "./inbaid", body: "new inbaid"}}, ""},
		"other entries":     {[]tarEntry{{name: "../inbai", body: "other"}, {name: "sub/inbai", body: "other"}, {name: "/inbai", body: "other"}, {name: "link", kind: tar.TypeSymlink}, inbai, inbaid}, ""},
		"no inbaid":         {[]tarEntry{inbai}, "the release has no inbaid"},
		"parent folder":     {[]tarEntry{{name: "../inbai", body: "other"}, inbaid}, "the release has no inbai"},
		"folder":            {[]tarEntry{{name: "sub/inbai", body: "other"}, inbaid}, "the release has no inbai"},
		"inbai is a link":   {[]tarEntry{{name: "inbai", kind: tar.TypeSymlink}, inbaid}, "inbai in the release is not a regular file"},
		"inbai is hardlink": {[]tarEntry{{name: "inbai", kind: tar.TypeLink}, inbaid}, "inbai in the release is not a regular file"},
		"inbaid is folder":  {[]tarEntry{inbai, {name: "inbaid/", kind: tar.TypeDir}}, "inbaid in the release is not a regular file"},
		"twice":             {[]tarEntry{inbai, inbaid, {name: "./inbai", body: "again"}}, "inbai is in the release twice"},
		"too large":         {[]tarEntry{inbai, {name: "inbaid", size: maxProgram + 1}}, "inbaid in the release is larger than 256 MiB"},
		"cut short":         {[]tarEntry{inbai, {name: "inbaid", body: "new", size: 4096}}, "unpack inbaid"},
	} {
		t.Run(title, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "unpacked")
			archive := filepath.Join(root, "release.tar.gz")
			if err := errors.Join(os.Mkdir(dir, 0o700), os.WriteFile(archive, releaseArchive(t, tc.entries...), 0o600)); err != nil {
				t.Fatal(err)
			}
			err := unpackPrograms(archive, dir)
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Fatalf("error %v, want %q", err, tc.err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			entries, readErr := os.ReadDir(dir)
			if readErr != nil {
				t.Fatal(readErr)
			}
			for _, e := range entries {
				if e.Name() != "inbai" && e.Name() != "inbaid" || !e.Type().IsRegular() {
					t.Errorf("unpacked %s", e.Name())
				}
			}
			if around, _ := os.ReadDir(root); len(around) != 2 {
				t.Errorf("files outside the folder: %v", around)
			}
			if tc.err == "" && (readFile(t, filepath.Join(dir, "inbai")) != "new inbai" || readFile(t, filepath.Join(dir, "inbaid")) != "new inbaid") {
				t.Error("the programs have the wrong content")
			}
		})
	}
}

func TestFetchRelease(t *testing.T) {
	plain := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("a request without https") }))
	defer plain.Close()
	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("User-Agent"); !strings.HasPrefix(got, "inbai/") {
			t.Errorf("User-Agent %q", got)
		}
		_, _ = io.WriteString(w, "12345678")
	})
	mux.HandleFunc("/chunked", func(w http.ResponseWriter, _ *http.Request) {
		_ = http.NewResponseController(w).Flush() // no Content-Length
		_, _ = io.WriteString(w, "123456789")
	})
	mux.HandleFunc("/long", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "123456789") })
	mux.HandleFunc("/once", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/ok", http.StatusFound) })
	mux.HandleFunc("/loop", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/loop", http.StatusFound) })
	mux.HandleFunc("/plain", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, plain.URL, http.StatusFound) })
	srv := httptest.NewTLSServer(mux)
	defer srv.Close()
	useReleaseServer(t, srv)

	for url, want := range map[string]string{
		srv.URL + "/ok":      "",
		srv.URL + "/once":    "",
		srv.URL + "/chunked": "larger than",
		srv.URL + "/long":    "larger than",
		srv.URL + "/missing": "status 404",
		srv.URL + "/loop":    "redirects more than 10 times",
		srv.URL + "/plain":   "redirects to a URL that is not https",
		plain.URL:            "is not an https URL",
	} {
		var got bytes.Buffer
		err := fetchRelease(context.Background(), url, 8, &got)
		if want == "" {
			if err != nil || got.String() != "12345678" {
				t.Errorf("%s: %q, %v", url, got.String(), err)
			}
		} else if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: error %v, want %q", url, err, want)
		}
	}
}

// useReleaseServer sends every release request to srv for one test.
func useReleaseServer(t *testing.T, srv *httptest.Server) {
	t.Helper()
	origAPI, origBase, origArch, origTransport := upgradeAPIURL, upgradeBaseURL, upgradeArch, upgradeTransport
	t.Cleanup(func() {
		upgradeAPIURL, upgradeBaseURL, upgradeArch, upgradeTransport = origAPI, origBase, origArch, origTransport
	})
	upgradeAPIURL, upgradeBaseURL, upgradeArch = srv.URL+"/releases?per_page=1", srv.URL+"/download", "amd64"
	upgradeTransport = srv.Client().Transport
}
