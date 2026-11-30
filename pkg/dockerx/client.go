// Package dockerx wraps the official Docker SDK to run sprayer jobs on local or
// remote Docker hosts WITHOUT bind-mounts: input files are streamed into the
// container and result files are copied back out through the Docker API.
package dockerx

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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
		// Resolve the local endpoint the way the `docker` CLI does: DOCKER_HOST
		// env first (so a docker-in-docker compose works), then the current
		// docker context, then common socket paths. The SDK only reads
		// DOCKER_HOST, so without this a Docker Desktop / custom-context setup
		// (e.g. ~/.kiri/run/docker.sock) would wrongly fall back to
		// /var/run/docker.sock and appear unreachable.
		if ep := resolveLocalHost(); ep != "" {
			opts = append(opts, client.WithHost(ep))
		} else {
			opts = append(opts, client.FromEnv)
		}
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

// resolveLocalHost returns the local Docker endpoint, mimicking the CLI:
//  1. DOCKER_HOST (env)
//  2. the active docker context (DOCKER_CONTEXT env or ~/.docker/config.json's
//     currentContext -> ~/.docker/contexts/meta/<sha256(name)>/meta.json)
//  3. a probe of the usual socket paths
//
// Returns "" to let the SDK apply its own default.
func resolveLocalHost() string {
	if h := os.Getenv("DOCKER_HOST"); h != "" {
		return h
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}

	ctxName := os.Getenv("DOCKER_CONTEXT")
	if ctxName == "" {
		if b, err := os.ReadFile(filepath.Join(home, ".docker", "config.json")); err == nil {
			var cfg struct {
				CurrentContext string `json:"currentContext"`
			}
			if json.Unmarshal(b, &cfg) == nil {
				ctxName = cfg.CurrentContext
			}
		}
	}
	if ctxName != "" && ctxName != "default" {
		sum := sha256.Sum256([]byte(ctxName))
		meta := filepath.Join(home, ".docker", "contexts", "meta", hex.EncodeToString(sum[:]), "meta.json")
		if b, err := os.ReadFile(meta); err == nil {
			var m struct {
				Endpoints map[string]struct {
					Host string `json:"Host"`
				} `json:"Endpoints"`
			}
			if json.Unmarshal(b, &m) == nil {
				if ep, ok := m.Endpoints["docker"]; ok && ep.Host != "" {
					return ep.Host
				}
			}
		}
	}

	for _, p := range []string{"/var/run/docker.sock", filepath.Join(home, ".docker", "run", "docker.sock")} {
		if st, err := os.Stat(p); err == nil && st.Mode()&os.ModeSocket != 0 {
			return "unix://" + p
		}
	}
	return ""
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
