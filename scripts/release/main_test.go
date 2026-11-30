// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestNotes(t *testing.T) {
	cl := filepath.Join(t.TempDir(), "CHANGELOG.md")
	_ = os.WriteFile(cl, []byte("# Changelog\n\nIntro.\n\n## [1.1.0] - 2027-01-02\n\n- Later.\n\n## 1.0.0 — 2026-12-01\n\nFirst.\n\n- One\n\n## 0.9.0\n\n"), 0o600)
	for version, want := range map[string]string{
		"1.1.0":      "- Later.\n",
		"1.0.0":      "First.\n\n- One\n",
		"1.0.0-rc.1": "First.\n\n- One\n", // a pre-release takes its release's notes
		"":           "- Later.\n",        // the newest
	} {
		got, err := Notes(cl, version)
		if err != nil || got != want {
			t.Errorf("%s: %q %v, want %q", version, got, err, want)
		}
	}
	for _, version := range []string{"0.9.0", "2.0.0", "2.0.0-rc.1"} {
		if _, err := Notes(cl, version); err == nil || !strings.Contains(err.Error(), "no notes") {
			t.Errorf("%s: %v", version, err)
		}
	}
}

func TestArchivesAreReproducible(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "skirl")
	_ = os.WriteFile(bin, []byte("binary"), 0o700)
	readme := filepath.Join(dir, "README.md")
	_ = os.WriteFile(readme, []byte("read me"), 0o600)
	files := []archiveFile{{Name: "skirl", Path: bin, Mode: 0o755}, {Name: "README.md", Path: readme, Mode: 0o644}}
	when := time.Date(2026, 11, 26, 4, 0, 0, 0, time.UTC)
	for _, ext := range []string{".tar.gz", ".zip"} {
		a, err := writeArchive(filepath.Join(dir, "a"+ext), "skirl_1.0.0_x", slices.Clone(files), when)
		if err != nil {
			t.Fatal(err)
		}
		// Later, with the files touched: the same bytes.
		_ = os.Chtimes(bin, time.Now(), time.Now())
		b, err := writeArchive(filepath.Join(dir, "b"+ext), "skirl_1.0.0_x", slices.Clone(files), when)
		if err != nil || a != b {
			t.Errorf("%s: %s and %s (%v)", ext, a, b, err)
		}
		raw, _ := os.ReadFile(filepath.Join(dir, "a"+ext))
		if sum := sha256.Sum256(raw); hex.EncodeToString(sum[:]) != a {
			t.Errorf("%s: the returned sum is not the file's", ext)
		}
	}
	// The tar: sorted, under the base directory, modes and time kept, no owner.
	f, _ := os.Open(filepath.Join(dir, "a.tar.gz"))
	defer func() { _ = f.Close() }()
	gz, _ := gzip.NewReader(f)
	if gz.Name != "" || !gz.ModTime.IsZero() {
		t.Errorf("gzip header: name %q, time %v", gz.Name, gz.ModTime)
	}
	tr := tar.NewReader(gz)
	var names []string
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, h.Name)
		if !h.ModTime.Equal(when) || h.Uid != 0 || h.Uname != "" {
			t.Errorf("%s: %v %d %q", h.Name, h.ModTime, h.Uid, h.Uname)
		}
		if h.Name == "skirl_1.0.0_x/skirl" && h.Mode != 0o755 {
			t.Errorf("binary mode %o", h.Mode)
		}
	}
	if strings.Join(names, " ") != "skirl_1.0.0_x/ skirl_1.0.0_x/README.md skirl_1.0.0_x/skirl" {
		t.Errorf("entries %v", names)
	}
	zr, err := zip.OpenReader(filepath.Join(dir, "a.zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = zr.Close() }()
	if len(zr.File) != 2 || zr.File[1].Name != "skirl_1.0.0_x/skirl" || zr.File[1].Mode().Perm() != 0o755 {
		t.Errorf("zip entries %v", zr.File)
	}
}

// An OCI layout archive with a nested index; an attestation manifest
// (unknown/unknown) would show.
func TestImageArchivePlatforms(t *testing.T) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	add := func(name, body string) {
		_ = tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg})
		_, _ = tw.Write([]byte(body))
	}
	inner := `{"manifests":[
		{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":"sha256:a","platform":{"os":"linux","architecture":"amd64"}},
		{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":"sha256:b","platform":{"os":"linux","architecture":"arm64"}},
		{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":"sha256:c","platform":{"os":"linux","architecture":"arm","variant":"v7"}}]}`
	sum := sha256.Sum256([]byte(inner))
	add("blobs/sha256/"+hex.EncodeToString(sum[:]), inner)
	add("index.json", `{"manifests":[{"mediaType":"application/vnd.oci.image.index.v1+json","digest":"sha256:`+hex.EncodeToString(sum[:])+`"}]}`)
	add("oci-layout", `{"imageLayoutVersion":"1.0.0"}`)
	_ = tw.Close()
	file := filepath.Join(t.TempDir(), "image.tar")
	_ = os.WriteFile(file, buf.Bytes(), 0o600)
	got, err := ImageArchivePlatforms(file)
	if err != nil || !slices.Equal(got, sorted(ImagePlatforms)) {
		t.Errorf("%v %v", got, err)
	}
}

func TestVersionPattern(t *testing.T) {
	for v, ok := range map[string]bool{
		"1.0.0": true, "1.0.0-rc.1": true, "1.0.0-test.6": true, "1.0.0-test.6+dryrun.42": true, "1.0.0-test.6+97140aeda559": true,
		"0.0.0-dryrun.42": false, "v1.0.0": false, "1.0": false, "1.0.0-beta.1": false, "01.0.0": false, "1.0.0+": false,
	} {
		if versionPattern.MatchString(v) != ok {
			t.Errorf("%s: %v", v, !ok)
		}
	}
}
