package dockerx

import (
	"archive/tar"
	"bytes"
	"context"
	"io"
	"io/fs"
	"strings"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/filters"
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

// ListImages returns images whose reference starts with repo+"/" (e.g. all
// shadowspray/* images), so the UI can show and prune old versions.
func ListImages(ctx context.Context, cli *client.Client, repo string) ([]ImageInfo, error) {
	f := filters.NewArgs()
	f.Add("reference", repo+"/*")
	imgs, err := cli.ImageList(ctx, image.ListOptions{Filters: f})
	if err != nil {
		return nil, err
	}
	out := make([]ImageInfo, 0, len(imgs))
	for _, im := range imgs {
		out = append(out, ImageInfo{ID: im.ID, Tags: im.RepoTags, Created: im.Created, Size: im.Size})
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

// BuildImage builds an image on the host from a tar build context.
func BuildImage(ctx context.Context, cli *client.Client, contextTar io.Reader, tag string) error {
	resp, err := cli.ImageBuild(ctx, contextTar, types.ImageBuildOptions{
		Tags:        []string{tag},
		Dockerfile:  "Dockerfile",
		Remove:      true,
		ForceRemove: true,
	})
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	// Drain the build output (so the build actually runs to completion).
	_, err = io.Copy(io.Discard, resp.Body)
	return err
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
	if err := BuildImage(ctx, cli, tarball, tag); err != nil {
		return false, err
	}
	return true, nil
}
