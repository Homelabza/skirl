// SPDX-License-Identifier: AGPL-3.0-only

// Command release is what .github/workflows/release.yml (and make
// release-snapshot) runs to build a release (docs/specs/R1.md, section 4):
//
//	go run ./scripts/release build VERSION DIR   binaries, archives and SHA256SUMS
//	go run ./scripts/release notes [VERSION]     the CHANGELOG.md section for VERSION (none: the newest)
//	go run ./scripts/release check-image FILE    the platforms of an OCI image archive
//	go run ./scripts/release version [file]      the version (version.go)
//	go run ./scripts/release check-bump BASE     VERSION raised for a change that ships
//	go run ./scripts/release notices             THIRD_PARTY_NOTICES.md's generated part (notices.go)
//	go run ./scripts/release install-docs        VERSION's image tag and downloads in the documents (installdocs.go),
//	                                             and the version, schema, Go and files' revision Help's example outputs say (helpfacts.go)
//	go run ./scripts/release doc-images          the names the documents give Skirl's image (installdocs.go)
//	go run ./scripts/release moving-tags VERSION [PUBLISHED...]   the image tags that move to VERSION (tags.go)
//	go run ./scripts/release check-published [VERSION]   published.json against GitHub's releases (checkpublished.go)
//
// Builds are reproducible: -trimpath, no VCS stamp, the commit's own time as
// the build date, and archives with sorted entries, fixed owners and the
// commit time on every file; the web app they embed is named by the commit's
// time too (web/tools/buildId.ts). The same commit, Go and Node give the same
// bytes: the release builds everything twice, from the commit itself, in the
// Dockerfile's Node and Go images (build-in-images.sh), and compares.
// web/dist must exist (make web).
package main

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Target is a GOOS/GOARCH (and GOARM) the release ships.
type Target struct{ OS, Arch, ARM string }

// Name is the target in file names: linux_amd64, linux_armv7.
func (t Target) Name() string {
	if t.ARM != "" {
		return t.OS + "_" + t.Arch + "v" + t.ARM
	}
	return t.OS + "_" + t.Arch
}

// Targets are the release's binaries (docs/specs/R1.md, section 4).
var Targets = []Target{
	{"linux", "amd64", ""}, {"linux", "arm64", ""}, {"linux", "arm", "7"},
	{"darwin", "amd64", ""}, {"darwin", "arm64", ""}, {"windows", "amd64", ""},
}

// ImagePlatforms are the image's.
var ImagePlatforms = []string{"linux/amd64", "linux/arm64", "linux/arm/v7"}

// Included in every archive beside the binary.
var archiveFiles = []string{"LICENSE", "THIRD_PARTY_NOTICES.md", "README.md"}

// versionPattern is what a build may be called: VERSION's forms
// (version.go), optionally with build metadata (+dryrun.N, +<commit>).
var versionPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-(test|rc)\.[0-9]+)?(\+[0-9A-Za-z.-]+)?$`)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	var err error
	switch os.Args[1] {
	case "build":
		if len(os.Args) != 4 {
			usage()
		}
		err = build(os.Args[2], os.Args[3])
	case "notes":
		if len(os.Args) > 3 {
			usage()
		}
		version := ""
		if len(os.Args) == 3 {
			version = os.Args[2]
		}
		var notes string
		notes, err = Notes("CHANGELOG.md", version)
		if err == nil {
			fmt.Print(notes)
		}
	case "version":
		var v string
		switch {
		case len(os.Args) == 2:
			v, err = BuildVersion()
		case len(os.Args) == 3 && os.Args[2] == "file":
			v, err = FileVersion()
		default:
			usage()
		}
		if err == nil {
			fmt.Println(v)
		}
	case "check-bump":
		if len(os.Args) != 3 {
			usage()
		}
		err = checkBump(os.Args[2])
	case "notices":
		if len(os.Args) != 2 {
			usage()
		}
		err = writeNotices()
	case "install-docs":
		if len(os.Args) != 2 {
			usage()
		}
		err = writeInstallDocs()
	case "doc-images":
		if len(os.Args) != 2 {
			usage()
		}
		var v string
		var names []string
		if v, err = FileVersion(); err == nil {
			if names, err = DocImages(v); err == nil {
				fmt.Println(strings.Join(names, "\n"))
			}
		}
	case "moving-tags":
		if len(os.Args) < 3 {
			usage()
		}
		var tags []string
		if tags, err = MovingTags(os.Args[2], os.Args[3:]); err == nil && len(tags) > 0 {
			fmt.Println(strings.Join(tags, "\n"))
		}
	case "check-published":
		if len(os.Args) > 3 {
			usage()
		}
		err = checkPublished(strings.Join(os.Args[2:], ""))
	case "check-image":
		if len(os.Args) != 3 {
			usage()
		}
		var got []string
		got, err = ImageArchivePlatforms(os.Args[2])
		if err == nil && !slices.Equal(got, sorted(ImagePlatforms)) {
			err = fmt.Errorf("the image has the platforms %v, want exactly %v", got, sorted(ImagePlatforms))
		}
		if err == nil {
			fmt.Printf("%s: %s\n", os.Args[2], strings.Join(got, ", "))
			var ann map[string]string
			if ann, err = ImageArchiveAnnotations(os.Args[2]); err == nil {
				for _, k := range []string{"org.opencontainers.image.description", "org.opencontainers.image.licenses", "org.opencontainers.image.source"} {
					if ann[k] == "" {
						err = fmt.Errorf("the image index has no %s annotation", k)
						break
					}
					fmt.Printf("%s=%s\n", k, ann[k])
				}
				if err == nil && ann["org.opencontainers.image.licenses"] != "AGPL-3.0-only" {
					err = fmt.Errorf("the image index's licence is %q", ann["org.opencontainers.image.licenses"])
				}
			}
		}
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "release: %v\n", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: release build VERSION DIR | notes [VERSION] | check-image FILE | version [file] | check-bump BASE | notices | install-docs | doc-images | moving-tags VERSION [PUBLISHED...] | check-published [VERSION]")
	os.Exit(2)
}

func sorted(s []string) []string {
	c := slices.Clone(s)
	slices.Sort(c)
	return c
}

func git(args ...string) (string, error) {
	out, err := exec.Command("git", args...).Output() //nolint:gosec // G204: fixed git queries
	return strings.TrimSpace(string(out)), err
}

// Commit is what a build stamps: the short hash and the commit's time.
type Commit struct {
	Hash string
	Time time.Time
}

var shortHash = regexp.MustCompile(`^[0-9a-f]{12}$`)

// headCommit is HEAD's short hash and time. In a copy of the tree without
// git (build-in-images.sh builds from `git archive` inside the Dockerfile's
// Go image), SKIRL_COMMIT names the commit and SOURCE_DATE_EPOCH its time.
func headCommit() (Commit, error) {
	if hash := os.Getenv("SKIRL_COMMIT"); hash != "" {
		epoch := os.Getenv("SOURCE_DATE_EPOCH")
		sec, err := strconv.ParseInt(epoch, 10, 64)
		if !shortHash.MatchString(hash) || err != nil || sec < 0 {
			return Commit{}, fmt.Errorf("SKIRL_COMMIT=%q SOURCE_DATE_EPOCH=%q: want the commit's 12-character hash and its time in seconds (git log -1 --format=%%ct)", hash, epoch)
		}
		return Commit{Hash: hash, Time: time.Unix(sec, 0).UTC()}, nil
	}
	hash, err := git("rev-parse", "--short=12", "HEAD")
	if err != nil {
		return Commit{}, fmt.Errorf("git rev-parse: %w", err)
	}
	ct, err := git("log", "-1", "--format=%ct", "HEAD")
	if err != nil {
		return Commit{}, fmt.Errorf("git log: %w", err)
	}
	sec, err := strconv.ParseInt(ct, 10, 64)
	if err != nil {
		return Commit{}, err
	}
	return Commit{Hash: hash, Time: time.Unix(sec, 0).UTC()}, nil
}

func build(version, dir string) error {
	if !versionPattern.MatchString(version) {
		return fmt.Errorf("version %q: want MAJOR.MINOR.PATCH, optionally -test.N or -rc.N, optionally +build (+dryrun.N)", version)
	}
	if _, err := os.Stat(filepath.Join("web", "dist", "index.html")); err != nil {
		return errors.New("web/dist is missing: run make web first")
	}
	c, err := headCommit()
	if err != nil {
		return err
	}
	if err := os.RemoveAll(dir); err != nil { //nolint:gosec // G703: the output directory the caller named
		return err
	}
	if err := os.MkdirAll(dir, 0o750); err != nil { //nolint:gosec // G703: as above
		return err
	}
	stage, err := os.MkdirTemp("", "skirl-release-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(stage) }()
	var sums []string
	for _, t := range Targets {
		exe := "skirl"
		if t.OS == "windows" {
			exe = "skirl.exe"
		}
		bin := filepath.Join(stage, t.Name(), exe)
		cmd := exec.Command("go", "build", "-trimpath", "-buildvcs=false", //nolint:gosec // G204: fixed arguments
			"-ldflags", fmt.Sprintf("-s -w -buildid= -X main.version=%s -X main.commit=%s -X main.date=%s", version, c.Hash, c.Time.Format(time.RFC3339)),
			"-o", bin, "./cmd/skirl")
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+t.OS, "GOARCH="+t.Arch, "GOARM="+t.ARM, "GOFLAGS=")
		cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("build %s: %w", t.Name(), err)
		}
		files := []archiveFile{{Name: exe, Path: bin, Mode: 0o755}}
		for _, f := range archiveFiles {
			files = append(files, archiveFile{Name: f, Path: f, Mode: 0o644})
		}
		base := fmt.Sprintf("skirl_%s_%s", version, t.Name())
		name := base + ".tar.gz"
		if t.OS == "windows" {
			name = base + ".zip"
		}
		sum, err := writeArchive(filepath.Join(dir, name), base, files, c.Time)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		sums = append(sums, sum+"  "+name)
		fmt.Fprintf(os.Stderr, "%s %s\n", sum, name)
	}
	slices.SortFunc(sums, func(a, b string) int { return strings.Compare(a[66:], b[66:]) })
	return os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(strings.Join(sums, "\n")+"\n"), 0o644) //nolint:gosec // G306: a public checksums file
}

type archiveFile struct {
	Name, Path string
	Mode       int64
}

// writeArchive writes a .tar.gz or .zip of files under base/, every entry
// with the time mtime, and returns its SHA-256.
func writeArchive(dest, base string, files []archiveFile, mtime time.Time) (string, error) {
	slices.SortFunc(files, func(a, b archiveFile) int { return strings.Compare(a.Name, b.Name) })
	var buf bytes.Buffer
	if strings.HasSuffix(dest, ".zip") {
		zw := zip.NewWriter(&buf)
		for _, f := range files {
			body, err := os.ReadFile(f.Path)
			if err != nil {
				return "", err
			}
			h := &zip.FileHeader{Name: path.Join(base, f.Name), Method: zip.Deflate, Modified: mtime}
			h.SetMode(os.FileMode(f.Mode)) //nolint:gosec // G115: 0o644 or 0o755
			w, err := zw.CreateHeader(h)
			if err != nil {
				return "", err
			}
			if _, err := w.Write(body); err != nil {
				return "", err
			}
		}
		if err := zw.Close(); err != nil {
			return "", err
		}
	} else {
		gz, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression) // no name, no time in the header
		tw := tar.NewWriter(gz)
		if err := tw.WriteHeader(&tar.Header{Name: base + "/", Typeflag: tar.TypeDir, Mode: 0o755, ModTime: mtime, Format: tar.FormatPAX}); err != nil {
			return "", err
		}
		for _, f := range files {
			body, err := os.ReadFile(f.Path)
			if err != nil {
				return "", err
			}
			if err := tw.WriteHeader(&tar.Header{Name: path.Join(base, f.Name), Typeflag: tar.TypeReg, Mode: f.Mode, Size: int64(len(body)), ModTime: mtime, Format: tar.FormatPAX}); err != nil {
				return "", err
			}
			if _, err := tw.Write(body); err != nil {
				return "", err
			}
		}
		if err := tw.Close(); err != nil {
			return "", err
		}
		if err := gz.Close(); err != nil {
			return "", err
		}
	}
	sum := sha256.Sum256(buf.Bytes())
	if err := os.WriteFile(dest, buf.Bytes(), 0o644); err != nil { //nolint:gosec // G306: a public release archive
		return "", err
	}
	return hex.EncodeToString(sum[:]), nil
}

var headingVersion = regexp.MustCompile(`^##\s+\[?v?([0-9][^\]\s]*)\]?`)

// Notes is the CHANGELOG section for version: from its "## " heading
// (## 1.0.0, ## [1.0.0] - date, …) to the next. A pre-release without a
// section of its own takes the section of the release it leads to
// (1.0.0-rc.1 or 1.0.0-test.6 → 1.0.0). An empty section is an error. An empty version
// means the newest section (the dry run's check).
func Notes(changelog, version string) (string, error) {
	f, err := os.Open(changelog) //nolint:gosec // G304: the repository's CHANGELOG
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	sections := map[string]string{}
	var first string
	var cur string
	var body strings.Builder
	flush := func() {
		if cur != "" {
			sections[cur] = strings.TrimSpace(body.String())
		}
		body.Reset()
	}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "## ") {
			flush()
			cur = ""
			if m := headingVersion.FindStringSubmatch(line); m != nil {
				cur = m[1]
				if first == "" {
					first = cur
				}
			}
			continue
		}
		if cur != "" {
			body.WriteString(line + "\n")
		}
	}
	flush()
	if err := sc.Err(); err != nil {
		return "", err
	}
	version, _, _ = strings.Cut(version, "+") // build metadata names no release
	want := version
	if want == "" {
		want = first
	}
	if _, ok := sections[want]; !ok {
		want, _, _ = strings.Cut(version, "-")
	}
	notes := sections[want]
	if notes == "" {
		return "", fmt.Errorf("%s has no notes for %s: add a \"## %s\" section", changelog, version, want)
	}
	return notes + "\n", nil
}

// ImageArchivePlatforms lists the platforms of an OCI image layout archive
// (buildx's type=oci output), following nested indexes, sorted.
func ImageArchivePlatforms(file string) ([]string, error) {
	f, err := os.Open(file) //nolint:gosec // G304: the archive the workflow built
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	blobs := map[string][]byte{}
	tr := tar.NewReader(f)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if h.Name == "index.json" || (strings.HasPrefix(h.Name, "blobs/sha256/") && h.Size < 1<<20) {
			b, err := io.ReadAll(tr)
			if err != nil {
				return nil, err
			}
			blobs[strings.TrimPrefix(h.Name, "blobs/sha256/")] = b
		}
	}
	type descriptor struct {
		MediaType string `json:"mediaType"`
		Digest    string `json:"digest"`
		Platform  *struct {
			OS, Architecture, Variant string
		} `json:"platform"`
	}
	type index struct {
		Manifests []descriptor `json:"manifests"`
	}
	var walk func(raw []byte, depth int) ([]string, error)
	walk = func(raw []byte, depth int) ([]string, error) {
		if depth > 4 {
			return nil, errors.New("indexes nested too deep")
		}
		var idx index
		if err := json.Unmarshal(raw, &idx); err != nil {
			return nil, err
		}
		var out []string
		for _, m := range idx.Manifests {
			if strings.HasSuffix(m.MediaType, "image.index.v1+json") || strings.HasSuffix(m.MediaType, "manifest.list.v2+json") {
				nested, ok := blobs[strings.TrimPrefix(m.Digest, "sha256:")]
				if !ok {
					return nil, fmt.Errorf("index %s not in the archive", m.Digest)
				}
				more, err := walk(nested, depth+1)
				if err != nil {
					return nil, err
				}
				out = append(out, more...)
				continue
			}
			if m.Platform == nil {
				out = append(out, "unknown")
				continue
			}
			p := m.Platform.OS + "/" + m.Platform.Architecture
			if m.Platform.Variant != "" {
				p += "/" + m.Platform.Variant
			}
			out = append(out, p)
		}
		return out, nil
	}
	raw, ok := blobs["index.json"]
	if !ok {
		return nil, fmt.Errorf("%s is not an OCI image layout archive (no index.json)", file)
	}
	got, err := walk(raw, 0)
	if err != nil {
		return nil, err
	}
	slices.Sort(got)
	return got, nil
}

// ImageArchiveAnnotations is the annotations on the archive's image index
// (the nested one buildx writes, or the top one).
func ImageArchiveAnnotations(file string) (map[string]string, error) {
	f, err := os.Open(file) //nolint:gosec // G304: the archive the workflow built
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	type index struct {
		Manifests []struct {
			MediaType string `json:"mediaType"`
			Digest    string `json:"digest"`
		} `json:"manifests"`
		Annotations map[string]string `json:"annotations"`
	}
	blobs := map[string][]byte{}
	tr := tar.NewReader(f)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if h.Name == "index.json" || (strings.HasPrefix(h.Name, "blobs/sha256/") && h.Size < 1<<20) {
			b, err := io.ReadAll(tr)
			if err != nil {
				return nil, err
			}
			blobs[strings.TrimPrefix(h.Name, "blobs/sha256/")] = b
		}
	}
	var top index
	if err := json.Unmarshal(blobs["index.json"], &top); err != nil {
		return nil, fmt.Errorf("%s: index.json: %w", file, err)
	}
	out := map[string]string{}
	for k, v := range top.Annotations {
		out[k] = v
	}
	for _, m := range top.Manifests {
		if strings.HasSuffix(m.MediaType, "image.index.v1+json") {
			var nested index
			if err := json.Unmarshal(blobs[strings.TrimPrefix(m.Digest, "sha256:")], &nested); err == nil {
				for k, v := range nested.Annotations {
					out[k] = v
				}
			}
		}
	}
	return out, nil
}
