// Package hostmgr checks Docker host reachability and ensures the sprayer image
// is present, updating the host health recorded in the database.
package hostmgr

import (
	"context"
	"time"

	dockerassets "github.com/helviojunior/shadowspray/docker"
	"github.com/helviojunior/shadowspray/pkg/dockerx"
	"github.com/helviojunior/shadowspray/pkg/spraydb"
	"github.com/helviojunior/shadowspray/pkg/sprayer"
)

// Check pings a host and records its health. When ensureImage is true and the
// sprayer image is missing, it builds the image from the embedded context.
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

	ready, _ := dockerx.ImageExists(ctx, cli, sprayer.DefaultImage)
	if !ready && ensureImage {
		bctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
		built, berr := dockerx.EnsureImage(bctx, cli, dockerassets.TrevorSpray, dockerassets.TrevorSprayRoot, sprayer.DefaultImage)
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
