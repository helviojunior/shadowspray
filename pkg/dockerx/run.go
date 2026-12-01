package dockerx

import (
	"archive/tar"
	"bytes"
	"context"
	"fmt"
	"io"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/client"
	"github.com/docker/docker/pkg/stdcopy"

	"github.com/helviojunior/shadowspray/pkg/sprayer"
)

// LogSink receives container output chunks as they stream (for the live
// Jenkins-style console). stream is "stdout" or "stderr". It may be nil.
type LogSink func(stream string, chunk []byte)

// RunResult is the outcome of executing one container.
type RunResult struct {
	ExitCode  int
	Logs      []byte
	Collected map[string][]byte // basename -> file bytes
}

// Run executes a sprayer Plan on the host as an ephemeral container, with no
// bind-mount: inputs are streamed in, the container runs to completion, logs and
// result files are pulled back, and the container is removed. When sink is
// non-nil, output is also delivered live as it arrives.
func Run(ctx context.Context, cli *client.Client, plan *sprayer.Plan, name string, sink LogSink) (*RunResult, error) {
	cfg := &container.Config{
		Image:      plan.Image,
		Cmd:        plan.Cmd,
		Env:        plan.Env,
		WorkingDir: plan.WorkDir,
	}
	host := &container.HostConfig{
		// Force a readable log driver so the live console works regardless of the
		// host daemon's default (journald/syslog/none would otherwise be
		// un-streamable through the API).
		LogConfig: container.LogConfig{Type: "json-file"},
	} // no mounts; capabilities set by the image

	created, err := cli.ContainerCreate(ctx, cfg, host, nil, nil, name)
	if err != nil {
		return nil, fmt.Errorf("create: %w", err)
	}
	id := created.ID
	defer func() {
		rmCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = cli.ContainerRemove(rmCtx, id, container.RemoveOptions{Force: true})
	}()

	// Stream input files into the container (tar rooted at "/").
	if len(plan.Inputs) > 0 {
		tarball, err := tarFiles(plan.Inputs)
		if err != nil {
			return nil, fmt.Errorf("pack inputs: %w", err)
		}
		if err := cli.CopyToContainer(ctx, id, "/", tarball, container.CopyToContainerOptions{}); err != nil {
			return nil, fmt.Errorf("copy inputs: %w", err)
		}
	}

	res := &RunResult{Collected: map[string][]byte{}}

	// Start the container FIRST, then attach the log stream. Attaching a Follow
	// stream to a not-yet-started container returns EOF immediately on many
	// daemons, so we would miss ALL output (the live console then only shows the
	// orchestrator's own "starting" line). ContainerLogs defaults to Tail=all, so
	// attaching right after start replays the whole log from the beginning and
	// then follows — nothing is lost.
	if err := cli.ContainerStart(ctx, id, container.StartOptions{}); err != nil {
		return nil, fmt.Errorf("start: %w", err)
	}

	var logBuf bytes.Buffer
	var logMu sync.Mutex
	logDone := make(chan struct{})
	logs, lerr := cli.ContainerLogs(ctx, id, container.LogsOptions{ShowStdout: true, ShowStderr: true, Follow: true})
	if lerr == nil {
		go func() {
			defer close(logDone)
			so := &sinkWriter{stream: "stdout", sink: sink, buf: &logBuf, mu: &logMu}
			se := &sinkWriter{stream: "stderr", sink: sink, buf: &logBuf, mu: &logMu}
			_, _ = stdcopy.StdCopy(so, se, logs)
			logs.Close()
		}()
	} else {
		// Surface the reason in the live console instead of silently showing nothing.
		if sink != nil {
			sink("stderr", []byte("[shadowspray] could not read container logs: "+lerr.Error()+"\n"))
		}
		close(logDone)
	}

	// Wait for completion.
	statusCh, errCh := cli.ContainerWait(ctx, id, container.WaitConditionNotRunning)
	select {
	case werr := <-errCh:
		if werr != nil {
			return res, fmt.Errorf("wait: %w", werr)
		}
	case st := <-statusCh:
		res.ExitCode = int(st.StatusCode)
	case <-ctx.Done():
		return res, ctx.Err()
	}

	<-logDone // let the follow stream drain
	logMu.Lock()
	res.Logs = append([]byte(nil), logBuf.Bytes()...)
	logMu.Unlock()

	// Copy result files/dirs back out and flatten to basenames.
	for _, p := range plan.Collect {
		if err := collect(ctx, cli, id, p, res.Collected); err != nil {
			// Missing optional outputs are not fatal (e.g. tor_info.json without Tor).
			continue
		}
	}
	return res, nil
}

// SmokeTest validates that the host can actually start a container from the
// freshly built image: it runs the image with the entrypoint overridden to a
// tiny Python one-liner ("ping"), waits for it to exit, and checks the exit
// code and output. The container is always removed. The captured output is
// returned as debug for troubleshooting (and on failure it is wrapped into the
// error). The image is python-based, so python3 is always present.
func SmokeTest(ctx context.Context, cli *client.Client, image string, name string) (output string, err error) {
	const marker = "ping"
	cfg := &container.Config{
		Image:      image,
		Entrypoint: []string{"python3"},
		Cmd:        []string{"-c", "print('" + marker + "')"},
	}
	created, err := cli.ContainerCreate(ctx, cfg, &container.HostConfig{LogConfig: container.LogConfig{Type: "json-file"}}, nil, nil, name)
	if err != nil {
		return "", fmt.Errorf("smoke test: create container: %w", err)
	}
	id := created.ID
	defer func() {
		rmCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = cli.ContainerRemove(rmCtx, id, container.RemoveOptions{Force: true})
	}()

	if err := cli.ContainerStart(ctx, id, container.StartOptions{}); err != nil {
		return "", fmt.Errorf("smoke test: start container: %w", err)
	}

	statusCh, errCh := cli.ContainerWait(ctx, id, container.WaitConditionNotRunning)
	var exit int
	select {
	case werr := <-errCh:
		if werr != nil {
			return "", fmt.Errorf("smoke test: wait: %w", werr)
		}
	case st := <-statusCh:
		exit = int(st.StatusCode)
	case <-ctx.Done():
		return "", fmt.Errorf("smoke test: %w", ctx.Err())
	}

	var buf bytes.Buffer
	if logs, lerr := cli.ContainerLogs(ctx, id, container.LogsOptions{ShowStdout: true, ShowStderr: true}); lerr == nil {
		_, _ = stdcopy.StdCopy(&buf, &buf, logs)
		logs.Close()
	}
	output = strings.TrimSpace(buf.String())

	if exit != 0 {
		return output, fmt.Errorf("smoke test: container exited with code %d; output: %s", exit, output)
	}
	if !strings.Contains(output, marker) {
		return output, fmt.Errorf("smoke test: unexpected output (wanted %q): %s", marker, output)
	}
	return output, nil
}

// sinkWriter accumulates container output and forwards each chunk to the live
// LogSink (if any). One instance per stream (stdout/stderr).
type sinkWriter struct {
	stream string
	sink   LogSink
	buf    *bytes.Buffer
	mu     *sync.Mutex
}

func (w *sinkWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	w.buf.Write(p)
	w.mu.Unlock()
	if w.sink != nil {
		w.sink(w.stream, append([]byte(nil), p...))
	}
	return len(p), nil
}

// collect copies a container path (file or dir) out and stores each regular file
// under its basename in dst.
func collect(ctx context.Context, cli *client.Client, id, srcPath string, dst map[string][]byte) error {
	rc, _, err := cli.CopyFromContainer(ctx, id, srcPath)
	if err != nil {
		return err
	}
	defer rc.Close()
	tr := tar.NewReader(rc)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		var buf bytes.Buffer
		if _, err := io.CopyN(&buf, tr, hdr.Size); err != nil && err != io.EOF {
			return err
		}
		dst[path.Base(hdr.Name)] = buf.Bytes()
	}
}

// tarFiles builds a tar stream whose entries are the given absolute container
// paths (leading "/" stripped so they extract relative to "/").
func tarFiles(files map[string][]byte) (io.Reader, error) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for p, content := range files {
		name := strings.TrimPrefix(p, "/")
		hdr := &tar.Header{Name: name, Mode: 0o644, Size: int64(len(content))}
		if err := tw.WriteHeader(hdr); err != nil {
			return nil, err
		}
		if _, err := tw.Write(content); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	return &buf, nil
}
