package orchestrator

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/docker/docker/client"

	"github.com/helviojunior/shadowspray/pkg/depsfetch"
	"github.com/helviojunior/shadowspray/pkg/dockerx"
	"github.com/helviojunior/shadowspray/pkg/log"
	"github.com/helviojunior/shadowspray/pkg/spraydb"
	"github.com/helviojunior/shadowspray/pkg/sprayer"
)

// Runner executes a planned container on a Docker host. It is an interface so the
// orchestrator can be tested without a real Docker daemon.
type Runner interface {
	// EnsureImage makes sure imageRef is present on the host, building it from
	// the downloaded context (for the given version) when missing. Returns
	// whether a build was performed.
	EnsureImage(ctx context.Context, host *spraydb.DockerHost, imageRef, version string) (bool, error)
	Run(ctx context.Context, host *spraydb.DockerHost, plan *sprayer.Plan, name string, sink dockerx.LogSink) (*dockerx.RunResult, error)
}

// DockerRunner is the production Runner backed by the Docker SDK. It caches one
// client per host.
type DockerRunner struct {
	mu      sync.Mutex
	clients map[int64]*client.Client
}

// NewDockerRunner creates a DockerRunner.
func NewDockerRunner() *DockerRunner {
	return &DockerRunner{clients: map[int64]*client.Client{}}
}

func (d *DockerRunner) clientFor(h *spraydb.DockerHost) (*client.Client, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if c, ok := d.clients[h.ID]; ok {
		return c, nil
	}
	c, err := dockerx.BuildClient(h)
	if err != nil {
		return nil, err
	}
	d.clients[h.ID] = c
	// Log the Docker server version on first connect, so the application logs
	// carry a prior call confirming the daemon (e.g. the nested dind) is
	// reachable and which version is in use.
	hctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	ver, herr := dockerx.Health(hctx, c)
	cancel()
	if herr != nil {
		log.Warn("docker server unreachable", "host", h.Name, "endpoint", h.Endpoint, "err", herr)
	} else {
		log.Info("docker server connected", "host", h.Name, "endpoint", h.Endpoint, "version", ver)
	}
	return c, nil
}

// EnsureImage builds the sprayer image on the host when it is missing. The build
// context is selected from the function embedded in imageRef
// (shadowspray/<function>:<version>), so the right image (TrevorSpray vs. the
// O365 MFA gap-matrix) is built.
func (d *DockerRunner) EnsureImage(ctx context.Context, host *spraydb.DockerHost, imageRef, version string) (bool, error) {
	cli, err := d.clientFor(host)
	if err != nil {
		return false, err
	}
	fsys, root := depsfetch.ContextForFunc(funcFromImageRef(imageRef), version)
	return dockerx.EnsureImage(ctx, cli, fsys, root, imageRef)
}

// funcFromImageRef extracts the function segment from a "repo/<function>:<tag>"
// image reference (e.g. "shadowspray/o365_mfa_gap_matrix:1.2.3" -> "o365_mfa_gap_matrix").
func funcFromImageRef(imageRef string) string {
	s := imageRef
	if i := strings.LastIndexByte(s, '/'); i >= 0 {
		s = s[i+1:]
	}
	if i := strings.IndexByte(s, ':'); i >= 0 {
		s = s[:i]
	}
	return s
}

// Run builds/reuses the host client and executes the plan.
func (d *DockerRunner) Run(ctx context.Context, host *spraydb.DockerHost, plan *sprayer.Plan, name string, sink dockerx.LogSink) (*dockerx.RunResult, error) {
	cli, err := d.clientFor(host)
	if err != nil {
		return nil, err
	}
	return dockerx.Run(ctx, cli, plan, name, sink)
}

// Close releases cached clients.
func (d *DockerRunner) Close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, c := range d.clients {
		_ = c.Close()
	}
	d.clients = map[int64]*client.Client{}
}
