// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"archive/tar"
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/keystonelabs-hub/inbai/internal/version"
)

const (
	releaseLookupTimeout   = time.Minute
	releaseDownloadTimeout = 15 * time.Minute

	maxReleaseList    = 4 << 20
	maxChecksums      = 1 << 20
	maxReleaseArchive = 256 << 20
	maxProgram        = 256 << 20
	// maxUnpacked is how much of the archive is read after gzip: two programs and some room.
	maxUnpacked = 2*maxProgram + 64<<20
)

// Tests replace these. The https rule and the redirect rule are not in the transport, so they
// hold in tests too.
var (
	upgradeAPIURL                      = "https://api.github.com/repos/keystonelabs-hub/inbai/releases?per_page=1"
	upgradeBaseURL                     = "https://github.com/keystonelabs-hub/inbai/releases/download"
	upgradeArch                        = runtime.GOARCH
	upgradeTransport http.RoundTripper = releaseTransport()
)

func releaseTransport() *http.Transport {
	t := &http.Transport{Proxy: http.ProxyFromEnvironment}
	if d, ok := http.DefaultTransport.(*http.Transport); ok {
		t = d.Clone() // it has the dial and TLS timeouts
	}
	t.ResponseHeaderTimeout = 30 * time.Second
	t.DisableCompression = true // the checksum is for the bytes as they are
	return t
}

// semver is a parsed version. Build metadata has no place in the order, so it is dropped.
type semver struct {
	core       []string
	prerelease []string
}

// parseSemver parses a version such as 0.1.0-beta.3, without a leading v.
func parseSemver(s string) (semver, bool) {
	s, build, hasBuild := strings.Cut(s, "+")
	core, pre, hasPre := strings.Cut(s, "-")
	v := semver{core: strings.Split(core, ".")}
	if len(v.core) != 3 || slices.ContainsFunc(v.core, func(id string) bool { return !numericID(id) }) {
		return semver{}, false
	}
	if hasPre {
		v.prerelease = strings.Split(pre, ".")
	}
	for _, id := range v.prerelease {
		// A number with a leading zero is not a valid identifier.
		if !wordID(id) || strings.Trim(id, "0123456789") == "" && !numericID(id) {
			return semver{}, false
		}
	}
	if hasBuild && slices.ContainsFunc(strings.Split(build, "."), func(id string) bool { return !wordID(id) }) {
		return semver{}, false
	}
	return v, true
}

func numericID(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == "" && (s == "0" || s[0] != '0')
}

func wordID(s string) bool {
	return s != "" && strings.IndexFunc(s, func(r rune) bool {
		return (r < '0' || r > '9') && (r < 'A' || r > 'Z') && (r < 'a' || r > 'z') && r != '-'
	}) < 0
}

// compare returns -1, 0 or 1 when v is older than, as new as, or newer than w.
func (v semver) compare(w semver) int {
	if c := slices.CompareFunc(v.core, w.core, compareIDs); c != 0 {
		return c
	}
	switch {
	case len(v.prerelease) == 0 && len(w.prerelease) == 0:
		return 0
	case len(v.prerelease) == 0:
		return 1
	case len(w.prerelease) == 0:
		return -1
	}
	return slices.CompareFunc(v.prerelease, w.prerelease, compareIDs)
}

// compareIDs compares two identifiers. Numbers compare as numbers, and are older than words.
func compareIDs(a, b string) int {
	switch an, bn := numericID(a), numericID(b); {
	case an && bn:
		return cmp.Or(cmp.Compare(len(a), len(b)), strings.Compare(a, b))
	case an:
		return -1
	case bn:
		return 1
	}
	return strings.Compare(a, b)
}

// newestRelease returns the version of the newest release, prereleases included.
func newestRelease(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, releaseLookupTimeout)
	defer cancel()
	var raw bytes.Buffer
	if err := fetchRelease(ctx, upgradeAPIURL, maxReleaseList, &raw); err != nil {
		return "", err
	}
	var releases []struct {
		TagName string `json:"tag_name"`
	}
	if err := json.Unmarshal(raw.Bytes(), &releases); err != nil {
		return "", fmt.Errorf("read the releases list: %w", err)
	}
	if len(releases) == 0 {
		return "", errors.New("the releases list is empty")
	}
	v := strings.TrimPrefix(releases[0].TagName, "v")
	if _, ok := parseSemver(v); !ok {
		return "", fmt.Errorf("the newest release has the tag %q, which is not a version", releases[0].TagName)
	}
	return v, nil
}

// fetchRelease copies the body of a GET to w. A body longer than limit is an error.
func fetchRelease(ctx context.Context, rawURL string, limit int64, w io.Writer) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	if req.URL.Scheme != "https" {
		return fmt.Errorf("%s is not an https URL", rawURL)
	}
	req.Header.Set("User-Agent", "inbai/"+version.Version)
	client := &http.Client{Transport: upgradeTransport, CheckRedirect: func(next *http.Request, via []*http.Request) error {
		if next.URL.Scheme != "https" {
			return errors.New("it redirects to a URL that is not https")
		}
		if len(via) >= 10 {
			return errors.New("it redirects more than 10 times")
		}
		return nil
	}}
	res, err := client.Do(req)
	if err != nil {
		// The URL in the error is the last one of the redirects, which is long and signed.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("get %s: %w", rawURL, err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("get %s: status %d", rawURL, res.StatusCode)
	}
	n := res.ContentLength
	if n <= limit {
		if n, err = io.Copy(w, io.LimitReader(res.Body, limit+1)); err != nil {
			return fmt.Errorf("get %s: %w", rawURL, err)
		}
	}
	if n > limit {
		return fmt.Errorf("get %s: the answer is larger than %d MiB", rawURL, limit>>20)
	}
	return nil
}

// downloadRelease puts the inbai and inbaid of release v into dir. It unpacks the archive only
// after its checksum matched.
func downloadRelease(ctx context.Context, dir, v string, out io.Writer) error {
	ctx, cancel := context.WithTimeout(ctx, releaseDownloadTimeout)
	defer cancel()
	name := fmt.Sprintf("inbai_%s_%s_%s.tar.gz", v, serviceEnv.goos, upgradeArch)
	base := upgradeBaseURL + "/v" + v + "/"
	progress(out, "Downloading %s\n", base+name)

	var checksums bytes.Buffer
	if err := fetchRelease(ctx, base+"checksums.txt", maxChecksums, &checksums); err != nil {
		return err
	}
	want, err := releaseChecksum(checksums.String(), name)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "release.tar.gz")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	hash := sha256.New()
	err = fetchRelease(ctx, base+name, maxReleaseArchive, io.MultiWriter(f, hash))
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if got := hex.EncodeToString(hash.Sum(nil)); got != want {
		return fmt.Errorf("the checksum of %s does not match checksums.txt: expected %s, got %s", name, want, got)
	}
	return unpackPrograms(path, dir)
}

// releaseChecksum finds the SHA-256 of name in the output of sha256sum. The first line for
// name counts.
func releaseChecksum(checksums, name string) (string, error) {
	for line := range strings.Lines(checksums) {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[1] != name && fields[1] != "*"+name && fields[1] != "./"+name {
			continue
		}
		sum := strings.ToLower(fields[0])
		if raw, err := hex.DecodeString(sum); err != nil || len(raw) != sha256.Size {
			return "", fmt.Errorf("checksums.txt has no valid SHA-256 for %s", name)
		}
		return sum, nil
	}
	return "", fmt.Errorf("checksums.txt has no line for %s, so the download cannot be checked", name)
}

// unpackPrograms writes the inbai and inbaid at the top level of the archive to dir. It skips
// every other entry.
func unpackPrograms(archive, dir string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("unpack the release: %w", err)
	}
	found := map[string]bool{}
	for tr := tar.NewReader(io.LimitReader(zr, maxUnpacked)); ; {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil && !errors.Is(err, tar.ErrInsecurePath) {
			return fmt.Errorf("unpack the release: %w", err)
		}
		// Only these two names become a path.
		name := strings.TrimSuffix(strings.TrimPrefix(hdr.Name, "./"), "/")
		if name != "inbai" && name != "inbaid" {
			continue
		}
		switch {
		case hdr.Typeflag != tar.TypeReg:
			return fmt.Errorf("%s in the release is not a regular file", name)
		case found[name]:
			return fmt.Errorf("%s is in the release twice", name)
		case hdr.Size > maxProgram:
			return fmt.Errorf("%s in the release is larger than %d MiB", name, maxProgram>>20)
		}
		found[name] = true
		if err := writeNewFile(filepath.Join(dir, name), 0o755, tr); err != nil {
			return fmt.Errorf("unpack %s: %w", name, err)
		}
	}
	for _, name := range []string{"inbai", "inbaid"} {
		if !found[name] {
			return fmt.Errorf("the release has no %s", name)
		}
	}
	return nil
}
