package dockerx

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"strings"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/client"
)

// ImageInfo describes an image present on a host.
type ImageInfo struct {
	ID      string   `json:"id"`
	Tags    []string `json:"tags"`
	Created int64    `json:"created"`
	Size    int64    `json:"size"`
}

// ListImages returns images whose repository starts with repo+"/" (e.g. all
// shadowspray/* images). It lists every image and filters by tag in Go, which is
// more reliable across daemons than the server-side `reference` glob filter.
func ListImages(ctx context.Context, cli *client.Client, repo string) ([]ImageInfo, error) {
	imgs, err := cli.ImageList(ctx, image.ListOptions{All: false})
	if err != nil {
		return nil, err
	}
	prefix := repo + "/"
	var out []ImageInfo
	for _, im := range imgs {
		var tags []string
		for _, t := range im.RepoTags {
			if strings.HasPrefix(t, prefix) {
				tags = append(tags, t)
			}
		}
		if len(tags) == 0 {
			continue
		}
		out = append(out, ImageInfo{ID: im.ID, Tags: tags, Created: im.Created, Size: im.Size})
	}
	return out, nil
}

// RemoveImage removes an image by reference or id.
func RemoveImage(ctx context.Context, cli *client.Client, ref string) error {
	_, err := cli.ImageRemove(ctx, ref, image.RemoveOptions{Force: true, PruneChildren: true})
	return err
}

// TarFromFS packs a build context from an fs.FS subtree into a tar stream whose
// entry names are relative to root (so the Dockerfile ends up at the context
// root). Used to ship the embedded image context to any Docker host.
func TarFromFS(fsys fs.FS, root string) (io.Reader, error) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	err := fs.WalkDir(fsys, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		name := strings.TrimPrefix(p, root+"/")
		mode := int64(0o644)
		if strings.HasSuffix(name, ".sh") || strings.HasSuffix(name, ".py") {
			mode = 0o755
		}
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: mode, Size: int64(len(data))}); err != nil {
			return err
		}
		_, err = tw.Write(data)
		return err
	})
	if err != nil {
		return nil, err
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	return &buf, nil
}

// BuildImage builds an image on the host from a tar build context. It parses the
// build stream and returns an error when the daemon reports a build failure
// (those are delivered IN the stream, not as an API error). The full build
// output is accumulated and returned as buildLog for troubleshooting (and
// appended to the error on failure).
func BuildImage(ctx context.Context, cli *client.Client, contextTar io.Reader, tag string) (buildLog string, err error) {
	resp, err := cli.ImageBuild(ctx, contextTar, types.ImageBuildOptions{
		Tags:        []string{tag},
		Dockerfile:  "Dockerfile",
		Remove:      true,
		ForceRemove: true,
	})
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var log strings.Builder
	dec := json.NewDecoder(resp.Body)
	for {
		var m struct {
			Stream      string `json:"stream"`
			Status      string `json:"status"`
			Error       string `json:"error"`
			ErrorDetail struct {
				Message string `json:"message"`
			} `json:"errorDetail"`
		}
		if derr := dec.Decode(&m); derr != nil {
			if derr == io.EOF {
				break
			}
			return log.String(), derr
		}
		if m.Stream != "" {
			log.WriteString(m.Stream)
		} else if m.Status != "" {
			log.WriteString(m.Status + "\n")
		}
		if m.Error != "" || m.ErrorDetail.Message != "" {
			msg := m.Error
			if msg == "" {
				msg = m.ErrorDetail.Message
			}
			log.WriteString(msg + "\n")
			return log.String(), fmt.Errorf("build failed: %s", strings.TrimSpace(msg))
		}
	}
	return log.String(), nil
}

// EnsureImage builds the image from the embedded context when it is not present
// on the host. Returns whether a build was performed.
func EnsureImage(ctx context.Context, cli *client.Client, fsys fs.FS, root, tag string) (bool, error) {
	exists, err := ImageExists(ctx, cli, tag)
	if err != nil {
		return false, err
	}
	if exists {
		return false, nil
	}
	tarball, err := TarFromFS(fsys, root)
	if err != nil {
		return false, err
	}
	if _, err := BuildImage(ctx, cli, tarball, tag); err != nil {
		return false, err
	}
	return true, nil
}
