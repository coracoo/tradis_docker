package dockerproxy

// Public: local Docker settings. Remote transport is wired only by Full/Agent.
import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/client"
)

const helperLabel = "com.tradis.docker-proxy-helper"

type Service struct {
	Docker          *client.Client
	SelfContainerID string
}

func (s *Service) Read(ctx context.Context) (*Status, error) {
	status, _, _, err := s.inspect(ctx)
	return status, err
}

func (s *Service) Update(ctx context.Context, desired Settings) (*Status, error) {
	status, original, files, err := s.inspect(ctx)
	if err != nil {
		return nil, err
	}
	if status == nil {
		return nil, nil
	}
	return updateConfiguration(ctx, files, status, original, desired)
}

func (s *Service) inspect(ctx context.Context) (*Status, []byte, hostFiles, error) {
	info, err := s.Docker.Info(ctx)
	if err != nil {
		return nil, nil, nil, ErrDetection
	}
	hint := strings.ToLower(info.OperatingSystem + " " + info.ServerVersion + " " + info.DockerRootDir)
	qnap := strings.Contains(hint, "qnap") || strings.Contains(hint, "container-station") || strings.Contains(hint, "quts")
	if info.OSType != "linux" {
		return nil, nil, nil, nil
	}
	if len(s.SelfContainerID) < 12 {
		if qnap {
			return nil, nil, nil, ErrUnavailable
		}
		return nil, nil, nil, nil
	}
	self, err := s.Docker.ContainerInspect(ctx, s.SelfContainerID)
	if err != nil || self.ContainerJSONBase == nil || !strings.HasPrefix(self.ID, s.SelfContainerID) || self.Image == "" {
		if qnap {
			return nil, nil, nil, ErrUnavailable
		}
		return nil, nil, nil, nil
	}
	files, err := newDockerFiles(ctx, s.Docker, self.Image)
	if err != nil {
		return nil, nil, nil, err
	}
	defer files.closeRead()
	runtime := Settings{Enabled: info.HTTPProxy != "" || info.HTTPSProxy != "", HTTPProxy: info.HTTPProxy, HTTPSProxy: info.HTTPSProxy, NoProxy: info.NoProxy}
	mirrors := []string{}
	if info.RegistryConfig != nil {
		mirrors = info.RegistryConfig.Mirrors
	}
	status, original, err := readConfiguration(ctx, files, runtime, mirrors)
	if errors.Is(err, os.ErrNotExist) && !qnap {
		return nil, nil, nil, nil
	}
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			err = ErrUnavailable
		}
		return nil, nil, nil, err
	}
	// Docker daemon flags/config take precedence over launcher environment.
	// Refuse to silently save an environment value that cannot become effective.
	config, err := files.Read(ctx, "/etc/docker/daemon.json")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil, err
	}
	if len(config) != 0 {
		var daemon map[string]json.RawMessage
		if json.Unmarshal(config, &daemon) != nil {
			return nil, nil, nil, ErrOverride
		}
		if proxy := daemon["proxies"]; len(proxy) != 0 && string(proxy) != "null" && string(proxy) != "{}" {
			return nil, nil, nil, ErrOverride
		}
	}
	return status, original, files, nil
}

type dockerFiles struct {
	client  *client.Client
	image   string
	volumes []string
	readID  string
}

func newDockerFiles(ctx context.Context, cli *client.Client, image string) (*dockerFiles, error) {
	info, _, err := cli.ImageInspectWithRaw(ctx, image)
	if err != nil || info.Config == nil {
		return nil, ErrUnavailable
	}
	f := &dockerFiles{client: cli, image: info.ID}
	for directory := range info.Config.Volumes {
		if !path.IsAbs(directory) || path.Clean(directory) != directory || directory == "/" || directory == "/target" || strings.HasPrefix(directory, "/target/") || directory == "/request" {
			return nil, ErrUnsupported
		}
		f.volumes = append(f.volumes, directory)
	}
	return f, nil
}

func (f *dockerFiles) create(ctx context.Context, directory string, write bool, command []string) (string, error) {
	limit := int64(32)
	host := &container.HostConfig{
		NetworkMode: "none", ReadonlyRootfs: !write, CapDrop: []string{"ALL"},
		SecurityOpt: []string{"no-new-privileges:true"}, LogConfig: container.LogConfig{Type: "none"},
		Resources: container.Resources{Memory: 64 << 20, PidsLimit: &limit},
		Mounts:    []mount.Mount{{Type: mount.TypeBind, Source: directory, Target: "/target", ReadOnly: !write}},
	}
	if write {
		host.CapAdd = []string{"CHOWN", "FOWNER", "DAC_OVERRIDE"}
	} else if directory == "/etc/config" {
		// One never-started reader covers the fixed package registry, its observed
		// launcher and daemon.json. Identical /share mapping resolves QNAP aliases.
		host.Mounts = append(host.Mounts,
			mount.Mount{Type: mount.TypeBind, Source: "/share", Target: "/share", ReadOnly: true},
			mount.Mount{Type: mount.TypeBind, Source: "/etc", Target: "/host-etc", ReadOnly: true})
	}
	// Do not inherit/populate the application's image-declared data volumes.
	// The helper needs only the explicit config directory and disposable memory.
	for _, directory := range f.volumes {
		host.Mounts = append(host.Mounts, mount.Mount{Type: mount.TypeTmpfs, Target: directory, TmpfsOptions: &mount.TmpfsOptions{SizeBytes: 1 << 20, Mode: 0700}})
	}
	var random [12]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", ErrUnavailable
	}
	name := "tradis-proxy-" + hex.EncodeToString(random[:])
	created, err := f.client.ContainerCreate(ctx, &container.Config{
		Image: f.image, User: "0:0", WorkingDir: "/", Entrypoint: []string{"/bin/sh"}, Cmd: command,
		Labels: map[string]string{helperLabel: "true"}, NetworkDisabled: true,
		Healthcheck: &container.HealthConfig{Test: []string{"NONE"}},
	}, host, nil, nil, name)
	if err != nil {
		f.remove(name)
		// Mount type=bind never creates a missing host directory.
		if strings.Contains(err.Error(), "bind source path does not exist") {
			return "", os.ErrNotExist
		}
		return "", fmt.Errorf("create proxy helper: %w", errors.Join(ErrUnavailable, ctx.Err()))
	}
	return created.ID, nil
}

func (f *dockerFiles) remove(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = f.client.ContainerRemove(ctx, id, types.ContainerRemoveOptions{Force: true, RemoveVolumes: true})
}

func (f *dockerFiles) Read(ctx context.Context, filename string) ([]byte, error) {
	id, location := f.readID, "/target/"+path.Base(filename)
	if id == "" {
		var err error
		id, err = f.create(ctx, path.Dir(filename), false, []string{"-c", "exit 0"})
		if err != nil {
			return nil, err
		}
		if filename == "/etc/config/qpkg.conf" {
			f.readID = id
		} else {
			defer f.remove(id)
		}
	} else {
		switch {
		case filename == "/etc/docker/daemon.json":
			location = "/host-etc/docker/daemon.json"
		case strings.HasPrefix(filename, "/share/") && path.Base(filename) == "run-docker.sh":
			location = filename
		case filename == "/etc/config/qpkg.conf":
		default:
			return nil, ErrUnsupported
		}
	}
	stream, stat, err := f.client.CopyFromContainer(ctx, id, location)
	if err != nil {
		if client.IsErrNotFound(err) {
			return nil, os.ErrNotExist
		}
		return nil, ErrUnavailable
	}
	defer stream.Close()
	if stat.Mode&os.ModeSymlink != 0 || !stat.Mode.IsRegular() || stat.Size > maxFileBytes {
		return nil, ErrUnsupported
	}
	reader := tar.NewReader(io.LimitReader(stream, maxFileBytes+4096))
	header, err := reader.Next()
	if err != nil || header.Typeflag != tar.TypeReg || header.Size > maxFileBytes {
		return nil, ErrUnsupported
	}
	data, err := io.ReadAll(io.LimitReader(reader, maxFileBytes+1))
	if err != nil || len(data) > maxFileBytes {
		return nil, ErrUnavailable
	}
	return data, nil
}

func (f *dockerFiles) closeRead() {
	if f.readID != "" {
		f.remove(f.readID)
		f.readID = ""
	}
}

// No user values enter a shell command, Docker environment or container logs.
// flock survives cancellation; rename publishes a complete, syntax-checked file.
const replaceScript = `set -eu
command -v flock >/dev/null || exit 14
test -f /target/run-docker.sh && test ! -L /target/run-docker.sh || exit 12
test ! -L /target/.tradis-proxy.lock || exit 12
exec 9>/target/.tradis-proxy.lock
flock -n 9 || exit 10
expected=$(cat /request/revision)
actual=$(sha256sum /target/run-docker.sh); actual=${actual%% *}
test "$actual" = "$expected" || exit 10
tmp=$(mktemp /target/.tradis-proxy.XXXXXX)
backup_tmp=''
trap 'rm -f "$tmp"; if test -n "$backup_tmp"; then rm -f "$backup_tmp"; fi' EXIT HUP INT TERM
cp -p /target/run-docker.sh "$tmp"
cat /request/script > "$tmp"
/bin/sh -n "$tmp" 2>/dev/null || exit 12
backup="/target/.run-docker.sh.tradis-$expected.bak"
if test -e "$backup" || test -L "$backup"; then
  test -f "$backup" && test ! -L "$backup" || exit 11
  previous=$(sha256sum "$backup"); previous=${previous%% *}
  test "$previous" = "$expected" || exit 11
else
  backup_tmp=$(mktemp /target/.tradis-backup.XXXXXX)
  cp -p /target/run-docker.sh "$backup_tmp"
  chmod 600 "$backup_tmp"
  mv "$backup_tmp" "$backup"
  backup_tmp=''
fi
actual=$(sha256sum /target/run-docker.sh); actual=${actual%% *}
test "$actual" = "$expected" || exit 10
mv -f "$tmp" /target/run-docker.sh
`

func (f *dockerFiles) Replace(ctx context.Context, filename, revision string, content []byte) error {
	if path.Base(filename) != "run-docker.sh" || len(revision) != 64 || len(content) > maxFileBytes {
		return ErrUnsupported
	}
	id, err := f.create(ctx, path.Dir(filename), true, []string{"-c", replaceScript})
	if err != nil {
		return err
	}
	defer f.remove(id)
	var body bytes.Buffer
	w := tar.NewWriter(&body)
	if err = w.WriteHeader(&tar.Header{Name: "request", Typeflag: tar.TypeDir, Mode: 0700}); err != nil {
		return err
	}
	for _, item := range []struct {
		name string
		data []byte
	}{{"revision", []byte(revision)}, {"script", content}} {
		if err = w.WriteHeader(&tar.Header{Name: "request/" + item.name, Typeflag: tar.TypeReg, Mode: 0600, Size: int64(len(item.data))}); err != nil {
			return err
		}
		if _, err = w.Write(item.data); err != nil {
			return err
		}
	}
	if err = w.Close(); err != nil {
		return err
	}
	if err = f.client.CopyToContainer(ctx, id, "/", &body, types.CopyToContainerOptions{}); err != nil {
		return fmt.Errorf("stage proxy file: %w", errors.Join(ErrUnavailable, ctx.Err()))
	}
	if err = f.client.ContainerStart(ctx, id, types.ContainerStartOptions{}); err != nil {
		return fmt.Errorf("start proxy helper: %w", errors.Join(ErrUnavailable, ctx.Err()))
	}
	result, failures := f.client.ContainerWait(ctx, id, container.WaitConditionNotRunning)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-failures:
		return fmt.Errorf("wait proxy helper: %w", errors.Join(ErrUnavailable, ctx.Err()))
	case r := <-result:
		switch r.StatusCode {
		case 0:
			return nil
		case 10:
			return ErrConflict
		case 12:
			return ErrUnsupported
		default:
			return fmt.Errorf("proxy helper exit %d: %w", r.StatusCode, ErrUnavailable)
		}
	}
}
