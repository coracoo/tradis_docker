package storagediscovery

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
	"time"

	"dockerpanel/backend/pkg/docker"
	"dockerpanel/backend/pkg/storageprobe"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/errdefs"
)

var ErrProbeBlocked = errors.New("storage_probe_cleanup_blocked")

const (
	probeNonceLabel     = "io.tradis.storage-probe.nonce"
	probeRunLabel       = "io.tradis.storage-probe.run"
	probeDaemonLabel    = "io.tradis.storage-probe.daemon"
	probeSliceTimeout   = 30 * time.Second
	probeCleanupTimeout = 10 * time.Second
	// Docker's classic and BuildKit exporters add this PATH even to scratch.
	// Permit this exact value, never caller/image-controlled extra variables.
	probeDefaultPathEnv = "PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
)

type ProbeRegistration struct {
	Nonce    string `json:"nonce"`
	DaemonID string `json:"daemonId"`
	RunID    string `json:"runId"`
}

// Runner accepts only the service's already-verified local daemon and registered
// source. Image is the operator's immutable TRADIS_STORAGE_PROBE_IMAGE image ID;
// it must never originate in an HTTP request. The service serializes Run/adopt.
type Runner struct {
	Client       *docker.Client
	Image        string
	DaemonID     string
	RunID        string
	UID          int
	GID          int
	Groups       []int
	BeforeCreate func(context.Context, ProbeRegistration) error
	AfterCreate  func(context.Context, string) error
	// Optional server-issued exact source for identity reads only. S0 never
	// supplies this. It cannot enable enumeration or a caller-selected source.
	IdentityOnlySource *Source
}

// Check performs metadata-only capability validation; it never pulls or creates.
func (r *Runner) Check(ctx context.Context) error {
	if r.Client == nil || r.Client.Client == nil || r.DaemonID == "" {
		return errors.New("probe_daemon_unavailable")
	}
	if !strings.HasPrefix(r.Client.DaemonHost(), "unix://") {
		return errors.New("probe_requires_local_linux_daemon")
	}
	if r.UID <= 0 || r.GID <= 0 || len(r.Groups) > 16 {
		return errors.New("probe_requires_nonroot_identity")
	}
	for _, g := range r.Groups {
		if g <= 0 {
			return errors.New("probe_requires_nonroot_identity")
		}
	}
	if !immutableProbeImage(r.Image) {
		return errors.New("probe_image_not_configured")
	}
	info, err := r.Client.Info(ctx)
	if err != nil {
		return errors.New("probe_daemon_unavailable")
	}
	if info.ID != r.DaemonID {
		return errors.New("probe_daemon_changed")
	}
	if info.OSType != "linux" || strings.Contains(strings.ToLower(info.OperatingSystem), "docker desktop") {
		return errors.New("probe_requires_local_linux_daemon")
	}
	for _, opt := range info.SecurityOptions {
		if strings.Contains(strings.ToLower(opt), "rootless") {
			return errors.New("probe_rootless_unsupported")
		}
	}
	if !apiSupportsNonRecursive(r.Client.ClientVersion()) {
		return errors.New("probe_nonrecursive_unsupported")
	}
	image, _, err := r.Client.ImageInspectWithRaw(ctx, r.Image)
	if err != nil {
		return errors.New("probe_image_unavailable")
	}
	if image.ID != r.Image || image.Os != "linux" || image.Config == nil {
		return errors.New("probe_image_not_trusted")
	}
	arch := info.Architecture
	switch arch {
	case "x86_64":
		arch = "amd64"
	case "aarch64":
		arch = "arm64"
	}
	if (arch != "amd64" && arch != "arm64") || image.Architecture != arch {
		return errors.New("probe_image_architecture_mismatch")
	}
	c := image.Config
	if c.Labels[storageprobe.ProtocolLabel] != storageprobe.Version || len(c.Entrypoint) != 1 || c.Entrypoint[0] != storageprobe.Entrypoint || len(c.Cmd) != 0 || len(c.Volumes) != 0 || len(c.OnBuild) != 0 || !safeProbeImageEnv(c.Env) || len(c.Shell) != 0 || c.Healthcheck != nil {
		return errors.New("probe_image_configuration_rejected")
	}
	return nil
}

func safeProbeImageEnv(env []string) bool {
	return len(env) == 0 || (len(env) == 1 && env[0] == probeDefaultPathEnv)
}

// These daemon response classes explicitly reject create. Transport failures,
// deadlines, server errors and successful responses missing an ID remain
// ambiguous and must preserve the registered nonce until exact reconciliation.
func definitiveProbeCreateRejection(err error) bool {
	return errdefs.IsInvalidParameter(err) || errdefs.IsNotFound(err) || errdefs.IsForbidden(err) || errdefs.IsUnauthorized(err)
}

func immutableProbeImage(id string) bool {
	if !strings.HasPrefix(id, "sha256:") || len(id) != 71 {
		return false
	}
	_, err := hex.DecodeString(id[7:])
	return err == nil
}

func apiSupportsNonRecursive(version string) bool {
	parts := strings.Split(version, ".")
	if len(parts) != 2 {
		return false
	}
	major, e1 := strconv.Atoi(parts[0])
	minor, e2 := strconv.Atoi(parts[1])
	return e1 == nil && e2 == nil && (major > 1 || (major == 1 && minor >= 40))
}

func (r *Runner) Run(ctx context.Context, req storageprobe.Request, source string) (result storageprobe.Result, runErr error) {
	ctx, cancel := context.WithTimeout(ctx, probeSliceTimeout)
	defer cancel()
	if err := req.Validate(); err != nil {
		return result, err
	}
	if err := r.Check(ctx); err != nil {
		return result, err
	}
	if r.BeforeCreate == nil || r.AfterCreate == nil || r.RunID == "" || len(r.RunID) > 128 {
		return result, errors.New("probe_journal_required")
	}
	if req.Operation == storageprobe.Topology {
		if source != "" {
			return result, errors.New("invalid_probe_source")
		}
	} else {
		if source != req.SourcePath || !path.IsAbs(source) || path.Clean(source) != source || source == "/" || strings.ContainsAny(source, "\x00\r\n") {
			return result, errors.New("invalid_probe_source")
		}
		info, err := r.Client.Info(ctx)
		if err != nil || info.ID != r.DaemonID {
			return result, errors.New("probe_daemon_changed")
		}
		if info.DockerRootDir == "" {
			return result, errors.New("probe_source_contains_docker_root")
		}
		if err := ValidateProbeSourcePath(source, info.DockerRootDir); err != nil {
			return result, err
		}
		if !r.sourceFilesystemAllowed(req) {
			return result, errors.New("probe_filesystem_metadata_only")
		}
	}
	requestBytes, err := json.Marshal(req)
	if err != nil || len(requestBytes) > storageprobe.MaxRequestBytes {
		return result, errors.New("probe_request_limit")
	}
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		return result, errors.New("probe_nonce_unavailable")
	}
	registration := ProbeRegistration{Nonce: hex.EncodeToString(nonce), DaemonID: r.DaemonID, RunID: r.RunID}
	if err := r.BeforeCreate(ctx, registration); err != nil {
		return result, err
	}
	containerID := ""
	createRejected := false
	// Even an unsuccessful create can have reached the daemon. A fresh bounded
	// cleanup scope reconciles the exact persisted nonce before another is allowed.
	defer func() {
		if createRejected {
			return
		}
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), probeCleanupTimeout)
		defer cleanupCancel()
		if err := r.Cleanup(cleanupCtx, registration, containerID); err != nil {
			runErr = ErrProbeBlocked
			result = storageprobe.Result{}
		}
	}()
	config, host := r.containerConfig(req, source, registration)
	created, err := r.Client.ContainerCreate(ctx, config, host, nil, nil, "")
	if err != nil {
		createRejected = definitiveProbeCreateRejection(err)
		return result, errors.New("probe_create_failed")
	}
	containerID = created.ID
	if containerID == "" {
		return result, errors.New("probe_create_missing_identity")
	}
	if err := r.AfterCreate(ctx, containerID); err != nil {
		return result, err
	}
	actual, err := r.Client.ContainerInspect(ctx, containerID)
	if err != nil || !safeCreatedProbe(actual, config, host, registration) {
		return result, errors.New("probe_container_configuration_rejected")
	}
	attached, err := r.Client.ContainerAttach(ctx, containerID, types.ContainerAttachOptions{Stream: true, Stdin: true, Stdout: true, Stderr: true})
	if err != nil {
		return result, errors.New("probe_attach_failed")
	}
	defer attached.Close()
	stopClose := context.AfterFunc(ctx, attached.Close)
	defer stopClose()
	if deadline, ok := ctx.Deadline(); ok {
		if err := attached.Conn.SetDeadline(deadline); err != nil {
			return result, errors.New("probe_attach_deadline_failed")
		}
	}
	if err := r.Client.ContainerStart(ctx, containerID, types.ContainerStartOptions{}); err != nil {
		return result, errors.New("probe_start_failed")
	}
	if _, err := io.Copy(attached.Conn, bytes.NewReader(append(requestBytes, '\n'))); err != nil {
		return result, errors.New("probe_request_failed")
	}
	if err := attached.CloseWrite(); err != nil {
		return result, errors.New("probe_request_failed")
	}
	output, err := readProbeOutput(attached.Reader)
	if err != nil {
		return result, err
	}
	if err := r.waitForExit(ctx, containerID, registration); err != nil {
		return result, err
	}
	result, err = storageprobe.DecodeResult(bytes.NewReader(output))
	if err != nil {
		return result, err
	}
	if result.Operation != req.Operation || result.SourceID != req.SourceID {
		return storageprobe.Result{}, errors.New("probe_result_identity_mismatch")
	}
	return result, nil
}

func (r *Runner) sourceFilesystemAllowed(req storageprobe.Request) bool {
	if LocalProbeFileSystem(req.ExpectedMount.FSType) {
		return true
	}
	source := r.IdentityOnlySource
	return source != nil && req.Operation == storageprobe.PathIdentity && req.SourceID == source.ID && req.SourcePath == source.Path && req.ExpectedMount == source.ExpectedMount
}

func LocalProbeFileSystem(fs string) bool {
	switch fs {
	case "ext2", "ext3", "ext4", "btrfs", "xfs", "zfs", "vfat", "exfat", "ntfs3":
		return true
	}
	return false
}

// Lexical early rejection, never proof of access. The Runner still checks the
// live Docker root and kernel mount identity before opening an exact source.
func ValidateProbeSourcePath(source, dockerRoot string) error {
	if !path.IsAbs(source) || path.Clean(source) != source || source == "/" || len(source) > 4096 || strings.ContainsAny(source, "\x00\r\n") {
		return errors.New("invalid_probe_source")
	}
	if dockerRoot != "" && (source == dockerRoot || strings.HasPrefix(source, dockerRoot+"/") || strings.HasPrefix(dockerRoot, source+"/")) {
		return errors.New("probe_source_contains_docker_root")
	}
	for _, root := range []string{"/proc", "/sys", "/dev", "/run", "/boot", "/etc", "/root"} {
		if source == root || strings.HasPrefix(source, root+"/") {
			return errors.New("probe_source_excluded")
		}
	}
	return nil
}

func (r *Runner) waitForExit(ctx context.Context, id string, reg ProbeRegistration) error {
	for {
		current, err := r.Client.ContainerInspect(ctx, id)
		if err != nil || current.ContainerJSONBase == nil || current.State == nil || !matchesProbe(current, reg) {
			return errors.New("probe_wait_failed")
		}
		if !current.State.Running {
			if current.State.ExitCode != 0 || current.State.OOMKilled || current.State.Error != "" {
				return errors.New("probe_exit_failed")
			}
			return nil
		}
		timer := time.NewTimer(50 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return errors.New("probe_timeout")
		case <-timer.C:
		}
	}
}

func (r *Runner) containerConfig(req storageprobe.Request, source string, registration ProbeRegistration) (*container.Config, *container.HostConfig) {
	labels := probeLabels(registration)
	config := &container.Config{Image: r.Image, Entrypoint: []string{storageprobe.Entrypoint}, Cmd: []string{}, Env: []string{probeDefaultPathEnv}, User: fmt.Sprintf("%d:%d", r.UID, r.GID), WorkingDir: "/", Labels: labels, NetworkDisabled: true, AttachStdin: true, AttachStdout: true, AttachStderr: true, OpenStdin: true, StdinOnce: true, Healthcheck: &container.HealthConfig{Test: []string{"NONE"}}}
	pids := int64(32)
	init := false
	host := &container.HostConfig{ReadonlyRootfs: true, NetworkMode: "none", IpcMode: "none", CapDrop: []string{"ALL"}, SecurityOpt: []string{"no-new-privileges=true"}, LogConfig: container.LogConfig{Type: "none"}, RestartPolicy: container.RestartPolicy{Name: "no"}, Init: &init, Resources: container.Resources{Memory: 64 << 20, MemorySwap: 64 << 20, NanoCPUs: 250000000, PidsLimit: &pids}, Mounts: []mount.Mount{{Type: mount.TypeBind, Source: "/proc/1/mountinfo", Target: "/metadata/mountinfo", ReadOnly: true, BindOptions: &mount.BindOptions{Propagation: mount.PropagationRPrivate, NonRecursive: true, CreateMountpoint: false}}}}
	for _, g := range r.Groups {
		host.GroupAdd = append(host.GroupAdd, strconv.Itoa(g))
	}
	if req.Operation != storageprobe.Topology {
		host.Mounts = append(host.Mounts, mount.Mount{Type: mount.TypeBind, Source: source, Target: "/source", ReadOnly: true, BindOptions: &mount.BindOptions{Propagation: mount.PropagationRPrivate, NonRecursive: true, CreateMountpoint: false}})
	}
	return config, host
}

func probeLabels(reg ProbeRegistration) map[string]string {
	return map[string]string{storageprobe.ProtocolLabel: storageprobe.Version, probeNonceLabel: reg.Nonce, probeRunLabel: reg.RunID, probeDaemonLabel: reg.DaemonID}
}

func matchesProbe(c types.ContainerJSON, reg ProbeRegistration) bool {
	if c.Config == nil {
		return false
	}
	for k, v := range probeLabels(reg) {
		if c.Config.Labels[k] != v {
			return false
		}
	}
	return true
}

func safeCreatedProbe(c types.ContainerJSON, want *container.Config, wantHost *container.HostConfig, reg ProbeRegistration) bool {
	if c.ContainerJSONBase == nil || c.Config == nil || c.HostConfig == nil || !matchesProbe(c, reg) {
		return false
	}
	h := c.HostConfig
	if c.Image != want.Image || c.Config.User != want.User || len(c.Config.Entrypoint) != 1 || c.Config.Entrypoint[0] != storageprobe.Entrypoint || len(c.Config.Cmd) != 0 || len(c.Config.Volumes) != 0 || len(c.Config.Env) != 1 || c.Config.Env[0] != probeDefaultPathEnv || !c.Config.NetworkDisabled || c.Config.Tty {
		return false
	}
	if !h.ReadonlyRootfs || h.Privileged || h.NetworkMode != "none" || h.PidMode != "" || h.IpcMode != "none" || len(h.CapAdd) != 0 || len(h.CapDrop) != 1 || h.CapDrop[0] != "ALL" || len(h.Devices) != 0 || len(h.DeviceRequests) != 0 || len(h.Binds) != 0 || len(h.VolumesFrom) != 0 || len(h.Tmpfs) != 0 || h.LogConfig.Type != "none" || h.AutoRemove {
		return false
	}
	if h.UsernsMode != "" || h.UTSMode != "" || len(h.DeviceCgroupRules) != 0 || len(h.PortBindings) != 0 || h.PublishAllPorts || h.RestartPolicy.Name != "no" || h.Init == nil || *h.Init || h.Memory != wantHost.Memory || h.MemorySwap != wantHost.MemorySwap || h.NanoCPUs != wantHost.NanoCPUs || h.PidsLimit == nil || *h.PidsLimit != 32 || len(h.GroupAdd) != len(wantHost.GroupAdd) {
		return false
	}
	for i, g := range wantHost.GroupAdd {
		if h.GroupAdd[i] != g {
			return false
		}
	}
	if len(h.SecurityOpt) != 1 || (h.SecurityOpt[0] != "no-new-privileges=true" && h.SecurityOpt[0] != "no-new-privileges:true" && h.SecurityOpt[0] != "no-new-privileges") {
		return false
	}
	if len(h.Mounts) != len(wantHost.Mounts) || len(c.Mounts) != len(wantHost.Mounts) {
		return false
	}
	for i, w := range wantHost.Mounts {
		got := h.Mounts[i]
		if got.Type != mount.TypeBind || got.Source != w.Source || got.Target != w.Target || !got.ReadOnly || got.BindOptions == nil || !got.BindOptions.NonRecursive || got.BindOptions.CreateMountpoint || got.BindOptions.Propagation != mount.PropagationRPrivate {
			return false
		}
		found := false
		for _, m := range c.Mounts {
			if m.Destination == w.Target && m.Source == w.Source && m.Type == mount.TypeBind && !m.RW && m.Propagation == mount.PropagationRPrivate {
				found = true
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// Cleanup touches only the one container proved by daemon, exact persisted
// nonce/run/protocol labels and (when known) ID. Ambiguity fails closed.
func (r *Runner) Cleanup(ctx context.Context, reg ProbeRegistration, containerID string) error {
	if r.Client == nil || reg.Nonce == "" || reg.RunID == "" || reg.DaemonID == "" || reg.DaemonID != r.DaemonID {
		return ErrProbeBlocked
	}
	info, err := r.Client.Info(ctx)
	if err != nil || info.ID != reg.DaemonID {
		return ErrProbeBlocked
	}
	filter := filters.NewArgs()
	for k, v := range probeLabels(reg) {
		filter.Add("label", k+"="+v)
	}
	list, err := r.Client.ContainerList(ctx, types.ContainerListOptions{All: true, Filters: filter})
	if err != nil || len(list) > 1 {
		return ErrProbeBlocked
	}
	if len(list) == 0 {
		if containerID == "" {
			// A lost create response is not proof that creation failed. The
			// daemon may still publish the container after this empty list;
			// preserve the nonce journal until an exact instance is reconciled.
			return ErrProbeBlocked
		}
		_, err := r.Client.ContainerInspect(ctx, containerID)
		if errdefs.IsNotFound(err) {
			return nil
		}
		return ErrProbeBlocked
	}
	if containerID != "" && list[0].ID != containerID {
		return ErrProbeBlocked
	}
	containerID = list[0].ID
	actual, err := r.Client.ContainerInspect(ctx, containerID)
	if err != nil || actual.ContainerJSONBase == nil || !matchesProbe(actual, reg) {
		return ErrProbeBlocked
	}
	if actual.State != nil && actual.State.Running {
		seconds := 1
		stopCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		_ = r.Client.ContainerStop(stopCtx, containerID, container.StopOptions{Timeout: &seconds})
		cancel()
	}
	// A lost DELETE response can follow a completed removal. Never repeat the
	// mutation; reconcile only this owned ID on the same daemon with a fresh,
	// bounded read budget, even when the removal exhausted its request deadline.
	_ = r.Client.ContainerRemove(ctx, containerID, types.ContainerRemoveOptions{Force: true, RemoveVolumes: false})
	verifyCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	info, err = r.Client.Info(verifyCtx)
	if err != nil || info.ID != reg.DaemonID {
		return ErrProbeBlocked
	}
	_, err = r.Client.ContainerInspect(verifyCtx, containerID)
	if !errdefs.IsNotFound(err) {
		return ErrProbeBlocked
	}
	return nil
}

// Docker's stdcopy framing is decoded with an explicit per-frame bound. The
// generic stdcopy decoder can allocate the advertised frame size before reading
// its body, so a total reader limit alone would not bound its allocation.
func readProbeOutput(reader io.Reader) ([]byte, error) {
	var out bytes.Buffer
	var header [8]byte
	total := 0
	for {
		_, err := io.ReadFull(reader, header[:])
		if err == io.EOF {
			return out.Bytes(), nil
		}
		if err != nil {
			return nil, errors.New("probe_output_truncated")
		}
		if (header[0] != 1 && header[0] != 2) || header[1] != 0 || header[2] != 0 || header[3] != 0 {
			return nil, errors.New("probe_output_framing")
		}
		n := int(binary.BigEndian.Uint32(header[4:]))
		total += n + 8
		if n > 64<<10 || total > storageprobe.MaxResultBytes+(64<<10) || out.Len()+n > storageprobe.MaxResultBytes {
			return nil, errors.New("probe_output_limit")
		}
		var dst io.Writer = io.Discard
		if header[0] == 1 {
			dst = &out
		}
		if _, err := io.CopyN(dst, reader, int64(n)); err != nil {
			return nil, errors.New("probe_output_truncated")
		}
	}
}
