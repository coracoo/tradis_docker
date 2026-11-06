package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"dockerpanel/backend/pkg/docker"
	"dockerpanel/backend/pkg/logging"
	"dockerpanel/backend/pkg/settings"
	"github.com/docker/docker/api/types"
)

const resourceDisplayMaxBytes = 4 << 20
const resourceDisplayIdentityTimeout = 200 * time.Millisecond

type resourceDisplayIdentity struct{ Target, Daemon, Directory string }
type resourceDisplayIdentityKey struct{}
type resourceDisplayInfoClient interface {
	Info(context.Context) (types.Info, error)
}
type resourceDisplayEnvelope struct {
	Version    int             `json:"version"`
	Kind       string          `json:"kind"`
	Target     string          `json:"target"`
	Daemon     string          `json:"daemon"`
	CapturedAt time.Time       `json:"capturedAt"`
	Payload    json.RawMessage `json:"payload"`
}
type resourceDisplayWriter struct {
	sync.Mutex
	latest  uint64
	queueMu sync.Mutex
	queued  uint64
	pending *queuedResourceDisplaySnapshot
	running bool
}

type queuedResourceDisplaySnapshot struct {
	ctx      context.Context
	snapshot responseSnapshot
}

var resourceDisplaySequence atomic.Uint64
var resourceDisplayWriters = map[string]*resourceDisplayWriter{
	"compose": {}, "images": {}, "cleanup": {}, "inventory": {},
}

func resourceDisplayHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func currentResourceDisplayIdentity() resourceDisplayIdentity {
	dir, _ := filepath.Abs(settings.GetDataDir())
	project, _ := filepath.Abs(getProjectsBaseDir())
	// Store hashes only, including TLS/config inputs which may contain private paths.
	values := []string{dir, project, settings.GetHostProjectRoot()}
	for _, key := range []string{"DOCKER_HOST", "DOCKER_SOCK", "DOCKER_TLS_VERIFY", "DOCKER_CERT_PATH", "DOCKER_API_VERSION", "DOCKER_CONFIG"} {
		values = append(values, os.Getenv(key))
	}
	return resourceDisplayIdentity{Target: resourceDisplayHash(strings.Join(values, "\x00")), Directory: filepath.Join(dir, "cache", "resource-display")}
}

func resourceDisplayScanContext(ctx context.Context) context.Context {
	identity := currentResourceDisplayIdentity()
	return context.WithValue(ctx, resourceDisplayIdentityKey{}, &identity)
}

// Called once on the actual scanner client, before workers start. Identity failure
// merely disables persistence; it never changes the business scan result.
func bindResourceDisplayClient(ctx context.Context, cli resourceDisplayInfoClient) {
	identity, _ := ctx.Value(resourceDisplayIdentityKey{}).(*resourceDisplayIdentity)
	if identity == nil {
		return
	}
	probe, cancel := context.WithTimeout(ctx, resourceDisplayIdentityTimeout)
	defer cancel()
	info, err := cli.Info(probe)
	if err == nil && strings.TrimSpace(info.ID) != "" && currentResourceDisplayIdentity().Target == identity.Target {
		identity.Daemon = resourceDisplayHash(info.ID)
	}
}

func resourceDisplaySnapshot(ctx context.Context, data []byte, captured time.Time) responseSnapshot {
	snapshot := responseSnapshot{Data: data, CapturedAt: captured, sequence: resourceDisplaySequence.Add(1)}
	if identity, _ := ctx.Value(resourceDisplayIdentityKey{}).(*resourceDisplayIdentity); identity != nil && identity.Daemon != "" {
		copied := *identity
		snapshot.identity = &copied
	}
	return snapshot
}

func loadResourceDisplaySnapshot(ctx context.Context, kind string) (responseSnapshot, bool) {
	snapshot, ok := loadResourceDisplayFile(kind)
	if !ok {
		return responseSnapshot{}, false
	}
	identity := currentResourceDisplayIdentity()
	probe, cancel := context.WithTimeout(ctx, resourceDisplayIdentityTimeout)
	defer cancel()
	cli, err := docker.NewDockerClientWithContext(probe)
	if err != nil {
		return responseSnapshot{}, false
	}
	defer cli.Close()
	probe = context.WithValue(probe, resourceDisplayIdentityKey{}, &identity)
	bindResourceDisplayClient(probe, cli)
	if identity.Daemon == "" || identity.Daemon != snapshot.identity.Daemon || identity.Target != currentResourceDisplayIdentity().Target {
		return responseSnapshot{}, false
	}
	return snapshot, true
}

// Historical display is available while Docker is offline. The caller must mark
// identity unverified until the asynchronous producer verifies the actual daemon.
func loadResourceDisplayFile(kind string) (responseSnapshot, bool) {
	if resourceDisplayWriters[kind] == nil {
		return responseSnapshot{}, false
	}
	identity := currentResourceDisplayIdentity()
	path := filepath.Join(identity.Directory, kind+".json")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > resourceDisplayMaxBytes {
		return responseSnapshot{}, false
	}
	file, err := os.Open(path)
	if err != nil {
		return responseSnapshot{}, false
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, resourceDisplayMaxBytes+1))
	if err != nil || len(data) > resourceDisplayMaxBytes {
		return responseSnapshot{}, false
	}
	var envelope resourceDisplayEnvelope
	if json.Unmarshal(data, &envelope) != nil || envelope.Version != 1 || envelope.Kind != kind || envelope.Target != identity.Target || envelope.CapturedAt.IsZero() {
		return responseSnapshot{}, false
	}
	payload, err := resourceDisplayPayload(kind, envelope.Payload)
	if err != nil {
		return responseSnapshot{}, false
	}
	if envelope.Daemon == "" || identity.Target != currentResourceDisplayIdentity().Target {
		return responseSnapshot{}, false
	}
	identity.Daemon = envelope.Daemon
	return responseSnapshot{Data: payload, CapturedAt: envelope.CapturedAt, Mode: "stale", identity: &identity}, true
}

// Each kind has at most one writer and one latest pending value. Workers exist
// only while draining demand; slow storage never accumulates producer goroutines.
func queueResourceDisplaySnapshot(kind string, snapshot responseSnapshot) {
	writer := resourceDisplayWriters[kind]
	ctx := resourceReadContext()
	if writer == nil || snapshot.identity == nil || ctx.Err() != nil {
		return
	}
	writer.queueMu.Lock()
	defer writer.queueMu.Unlock()
	if snapshot.sequence <= writer.queued {
		return
	}
	writer.queued = snapshot.sequence
	writer.pending = &queuedResourceDisplaySnapshot{ctx: ctx, snapshot: snapshot}
	if writer.running {
		return
	}
	writer.running = true
	go func() {
		for {
			writer.queueMu.Lock()
			next := writer.pending
			writer.pending = nil
			if next == nil {
				writer.running = false
				writer.queueMu.Unlock()
				return
			}
			writer.queueMu.Unlock()
			saveResourceDisplaySnapshot(next.ctx, kind, next.snapshot)
		}
	}()
}

// A sequence is assigned on acceptance, so delayed old saves cannot win.
func saveResourceDisplaySnapshot(ctx context.Context, kind string, snapshot responseSnapshot) {
	writer := resourceDisplayWriters[kind]
	if writer == nil || snapshot.identity == nil || snapshot.identity.Daemon == "" || ctx.Err() != nil {
		return
	}
	payload, err := resourceDisplayPayload(kind, snapshot.Data)
	if err != nil {
		return
	}
	identity := snapshot.identity
	data, err := json.Marshal(resourceDisplayEnvelope{Version: 1, Kind: kind, Target: identity.Target, Daemon: identity.Daemon, CapturedAt: snapshot.CapturedAt, Payload: payload})
	if err != nil || len(data) > resourceDisplayMaxBytes {
		return
	}
	writer.Lock()
	defer writer.Unlock()
	if snapshot.sequence <= writer.latest || identity.Target != currentResourceDisplayIdentity().Target || ctx.Err() != nil {
		return
	}
	writer.latest = snapshot.sequence
	if err := os.MkdirAll(identity.Directory, 0700); err != nil {
		logging.Warn("resource inventory cache could not be saved", "kind", kind, "operation", "mkdir", "error", logging.RedactText(err.Error()))
		return
	}
	if err := os.Chmod(identity.Directory, 0700); err != nil {
		return
	}
	file, err := os.CreateTemp(identity.Directory, ".snapshot-")
	if err != nil {
		logging.Warn("resource inventory cache could not be saved", "kind", kind, "operation", "create", "error", logging.RedactText(err.Error()))
		return
	}
	defer os.Remove(file.Name())
	if _, err = file.Write(data); err != nil {
		file.Close()
		return
	}
	if err = file.Close(); err != nil {
		return
	}
	if err := os.Rename(file.Name(), filepath.Join(identity.Directory, kind+".json")); err != nil {
		logging.Warn("resource inventory cache could not be saved", "kind", kind, "operation", "rename", "error", logging.RedactText(err.Error()))
	}
}
