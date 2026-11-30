// Package dockerx wraps the official Docker SDK to run sprayer jobs on local or
// remote Docker hosts WITHOUT bind-mounts: input files are streamed into the
// container and result files are copied back out through the Docker API.
package dockerx

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/docker/docker/client"

	"github.com/helviojunior/shadowspray/pkg/spraydb"
)

// BuildClient creates a Docker client for a configured host. Local hosts use the
// Unix socket (or the host's DOCKER_HOST default); remote hosts use the TCP
// endpoint, with mutual TLS when CA/cert/key PEMs are provided.
func BuildClient(h *spraydb.DockerHost) (*client.Client, error) {
	opts := []client.Opt{client.WithAPIVersionNegotiation()}

	endpoint := h.Endpoint
	if endpoint != "" {
		opts = append(opts, client.WithHost(endpoint))
	} else if h.Kind == spraydb.HostLocal {
		// Honor DOCKER_HOST / DOCKER_TLS_* from the environment (so a
		// docker-in-docker compose can point the local host at the dind
		// daemon); without them this falls back to the default Unix socket.
		opts = append(opts, client.FromEnv)
	}

	// Mutual TLS from in-memory PEMs: WithTLSClientConfig loads the config from
	// file paths at option-apply time, so we stage 0600 temp files, build the
	// client, then remove them immediately.
	if h.TLSCert != "" && h.TLSKey != "" {
		caPath, certPath, keyPath, cleanup, err := stageTLS(h)
		if err != nil {
			return nil, err
		}
		defer cleanup()
		opts = append(opts, client.WithTLSClientConfig(caPath, certPath, keyPath))
	}

	return client.NewClientWithOpts(opts...)
}

// Health pings the daemon and returns its server version.
func Health(ctx context.Context, cli *client.Client) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	v, err := cli.ServerVersion(ctx)
	if err != nil {
		return "", err
	}
	return v.Version, nil
}

// ImageExists reports whether an image reference is present on the host.
func ImageExists(ctx context.Context, cli *client.Client, ref string) (bool, error) {
	_, _, err := cli.ImageInspectWithRaw(ctx, ref)
	if err != nil {
		if client.IsErrNotFound(err) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func stageTLS(h *spraydb.DockerHost) (ca, cert, key string, cleanup func(), err error) {
	dir, err := os.MkdirTemp("", "shadowspray-tls-")
	if err != nil {
		return "", "", "", func() {}, err
	}
	cleanup = func() { _ = os.RemoveAll(dir) }
	write := func(name, pem string) (string, error) {
		if pem == "" {
			return "", nil
		}
		p := dir + "/" + name
		if err := os.WriteFile(p, []byte(pem), 0o600); err != nil {
			return "", err
		}
		return p, nil
	}
	if ca, err = write("ca.pem", h.TLSCA); err != nil {
		cleanup()
		return "", "", "", func() {}, fmt.Errorf("stage ca: %w", err)
	}
	if cert, err = write("cert.pem", h.TLSCert); err != nil {
		cleanup()
		return "", "", "", func() {}, fmt.Errorf("stage cert: %w", err)
	}
	if key, err = write("key.pem", h.TLSKey); err != nil {
		cleanup()
		return "", "", "", func() {}, fmt.Errorf("stage key: %w", err)
	}
	return ca, cert, key, cleanup, nil
}
