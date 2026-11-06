package storagediscovery

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"dockerpanel/backend/pkg/database"
	"dockerpanel/backend/pkg/docker"
	"dockerpanel/backend/pkg/storageprobe"
)

var ErrBusy = errors.New("storage discovery is busy")
var ErrStale = errors.New("storage observation is stale")

type sourceProgress struct {
	Source Source                  `json:"source"`
	Queue  []storageprobe.WorkItem `json:"queue"`
	Stalls int                     `json:"stalls"`
}

type scanCheckpoint struct {
	Version            int              `json:"version"`
	Snapshot           Snapshot         `json:"snapshot"`
	Work               []sourceProgress `json:"work"`
	Initialized        bool             `json:"initialized"`
	LastSnapshotID     string           `json:"lastSnapshotId"`
	TopologyExclusions []string         `json:"topologyExclusions"`
	PolicyHash         string           `json:"policyHash"`
	Partial            bool             `json:"partial"`
}

// Service owns a single local probe at a time. Persistent run state is the
// recovery authority; generic task rows carry only non-sensitive progress.
type Service struct {
	ctx     context.Context
	hints   func() (Hints, error)
	mu      sync.Mutex
	busy    bool
	cancel  context.CancelFunc
	runID   string
	closing bool
	wg      sync.WaitGroup
}

func NewService(ctx context.Context, hints func() (Hints, error)) *Service {
	return &Service{ctx: ctx, hints: hints}
}

func (s *Service) Start(ctx context.Context) (database.StorageDiscoveryRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing || s.ctx.Err() != nil {
		return database.StorageDiscoveryRun{}, ErrBusy
	}
	if s.busy {
		r, err := database.GetStorageDiscoveryRun(ctx, s.runID)
		if err == nil && (r.State == "running" || r.State == "queued") {
			return r, nil
		}
		return database.StorageDiscoveryRun{}, ErrBusy
	}
	r := database.StorageDiscoveryRun{ID: newID(), State: "queued", PayloadJSON: `{"version":1}`, ProbeJSON: "{}"}
	if err := database.CreateStorageDiscoveryRun(ctx, &r); err != nil {
		return r, err
	}
	s.launchLocked(r.ID)
	return r, nil
}

func (s *Service) launchLocked(id string) {
	ctx, cancel := context.WithCancel(s.ctx)
	s.busy = true
	s.runID = id
	s.cancel = cancel
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer cancel()
		defer func() { s.mu.Lock(); s.busy = false; s.runID = ""; s.cancel = nil; s.mu.Unlock() }()
		s.execute(ctx, id)
	}()
}

func (s *Service) Control(ctx context.Context, id, action string) (database.StorageDiscoveryRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return database.StorageDiscoveryRun{}, ErrBusy
	}
	r, err := database.GetStorageDiscoveryRun(ctx, id)
	if err != nil {
		return r, err
	}
	switch action {
	case "resume":
		if s.busy {
			return r, ErrBusy
		}
		if other, checkErr := database.HasOtherStorageDiscoveryWork(ctx, id); checkErr != nil {
			return r, checkErr
		} else if other {
			return r, ErrProbeBlocked
		}
		if r.State != "paused" && r.State != "partial" && r.State != "blocked" {
			return r, ErrStale
		}
		if r.Reason != "cancel_pending_cleanup" {
			r.State = "queued"
			r.Reason = ""
		}
		if err = database.UpdateStorageDiscoveryRun(ctx, &r); err != nil {
			return r, err
		}
		s.launchLocked(id)
	case "pause", "cancel":
		if r.State == "completed" || r.State == "failed" || r.State == "cancelled" {
			return r, nil
		}
		if action == "pause" {
			r.State = "paused"
		} else {
			r.State = "cancelled"
		}
		r.Reason = ""
		if action == "cancel" && (r.ProbeJSON != "{}" || r.ContainerID != "") {
			r.Reason = "cancel_pending_cleanup"
		}
		if err = database.UpdateStorageDiscoveryRun(ctx, &r); err != nil {
			return r, err
		}
		if s.busy && s.runID == id && s.cancel != nil {
			s.cancel()
		} else if !s.busy && (r.ProbeJSON != "{}" || r.ContainerID != "") {
			s.launchLocked(id)
		}
	default:
		return r, ErrStale
	}
	return r, nil
}

// Recover is called once from the backend lifecycle. It only resumes previously
// enabled work; an installation without a persisted run performs no Docker I/O.
func (s *Service) Recover() {
	ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
	defer cancel()
	r, err := database.LatestStorageDiscoveryRun(ctx)
	if err != nil {
		return
	}
	if r.State != "queued" && r.State != "running" && r.ProbeJSON == "{}" && r.ContainerID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.busy {
		s.launchLocked(r.ID)
	}
}

func (s *Service) RunLifecycle(ctx context.Context) error {
	s.Recover()
	<-ctx.Done()
	s.mu.Lock()
	s.closing = true
	if s.cancel != nil {
		s.cancel()
	}
	s.mu.Unlock()
	s.wg.Wait()
	return nil
}

func (s *Service) mutate(id string, fn func(*database.StorageDiscoveryRun)) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(s.ctx), 5*time.Second)
	defer cancel()
	for attempts := 0; attempts < 4; attempts++ {
		r, err := database.GetStorageDiscoveryRun(ctx, id)
		if err != nil {
			return err
		}
		fn(&r)
		if err = database.UpdateStorageDiscoveryRun(ctx, &r); !errors.Is(err, database.ErrStorageDiscoveryConflict) {
			return err
		}
	}
	return database.ErrStorageDiscoveryConflict
}

func (s *Service) finish(id, state, reason string) {
	_ = s.mutate(id, func(r *database.StorageDiscoveryRun) {
		if state == "blocked" && (r.State == "cancelled" || r.Reason == "cancel_pending_cleanup") {
			r.State = "blocked"
			r.Reason = "cancel_pending_cleanup"
			return
		}
		if state != "blocked" && (r.State == "paused" || r.State == "cancelled") {
			return
		}
		r.State = state
		r.Reason = reason
	})
	// No paths, file names or probe output in generic tasks/logs.
	_ = database.UpsertTask(id, "storage_discovery", state)
}

func ProbeIdentity() (int, int) {
	parse := func(key string) int {
		raw := strings.TrimSpace(os.Getenv(key))
		if raw == "" {
			return 1000
		}
		v, err := strconv.Atoi(raw)
		if err != nil || v <= 0 {
			return 0 // Invalid explicit identities must fail Runner.Check.
		}
		return v
	}
	return parse("TRADIS_STORAGE_PROBE_UID"), parse("TRADIS_STORAGE_PROBE_GID")
}

func (s *Service) runner(cli *docker.Client, id, daemon string) *Runner {
	uid, gid := ProbeIdentity()
	return &Runner{Client: cli, Image: strings.TrimSpace(os.Getenv("TRADIS_STORAGE_PROBE_IMAGE")), DaemonID: daemon, RunID: id, UID: uid, GID: gid,
		BeforeCreate: func(ctx context.Context, reg ProbeRegistration) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			raw, err := json.Marshal(reg)
			if err != nil {
				return err
			}
			return s.mutate(id, func(r *database.StorageDiscoveryRun) { r.ProbeJSON = string(raw); r.ContainerID = "" })
		},
		AfterCreate: func(_ context.Context, container string) error {
			return s.mutate(id, func(r *database.StorageDiscoveryRun) { r.ContainerID = container })
		},
	}
}

func (s *Service) runProbe(ctx context.Context, r *Runner, req storageprobe.Request, source string) (storageprobe.Result, error) {
	result, err := r.Run(ctx, req, source)
	if !errors.Is(err, ErrProbeBlocked) {
		if clearErr := s.mutate(r.RunID, func(record *database.StorageDiscoveryRun) { record.ProbeJSON = "{}"; record.ContainerID = "" }); clearErr != nil {
			return result, ErrProbeBlocked
		}
	}
	return result, err
}

func (s *Service) recoverProbe(ctx context.Context, runner *Runner, run database.StorageDiscoveryRun) error {
	if run.ProbeJSON == "{}" && run.ContainerID == "" {
		return nil
	}
	var registration ProbeRegistration
	if json.Unmarshal([]byte(run.ProbeJSON), &registration) != nil || registration.DaemonID != runner.DaemonID || registration.RunID != run.ID {
		return ErrProbeBlocked
	}
	if err := runner.Cleanup(ctx, registration, run.ContainerID); err != nil {
		return ErrProbeBlocked
	}
	return s.mutate(run.ID, func(r *database.StorageDiscoveryRun) { r.ProbeJSON = "{}"; r.ContainerID = "" })
}

func (s *Service) checkpoint(id string, cp *scanCheckpoint) error {
	raw, err := json.Marshal(cp)
	if err != nil {
		return err
	}
	return s.mutate(id, func(r *database.StorageDiscoveryRun) {
		r.PayloadJSON = string(raw)
		r.DaemonID = cp.Snapshot.DaemonIdentity
	})
}

func (s *Service) publish(ctx context.Context, id string, cp *scanCheckpoint) error {
	copy := cp.Snapshot
	copy.ID = newID()
	copy.Candidates = append([]Candidate{}, cp.Snapshot.Candidates...)
	for i := range copy.Candidates {
		copy.Candidates[i].ID = evidenceID(copy.ID, copy.Candidates[i].HostPath)
	}
	raw, err := json.Marshal(copy)
	if err != nil {
		return err
	}
	if err = database.SaveStorageDiscoveryDocument(ctx, "snapshot", database.StorageDiscoveryDocument{ID: copy.ID, RunID: id, DaemonID: copy.DaemonIdentity, PayloadJSON: string(raw)}); err != nil {
		return err
	}
	cp.LastSnapshotID = copy.ID
	return s.checkpoint(id, cp)
}

func (s *Service) execute(ctx context.Context, id string) {
	run, err := database.GetStorageDiscoveryRun(ctx, id)
	if err != nil {
		return
	}
	var cp scanCheckpoint
	if json.Unmarshal([]byte(run.PayloadJSON), &cp) != nil || cp.Version != SchemaVersion {
		s.finish(id, "failed", "scan_state_invalid")
		return
	}
	cli, err := docker.NewDockerClientWithContext(ctx)
	if err != nil {
		s.finish(id, "failed", "docker_unavailable")
		return
	}
	defer cli.Close()
	info, err := cli.Info(ctx)
	if err != nil || info.ID == "" {
		s.finish(id, "failed", "docker_identity_unavailable")
		return
	}
	if run.DaemonID != "" && run.DaemonID != info.ID {
		state := "failed"
		if run.ProbeJSON != "{}" || run.ContainerID != "" {
			state = "blocked"
		}
		s.finish(id, state, "daemon_changed")
		return
	}
	if err = s.mutate(id, func(r *database.StorageDiscoveryRun) { r.DaemonID = info.ID }); err != nil {
		return
	}
	probe := s.runner(cli, id, info.ID)
	if err = s.recoverProbe(ctx, probe, run); err != nil {
		s.finish(id, "blocked", "probe_cleanup_required")
		return
	}
	if run.State == "cancelled" || run.Reason == "cancel_pending_cleanup" {
		_ = s.mutate(id, func(r *database.StorageDiscoveryRun) { r.State = "cancelled"; r.Reason = "" })
		return
	}
	if run.State == "paused" {
		return
	}
	if err = s.mutate(id, func(r *database.StorageDiscoveryRun) {
		if r.State == "queued" || r.State == "running" {
			r.State = "running"
			r.Reason = ""
		}
	}); err != nil {
		return
	}
	_ = database.UpsertTask(id, "storage_discovery", "running")
	hints, err := s.hints()
	if err != nil {
		s.finish(id, "failed", "settings_unavailable")
		return
	}
	hintsRaw, _ := json.Marshal(hints)
	policyDigest := sha256.Sum256(hintsRaw)
	policyHash := hex.EncodeToString(policyDigest[:])
	if cp.PolicyHash != "" && cp.PolicyHash != policyHash {
		s.finish(id, "partial", "discovery_policy_changed")
		return
	}
	cp.PolicyHash = policyHash
	if !cp.Initialized {
		cp.Snapshot, err = Collect(ctx, cli, hints)
		if err != nil {
			s.finish(id, "failed", "collection_unavailable")
			return
		}
		cp.Snapshot.State = "running"
		// Publish usable passive observations before attempting any helper.
		if err = s.publish(ctx, id, &cp); err != nil {
			s.finish(id, "partial", "metadata_budget")
			return
		}
		if !cp.Snapshot.EnhancedEligible {
			s.finish(id, "partial", "host_view_unverified")
			return
		}
		if err = probe.Check(ctx); err != nil {
			s.finish(id, "partial", "probe_unavailable")
			return
		}
		topology, probeErr := s.runProbe(ctx, probe, storageprobe.Request{Version: "1", Operation: "topology"}, "")
		if probeErr != nil {
			s.probeFailure(id, probeErr)
			return
		}
		if topology.State == "rejected" {
			s.finish(id, "partial", "topology_unavailable")
			return
		}
		ApplyTopology(&cp.Snapshot, topology.Mounts, hints)
		cp.TopologyExclusions = topologyExclusions(cp.Snapshot.DockerRootDir)
		for _, source := range cp.Snapshot.Sources {
			cp.Work = append(cp.Work, sourceProgress{Source: source, Queue: []storageprobe.WorkItem{{Path: "."}}})
		}
		cp.Initialized = true
		if err = s.publish(ctx, id, &cp); err != nil {
			s.finish(id, "partial", "metadata_budget")
			return
		}
	}
	for len(cp.Work) > 0 {
		if ctx.Err() != nil {
			return
		}
		current, readErr := database.GetStorageDiscoveryRun(ctx, id)
		if readErr != nil {
			return
		}
		if current.State != "running" {
			return
		}
		work := &cp.Work[0]
		req := sourceRequest(cp.Snapshot, work.Source, cp.TopologyExclusions)
		req.Operation = "directory-metadata"
		req.Queue = work.Queue
		sliceCtx, cancel := context.WithTimeout(ctx, 35*time.Second)
		result, probeErr := s.runProbe(sliceCtx, probe, req, work.Source.Path)
		cancel()
		if probeErr != nil {
			if errors.Is(probeErr, ErrProbeBlocked) || ctx.Err() != nil {
				s.probeFailure(id, probeErr)
				return
			}
			cp.Partial = true
			cp.Snapshot.Coverage = append(cp.Snapshot.Coverage, Issue{Code: "source_unavailable", State: "partial", Message: "此存储范围未能读取，继续其他已核验范围", Path: work.Source.Path})
			cp.Work = cp.Work[1:]
			if err = s.publish(ctx, id, &cp); err != nil {
				s.finish(id, "partial", "metadata_budget")
				return
			}
			continue
		}
		if result.State == "rejected" {
			s.finish(id, "partial", "storage_boundary_changed")
			return
		}
		before, _ := json.Marshal(work.Queue)
		work.Queue = result.Queue
		for _, directory := range result.Directories {
			AddDirectory(&cp.Snapshot, work.Source, directory)
		}
		for _, directory := range result.Directories {
			retrying := false
			if directory.Reason == "entry_budget" {
				for _, pending := range result.Queue {
					if pending.Path == directory.Path {
						retrying = true
						break
					}
				}
			}
			if !directory.Complete && !retrying {
				cp.Partial = true
			}
		}
		after, _ := json.Marshal(work.Queue)
		if string(before) == string(after) {
			work.Stalls++
		} else {
			work.Stalls = 0
		}
		if work.Stalls >= 3 {
			s.finish(id, "partial", "directory_budget")
			_ = s.publish(ctx, id, &cp)
			return
		}
		if len(work.Queue) == 0 {
			cp.Work = cp.Work[1:]
		}
		if result.State == "partial" && len(result.Queue) == 0 {
			cp.Partial = true
			cp.Snapshot.Coverage = append(cp.Snapshot.Coverage, Issue{Code: "probe_partial", State: "partial", Message: "部分目录未能完整读取", Path: work.Source.Path})
		}
		if err = s.publish(ctx, id, &cp); err != nil {
			s.finish(id, "partial", "metadata_budget")
			return
		}
		timer := time.NewTimer(2 * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
	cp.Snapshot.State = "completed"
	if cp.Partial {
		cp.Snapshot.State = "partial"
	}
	if len(cp.Snapshot.Sources) == 0 {
		cp.Snapshot.State = "partial"
		cp.Snapshot.Coverage = append(cp.Snapshot.Coverage, Issue{Code: "no_readable_scopes", State: "partial", Message: "未找到可安全读取的数据存储范围"})
	}
	if err = s.publish(ctx, id, &cp); err != nil {
		s.finish(id, "partial", "metadata_budget")
		return
	}
	s.finish(id, cp.Snapshot.State, "")
}

func sourceRequest(snapshot Snapshot, source Source, exclusions []string) storageprobe.Request {
	return storageprobe.Request{Version: "1", SourceID: source.ID, SourcePath: source.Path, ExpectedMount: source.ExpectedMount, Exclude: source.Exclude, TopologyExclusions: exclusions, TopologyHash: storageprobe.ComputeTopologyHash(snapshot.Topology, source.Path, exclusions)}
}

func (s *Service) probeFailure(id string, err error) {
	if errors.Is(err, ErrProbeBlocked) {
		s.finish(id, "blocked", "probe_cleanup_required")
		return
	}
	if errors.Is(err, context.Canceled) {
		return
	}
	s.finish(id, "partial", "probe_read_unavailable")
}

func SnapshotForRun(ctx context.Context, run database.StorageDiscoveryRun) (*Snapshot, error) {
	var cp scanCheckpoint
	if json.Unmarshal([]byte(run.PayloadJSON), &cp) != nil {
		return nil, ErrStale
	}
	if cp.LastSnapshotID == "" {
		return nil, nil
	}
	doc, err := database.GetStorageDiscoveryDocument(ctx, "snapshot", cp.LastSnapshotID)
	if err != nil {
		return nil, err
	}
	var snapshot Snapshot
	if err = json.Unmarshal([]byte(doc.PayloadJSON), &snapshot); err != nil {
		return nil, err
	}
	return &snapshot, nil
}

func (s *Service) Capabilities(ctx context.Context) map[string]any {
	uid, gid := ProbeIdentity()
	result := map[string]any{"probeAvailable": false, "reason": "probe_unavailable", "uid": uid, "gid": gid}
	cli, err := docker.NewDockerClientWithContext(ctx)
	if err != nil {
		return result
	}
	defer cli.Close()
	info, err := cli.Info(ctx)
	if err != nil {
		return result
	}
	result["daemonIdentity"] = info.ID
	if strings.TrimSpace(os.Getenv("TRADIS_STORAGE_PROBE_IMAGE")) == "" {
		result["reason"] = "probe_not_configured"
		return result
	}
	probe := s.runner(cli, "status", info.ID)
	if err = probe.Check(ctx); err == nil {
		result["probeAvailable"] = true
		result["reason"] = ""
	}
	return result
}

// Validate serializes adoption with scans and journals even validation helpers.
// A plan is only a snapshot reference; every selected directory is re-observed.
func (s *Service) Validate(ctx context.Context, runID string, snapshot Snapshot, candidates []Candidate) error {
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(s.ctx, cancel)
	defer stop()
	defer cancel()
	s.mu.Lock()
	if s.busy || s.closing {
		s.mu.Unlock()
		return ErrBusy
	}
	s.busy = true
	s.runID = runID
	s.wg.Add(1)
	s.mu.Unlock()
	defer func() { s.mu.Lock(); s.busy = false; s.runID = ""; s.mu.Unlock(); s.wg.Done() }()
	run, err := database.GetStorageDiscoveryRun(ctx, runID)
	if err != nil {
		return err
	}
	if other, checkErr := database.HasOtherStorageDiscoveryWork(ctx, runID); checkErr != nil {
		return checkErr
	} else if other {
		return ErrBusy
	}
	if run.ProbeJSON != "{}" || run.ContainerID != "" {
		return ErrProbeBlocked
	}
	if run.State == "queued" || run.State == "running" || run.State == "blocked" {
		return ErrBusy
	}
	if snapshot.SchemaVersion != SchemaVersion || snapshot.EnvironmentID != "local" || time.Since(snapshot.ObservedAt) > 24*time.Hour {
		return ErrStale
	}
	cli, err := docker.NewDockerClientWithContext(ctx)
	if err != nil {
		return err
	}
	defer cli.Close()
	hints, err := s.hints()
	if err != nil {
		return err
	}
	live, err := Collect(ctx, cli, hints)
	if err != nil {
		return err
	}
	if !live.EnhancedEligible || live.DaemonIdentity != snapshot.DaemonIdentity {
		return ErrStale
	}
	hints = EffectiveHints(live, hints)
	probe := s.runner(cli, runID, live.DaemonIdentity)
	exclusions := topologyExclusions(live.DockerRootDir)
	for _, candidate := range candidates {
		var source *Source
		for i := range snapshot.Sources {
			if snapshot.Sources[i].Path == candidate.SourcePath {
				source = &snapshot.Sources[i]
				break
			}
		}
		if source == nil || ExcludedPath(candidate.HostPath, hints) || ExcludedPath(source.Path, hints) {
			return ErrStale
		}
		req := sourceRequest(snapshot, *source, exclusions)
		req.Operation = "path-identity"
		req.IdentityPath = candidate.RelativePath
		req.ExpectedIdentity = &candidate.Identity
		result, probeErr := s.runProbe(ctx, probe, req, source.Path)
		if probeErr != nil {
			if errors.Is(probeErr, ErrProbeBlocked) {
				s.finish(runID, "blocked", "probe_cleanup_required")
			}
			return probeErr
		}
		if result.State != "completed" || result.Identity == nil || *result.Identity != candidate.Identity {
			return ErrStale
		}
	}
	return nil
}

func IsMissing(err error) bool { return errors.Is(err, sql.ErrNoRows) }

func topologyExclusions(dockerRoot string) []string {
	values := []string{"/run", "/var/run"}
	if strings.HasPrefix(dockerRoot, "/") && dockerRoot != "/" {
		values = append(values, dockerRoot)
	}
	return values
}
