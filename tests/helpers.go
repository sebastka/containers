package helpers

import (
	"archive/tar"
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	tcexec "github.com/testcontainers/testcontainers-go/exec"
	"github.com/testcontainers/testcontainers-go/log"
	"github.com/testcontainers/testcontainers-go/wait"

	dockerclient "github.com/moby/moby/client"
)

// GetTestImage returns the image to test from TEST_IMAGE env var or falls back to the default
func GetTestImage(defaultImage string) string {
	image := os.Getenv("TEST_IMAGE")
	if image == "" {
		return defaultImage
	}
	return image
}

// ContainerConfig holds optional container configuration
type ContainerConfig struct {
	Env map[string]string // Environment variables to set in the container
}

// applyContainerConfig applies optional container configuration
func applyContainerConfig(config *ContainerConfig) []testcontainers.ContainerCustomizer {
	var opts []testcontainers.ContainerCustomizer

	if config == nil {
		return opts
	}

	if len(config.Env) > 0 {
		opts = append(opts, testcontainers.WithEnv(config.Env))
	}

	return opts
}

// tLogConsumer pipes container stdout/stderr to t.Log so failing tests surface what the container said.
//
// It guards against the "Log in goroutine after Test completed" panic itself instead of relying on
// the library to join its log-pump goroutine. On testcontainers-go v0.42.0, stopLogProduction only
// cancels the pump's context and returns without waiting, so a late line can still arrive after the
// test has finished. A t.Cleanup marks the consumer closed and Accept drops anything after that.
type tLogConsumer struct {
	mu     sync.Mutex
	t      *testing.T
	closed bool
}

func newTLogConsumer(t *testing.T) *tLogConsumer {
	t.Helper()

	c := &tLogConsumer{t: t}
	t.Cleanup(func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.closed = true
	})

	return c
}

func (c *tLogConsumer) Accept(l testcontainers.Log) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.closed {
		return
	}

	c.t.Logf("[%s] %s", l.LogType, l.Content)
}

// runContainer is a tiny helper to start a container with common patterns: log forwarding,
// CleanupContainer registration, and immediate error check.
func runContainer(t *testing.T, ctx context.Context, image string, opts ...testcontainers.ContainerCustomizer) testcontainers.Container {
	t.Helper()

	opts = append([]testcontainers.ContainerCustomizer{
		testcontainers.WithLogger(log.TestLogger(t)),
		testcontainers.WithLogConsumers(newTLogConsumer(t)),
	}, opts...)

	c, err := testcontainers.Run(ctx, image, opts...)
	testcontainers.CleanupContainer(t, c)
	require.NoError(t, err)
	return c
}

// requireExitZero waits for container exit (via wait strategy set by caller) and asserts the exit code is zero.
func requireExitZero(t *testing.T, ctx context.Context, c testcontainers.Container, what string) {
	t.Helper()
	state, err := c.State(ctx)
	require.NoError(t, err)
	require.Equal(t, 0, state.ExitCode, what)
}

// HTTPTestConfig holds the configuration for HTTP endpoint tests
type HTTPTestConfig struct {
	Port       string
	Path       string
	StatusCode int
	Timeout    time.Duration // optional startup timeout for the HTTP wait strategy (0 = library default)
}

// RequireHTTPEndpoint tests that an HTTP endpoint is accessible and returns the expected status code
func RequireHTTPEndpoint(t *testing.T, image string, httpConfig HTTPTestConfig, containerConfig *ContainerConfig) {
	t.Helper()

	if httpConfig.Path == "" {
		httpConfig.Path = "/"
	}
	if httpConfig.StatusCode == 0 {
		httpConfig.StatusCode = 200
	}

	portStr := httpConfig.Port + "/tcp"

	httpWait := wait.ForHTTP(httpConfig.Path).WithPort(portStr).WithStatusCodeMatcher(func(status int) bool {
		return status == httpConfig.StatusCode
	})
	if httpConfig.Timeout > 0 {
		httpWait = httpWait.WithStartupTimeout(httpConfig.Timeout)
	}

	opts := []testcontainers.ContainerCustomizer{
		testcontainers.WithExposedPorts(portStr),
		testcontainers.WithWaitStrategy(
			wait.ForListeningPort(portStr),
			httpWait,
		),
	}

	opts = append(opts, applyContainerConfig(containerConfig)...)

	_ = runContainer(t, t.Context(), image, opts...)
}

// createStopped creates a container from image without starting it, so an image's filesystem can
// be read without running anything in it.
func createStopped(t *testing.T, image string) (*dockerclient.Client, string) {
	t.Helper()

	ctr, err := testcontainers.Run(t.Context(), image,
		testcontainers.WithNoStart(),
		testcontainers.WithCmd("/"),
		testcontainers.WithLogger(log.TestLogger(t)),
	)
	testcontainers.CleanupContainer(t, ctr)
	require.NoError(t, err)

	cli, err := dockerclient.New(dockerclient.FromEnv)
	require.NoError(t, err)
	t.Cleanup(func() { _ = cli.Close() })

	return cli, ctr.GetContainerID()
}

// RequireFileExists tests that a file exists in the image by inspecting its filesystem directly,
// without starting the container. Works for images with no shell or executables.
func RequireFileExists(t *testing.T, image string, filePath string) {
	t.Helper()

	cli, id := createStopped(t, image)

	_, err := cli.ContainerStatPath(t.Context(), id, dockerclient.ContainerStatPathOptions{Path: filePath})
	require.NoError(t, err, "file %q should exist in image %q", filePath, image)
}

// ListFiles returns the absolute paths of all regular files under dir in the image, without starting
// the container. Works for images with no shell or executables.
func ListFiles(t *testing.T, image string, dir string) []string {
	t.Helper()

	dir = path.Clean(dir)
	cli, id := createStopped(t, image)

	res, err := cli.CopyFromContainer(t.Context(), id, dockerclient.CopyFromContainerOptions{SourcePath: dir})
	require.NoError(t, err, "directory %q should exist in image %q", dir, image)
	defer res.Content.Close()

	var files []string
	tr := tar.NewReader(res.Content)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
		if hdr.Typeflag == tar.TypeReg {
			// tar entries are relative to the parent of dir, e.g. "nginx/conf.d/default.conf"
			files = append(files, path.Join(path.Dir(dir), hdr.Name))
		}
	}
	return files
}

// RequireCommandSucceeds tests that a command runs successfully in the container (exit code 0)
func RequireCommandSucceeds(t *testing.T, image string, config *ContainerConfig, entrypoint string, args ...string) {
	t.Helper()

	opts := []testcontainers.ContainerCustomizer{
		testcontainers.WithEntrypoint(entrypoint),
		testcontainers.WithWaitStrategy(wait.ForExit()),
	}

	if len(args) > 0 {
		opts = append(opts, testcontainers.WithEntrypointArgs(args...))
	}

	opts = append(opts, applyContainerConfig(config)...)

	ctx := t.Context()
	container := runContainer(t, ctx, image, opts...)
	requireExitZero(t, ctx, container, fmt.Sprintf("command '%s %v' should succeed", entrypoint, args))
}

// RequireExecSucceeds runs a command inside an already running container and asserts it exits 0,
// where RequireCommandSucceeds starts a fresh one.
func RequireExecSucceeds(t *testing.T, c testcontainers.Container, cmd ...string) {
	t.Helper()

	code, reader, err := c.Exec(t.Context(), cmd, tcexec.Multiplexed())
	require.NoError(t, err)
	output, err := io.ReadAll(reader)
	require.NoError(t, err)
	require.Equal(t, 0, code, "command %v should succeed, output: %s", cmd, output)
}
