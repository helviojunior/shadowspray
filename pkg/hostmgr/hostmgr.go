// Package hostmgr checks Docker host reachability, builds/ensures the sprayer
// image (versioned: shadowspray/<function>:<version>) and prunes old versions,
// updating the host health recorded in the database.
package hostmgr

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/helviojunior/shadowspray/internal/version"
	"github.com/helviojunior/shadowspray/pkg/depsfetch"
	"github.com/helviojunior/shadowspray/pkg/dockerx"
	"github.com/helviojunior/shadowspray/pkg/spraydb"
	"github.com/helviojunior/shadowspray/pkg/sprayer"
)

// currentImage is the primary versioned sprayer image (TrevorSpray).
func currentImage() string {
	return sprayer.ImageName(sprayer.FuncTrevorSpray, version.Version)
}

// currentImages lists every per-function image this app builds/manages on a
// host (TrevorSpray + the O365 MFA gap-matrix), paired with the build-context
// function so each is built from the right context.
func currentImages() []struct{ Func, Image string } {
	out := make([]struct{ Func, Image string }, 0, len(sprayer.Funcs))
	for _, fn := range sprayer.Funcs {
		out = append(out, struct{ Func, Image string }{fn, sprayer.ImageName(fn, version.Version)})
	}
	return out
}

// Check pings a host and records its health. When ensureImage is true and the
// sprayer image is missing, it builds it from the embedded/downloaded context.
func Check(ctx context.Context, store *spraydb.Store, host *spraydb.DockerHost, ensureImage bool) error {
	cli, err := dockerx.BuildClient(host)
	if err != nil {
		_ = store.UpdateDockerHostHealth(host.ID, spraydb.HostUnreachable, "", false)
		return err
	}
	defer cli.Close()

	ver, err := dockerx.Health(ctx, cli)
	if err != nil {
		_ = store.UpdateDockerHostHealth(host.ID, spraydb.HostUnreachable, "", false)
		return err
	}

	// Ready when every per-function image is present; build the missing ones when
	// ensureImage is set.
	ready := true
	for _, im := range currentImages() {
		present, _ := dockerx.ImageExists(ctx, cli, im.Image)
		if !present && ensureImage {
			bctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
			fsys, root := depsfetch.ContextForFunc(im.Func, version.Version)
			built, berr := dockerx.EnsureImage(bctx, cli, fsys, root, im.Image)
			cancel()
			present = berr == nil && (built || present)
		}
		if !present {
			ready = false
		}
	}

	return store.UpdateDockerHostHealth(host.ID, spraydb.HostHealthy, ver, ready)
}

// CheckAll checks every enabled host (best-effort; returns the first error).
func CheckAll(ctx context.Context, store *spraydb.Store, ensureImage bool) error {
	hosts, err := store.ListDockerHosts(true)
	if err != nil {
		return err
	}
	var firstErr error
	for _, h := range hosts {
		if err := Check(ctx, store, h, ensureImage); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// BuildResult reports what a build did.
type BuildResult struct {
	Image     string              `json:"image"`
	Removed   []string            `json:"removed"`
	OldImages []dockerx.ImageInfo `json:"old_images"` // present when removeOld was false
	DockerVer string              `json:"docker_version"`
	BuildLog  string              `json:"build_log"` // full docker build output (debug)
	Smoke     string              `json:"smoke"`     // smoke-test container output ("ping")
}

// Debug returns the collected build + smoke-test output for troubleshooting a
// failed build. Safe to call on a partially-populated result.
func (r *BuildResult) Debug() string {
	if r == nil {
		return ""
	}
	var b strings.Builder
	if r.BuildLog != "" {
		b.WriteString("=== build output ===\n")
		b.WriteString(strings.TrimRight(r.BuildLog, "\n"))
		b.WriteString("\n")
	}
	if r.Smoke != "" {
		b.WriteString("=== smoke test (container start) ===\n")
		b.WriteString(strings.TrimRight(r.Smoke, "\n"))
		b.WriteString("\n")
	}
	return b.String()
}

// Build (re)builds the versioned sprayer image on a host from the downloaded
// context. When removeOld is true, it also removes any other shadowspray/*
// images (different versions); otherwise it returns them so the caller can ask.
func Build(ctx context.Context, store *spraydb.Store, host *spraydb.DockerHost, removeOld bool) (*BuildResult, error) {
	cli, err := dockerx.BuildClient(host)
	if err != nil {
		return nil, err
	}
	defer cli.Close()

	res := &BuildResult{Image: currentImage()}

	// Build every per-function image from its own context, then smoke-test each.
	keep := map[string]bool{}
	for _, cur := range currentImages() {
		keep[cur.Image] = true

		bctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
		fsys, root := depsfetch.ContextForFunc(cur.Func, version.Version)
		tarball, terr := dockerx.TarFromFS(fsys, root)
		if terr != nil {
			cancel()
			return res, fmt.Errorf("build step (%s): prepare context: %w", cur.Func, terr)
		}

		// Step 1 — build the image. On failure the build output is kept on res for
		// troubleshooting (see res.Debug()).
		buildLog, berr := dockerx.BuildImage(bctx, cli, tarball, cur.Image)
		cancel()
		if res.BuildLog != "" {
			res.BuildLog += "\n"
		}
		res.BuildLog += "=== " + cur.Image + " ===\n" + buildLog
		if berr != nil {
			return res, fmt.Errorf("build step (%s): %w", cur.Func, berr)
		}

		// Step 2 — smoke test: actually start a container from the freshly built
		// image and run a trivial Python command, to validate the host can launch
		// containers (not just build them). Failure carries the container output.
		sctx, scancel := context.WithTimeout(ctx, 2*time.Minute)
		smoke, serr := dockerx.SmokeTest(sctx, cli, cur.Image, fmt.Sprintf("shadowspray-smoke-%d", time.Now().UnixNano()))
		scancel()
		if res.Smoke != "" {
			res.Smoke += "\n"
		}
		res.Smoke += "=== " + cur.Image + " ===\n" + smoke
		if serr != nil {
			return res, fmt.Errorf("smoke-test step (%s): %w", cur.Func, serr)
		}
	}

	if ver, e := dockerx.Health(ctx, cli); e == nil {
		res.DockerVer = ver
	}

	// Find other shadowspray/* images (old versions / functions no longer built).
	imgs, _ := dockerx.ListImages(ctx, cli, sprayer.ImageRepo)
	for _, im := range imgs {
		if imageHasAnyTag(im, keep) {
			continue // keep every image we just built
		}
		if removeOld {
			for _, tag := range im.Tags {
				if err := dockerx.RemoveImage(ctx, cli, tag); err == nil {
					res.Removed = append(res.Removed, tag)
				}
			}
		} else {
			res.OldImages = append(res.OldImages, im)
		}
	}

	_ = store.UpdateDockerHostHealth(host.ID, spraydb.HostHealthy, res.DockerVer, true)
	return res, nil
}

// Images lists the shadowspray/* images present on a host.
func Images(ctx context.Context, host *spraydb.DockerHost) ([]dockerx.ImageInfo, error) {
	cli, err := dockerx.BuildClient(host)
	if err != nil {
		return nil, err
	}
	defer cli.Close()
	return dockerx.ListImages(ctx, cli, sprayer.ImageRepo)
}

// RunTest runs the smoke test against the current sprayer image already present
// on the host: it starts a short-lived container with a trivial Python command
// to validate the host can actually launch containers. Returns the container
// output (and, on failure, the error carries the detail for troubleshooting).
func RunTest(ctx context.Context, host *spraydb.DockerHost) (string, error) {
	cli, err := dockerx.BuildClient(host)
	if err != nil {
		return "", err
	}
	defer cli.Close()

	img := currentImage()
	if ok, _ := dockerx.ImageExists(ctx, cli, img); !ok {
		return "", fmt.Errorf("image %s is not present on this host — build it first", img)
	}
	tctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	return dockerx.SmokeTest(tctx, cli, img, fmt.Sprintf("shadowspray-test-%d", time.Now().UnixNano()))
}

// RemoveImage removes one image (by tag/ref) from a host.
func RemoveImage(ctx context.Context, host *spraydb.DockerHost, ref string) error {
	cli, err := dockerx.BuildClient(host)
	if err != nil {
		return err
	}
	defer cli.Close()
	return dockerx.RemoveImage(ctx, cli, ref)
}

func imageHasTag(im dockerx.ImageInfo, tag string) bool {
	for _, t := range im.Tags {
		if strings.EqualFold(t, tag) {
			return true
		}
	}
	return false
}

// imageHasAnyTag reports whether any of the image's tags is in keep (the set of
// image refs we just built and want to preserve).
func imageHasAnyTag(im dockerx.ImageInfo, keep map[string]bool) bool {
	for _, t := range im.Tags {
		if keep[t] {
			return true
		}
	}
	return false
}
