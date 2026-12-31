// Package depsfetch sources the external runtime dependencies (the sprayer
// container build context: Dockerfile + Python scripts) WITHOUT bloating the
// binary. It downloads the matching GitHub release archive (the app's version
// tag, falling back to main), caches it under ~/.shadowspray/cache so different
// instances reuse it, and falls back to the embedded copy only when offline.
package depsfetch

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	dockerassets "github.com/helviojunior/shadowspray/docker"
)

const repo = "helviojunior/shadowspray"

// ContextRoot is the path of the TrevorSpray build context inside the returned FS.
const ContextRoot = "docker/trevorspray"

// MFAContextRoot is the path of the O365 MFA gap-matrix build context.
const MFAContextRoot = "docker/o365_mfa_gap_matrix"

var httpClient = &http.Client{Timeout: 60 * time.Second}

var releaseRe = regexp.MustCompile(`^v?\d+\.\d+\.\d+`)

type candidate struct {
	ref string
	url string
}

// candidates lists the archives to try, in order: the exact version tag (when
// the build is a real release), then main.
// strictReleaseRe matches ONLY a clean release version like "1.2.3" or "v1.2.3"
// (anchored, no suffix). Anything else — empty, "dev", "1.2.3-dev", "1.2.3+x" —
// is a dev build.
var strictReleaseRe = regexp.MustCompile(`^v?\d+\.\d+\.\d+$`)

// isDevVersion reports whether a version denotes a local/dev build (so the
// embedded, locally-compiled build context should be used instead of fetching
// a published release archive).
func isDevVersion(version string) bool {
	v := strings.TrimSpace(version)
	if v == "" || strings.Contains(strings.ToLower(v), "dev") {
		return true
	}
	return !strictReleaseRe.MatchString(v)
}

func candidates(version string) []candidate {
	var out []candidate
	v := strings.TrimSpace(version)
	if releaseRe.MatchString(v) {
		tag := v
		if !strings.HasPrefix(tag, "v") {
			tag = "v" + tag
		}
		out = append(out, candidate{
			ref: tag,
			url: fmt.Sprintf("https://github.com/%s/archive/refs/tags/%s.zip", repo, tag),
		})
	}
	out = append(out, candidate{
		ref: "main",
		url: fmt.Sprintf("https://github.com/%s/archive/refs/heads/main.zip", repo),
	})
	return out
}

// TrevorSprayContext returns the build-context FS and its root. For a real
// release version it tries the cached/downloaded GitHub archive first and falls
// back to the embedded context. For a non-release (dev) build it uses the
// embedded context directly — that copy is compiled from the local source, so a
// developer's edits take effect after `go build` without clearing the cache or
// pushing to main.
func TrevorSprayContext(version string) (fs.FS, string) {
	return contextFor(version, dockerassets.TrevorSpray, dockerassets.TrevorSprayRoot, ContextRoot)
}

// MFAGapMatrixContext returns the build context for the O365 MFA gap-matrix
// image, with the same dev/release/offline behaviour as TrevorSprayContext.
func MFAGapMatrixContext(version string) (fs.FS, string) {
	return contextFor(version, dockerassets.O365MFAGapMatrix, dockerassets.O365MFAGapMatrixRoot, MFAContextRoot)
}

// ContextForFunc selects the build context for a per-function image (see
// sprayer.FuncTrevorSpray / sprayer.FuncO365MFAGapMatrix). Unknown functions
// fall back to the TrevorSpray context.
func ContextForFunc(fn, version string) (fs.FS, string) {
	switch fn {
	case "o365_mfa_gap_matrix":
		return MFAGapMatrixContext(version)
	default:
		return TrevorSprayContext(version)
	}
}

// contextFor implements the shared dev/release/offline context resolution for a
// per-function build context: dev builds use the embedded copy (so local edits
// take effect after `go build`); release builds try the cached/downloaded
// GitHub archive first, then fall back to the embedded copy.
func contextFor(version string, embFS fs.FS, embRoot, ctxRoot string) (fs.FS, string) {
	if isDevVersion(version) {
		return embFS, embRoot
	}
	if cache, err := cacheDir(); err == nil {
		for _, c := range candidates(version) {
			dir := filepath.Join(cache, c.ref)
			if fileExists(filepath.Join(dir, ctxRoot, "Dockerfile")) {
				return os.DirFS(dir), ctxRoot // cached
			}
			if err := fetchAndExtract(c.url, dir); err == nil &&
				fileExists(filepath.Join(dir, ctxRoot, "Dockerfile")) {
				return os.DirFS(dir), ctxRoot
			}
		}
	}
	// Offline / download failed: use the embedded copy.
	return embFS, embRoot
}

// cacheDir is ~/.shadowspray/cache, created on demand. Always the HOME-based
// cache (shared across instances), regardless of --data-dir / --home.
func cacheDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, ".shadowspray", "cache")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// fetchAndExtract downloads a repo zip and extracts its single top-level folder
// into destDir (so destDir directly contains docker/, etc.).
func fetchAndExtract(url, destDir string) error {
	data, err := download(url)
	if err != nil {
		return err
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}

	tmp := destDir + ".tmp"
	_ = os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	var top string
	for _, f := range zr.File {
		name := f.Name
		// Record the archive's single top-level directory.
		if i := strings.IndexByte(name, '/'); i > 0 && top == "" {
			top = name[:i]
		}
		// Zip-slip protection.
		clean := filepath.Clean(name)
		if strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) {
			continue
		}
		dest := filepath.Join(tmp, clean)
		if f.FileInfo().IsDir() {
			_ = os.MkdirAll(dest, 0o755)
			continue
		}
		if err := extractFile(f, dest); err != nil {
			return err
		}
	}
	if top == "" {
		return fmt.Errorf("archive has no top-level directory")
	}

	_ = os.RemoveAll(destDir)
	if err := os.MkdirAll(filepath.Dir(destDir), 0o700); err != nil {
		return err
	}
	return os.Rename(filepath.Join(tmp, top), destDir)
}

func extractFile(f *zip.File, dest string) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	mode := f.Mode()
	if mode == 0 {
		mode = 0o644
	}
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, io.LimitReader(rc, 64<<20)) // 64 MiB per file cap
	return err
}

func download(url string) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	// Generic client name — never leak user/project details.
	req.Header.Set("User-Agent", "shadowspray")
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download %s: status %d", url, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 256<<20)) // 256 MiB cap
}
