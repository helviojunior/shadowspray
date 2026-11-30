// Package hostmgr checks Docker host reachability, builds/ensures the sprayer
// image (versioned: shadowspray/<function>:<version>) and prunes old versions,
// updating the host health recorded in the database.
package hostmgr

import (
	"context"
	"strings"
	"time"

	"github.com/helviojunior/shadowspray/internal/version"
	"github.com/helviojunior/shadowspray/pkg/depsfetch"
	"github.com/helviojunior/shadowspray/pkg/dockerx"
	"github.com/helviojunior/shadowspray/pkg/spraydb"
	"github.com/helviojunior/shadowspray/pkg/sprayer"
)

// currentImage is the versioned sprayer image this build targets.
func currentImage() string {
	return sprayer.ImageName(sprayer.FuncTrevorSpray, version.Version)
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

	ready, _ := dockerx.ImageExists(ctx, cli, currentImage())
	if !ready && ensureImage {
		bctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
		fsys, root := depsfetch.TrevorSprayContext(version.Version)
		built, berr := dockerx.EnsureImage(bctx, cli, fsys, root, currentImage())
		cancel()
		ready = berr == nil && (built || ready)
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

	img := currentImage()
	bctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	fsys, root := depsfetch.TrevorSprayContext(version.Version)
	tarball, err := dockerx.TarFromFS(fsys, root)
	if err != nil {
		return nil, err
	}
	if err := dockerx.BuildImage(bctx, cli, tarball, img); err != nil {
		return nil, err
	}

	res := &BuildResult{Image: img}
	if ver, e := dockerx.Health(ctx, cli); e == nil {
		res.DockerVer = ver
	}

	// Find other shadowspray/* images (old versions).
	imgs, _ := dockerx.ListImages(ctx, cli, sprayer.ImageRepo)
	for _, im := range imgs {
		if imageHasTag(im, img) {
			continue // keep the one we just built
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
