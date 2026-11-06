package api

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"dockerpanel/backend/pkg/database"
	"dockerpanel/backend/pkg/deployment"
	"dockerpanel/backend/pkg/settings"
	"dockerpanel/backend/pkg/storagediscovery"
	"github.com/gin-gonic/gin"
)

var storageServiceState struct {
	sync.Mutex
	service *storagediscovery.Service
}

func storageDiscoveryService() *storagediscovery.Service {
	storageServiceState.Lock()
	defer storageServiceState.Unlock()
	if storageServiceState.service == nil {
		storageServiceState.service = storagediscovery.NewService(resourceReadContext(), storageDiscoveryHints)
	}
	return storageServiceState.service
}

// RunStorageDiscovery joins the existing background runner's shutdown barrier.
func RunStorageDiscovery(ctx context.Context) error {
	return storageDiscoveryService().RunLifecycle(ctx)
}

func storageDiscoveryHints() (storagediscovery.Hints, error) {
	_, _, paths, err := storageProfileState()
	if err != nil {
		return storagediscovery.Hints{}, err
	}
	current, err := settings.GetSettings()
	if err != nil {
		return storagediscovery.Hints{}, err
	}
	containerPath := func(value string) string {
		if value == "" {
			return ""
		}
		absolute, absErr := filepath.Abs(value)
		if absErr != nil {
			return value
		}
		return absolute
	}
	return storagediscovery.Hints{LibraryPaths: paths, ProjectRoots: []string{settings.GetHostProjectRoot(), containerPath(settings.GetProjectRoot())}, DataRoots: []string{containerPath(settings.GetDataDir())}, BackupRoots: []string{containerPath(current.VolumeBackupArchiveDir), containerPath(os.Getenv("BACKUP_ROOT"))}, SelfContainerID: detectSelfContainerID()}, nil
}

func registerStorageDiscoveryRoutes(group *gin.RouterGroup) {
	r := group.Group("/storage-discovery")
	r.Use(func(c *gin.Context) {
		target, ok := requestEnvironmentScope(c)
		if !ok {
			c.Abort()
			return
		}
		if target != database.LocalEnvironmentID {
			c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"code": "local_storage_only", "error": "存储发现仅支持当前本机"})
			return
		}
		c.Next()
	})
	r.GET("/status", getStorageDiscoveryStatus)
	r.GET("/snapshots/:id", getStorageDiscoverySnapshot)
	r.POST("/scans", startStorageDiscovery)
	r.POST("/scans/:id/:action", controlStorageDiscovery)
	r.POST("/plans", createStoragePlan)
	r.GET("/plans/:id", getStoragePlan)
	r.POST("/plans/:id/adopt", adoptStoragePlan)
}

func storageError(c *gin.Context, err error) {
	status, code, message := http.StatusInternalServerError, "storage_unavailable", "暂时无法读取存储发现状态"
	switch {
	case errors.Is(err, sql.ErrNoRows):
		status, code, message = http.StatusNotFound, "storage_record_missing", "记录已过期或不存在，请刷新发现结果"
	case errors.Is(err, storagediscovery.ErrBusy):
		status, code, message = http.StatusConflict, "storage_busy", "发现或目录核验尚未结束，请稍后重试"
	case errors.Is(err, storagediscovery.ErrProbeBlocked):
		status, code, message = http.StatusConflict, "probe_cleanup_required", "上次探针尚未完成清理，已停止新的探测"
	case errors.Is(err, database.ErrStorageDiscoveryConflict), errors.Is(err, storagediscovery.ErrStale):
		status, code, message = http.StatusConflict, "storage_changed", "目录或已保存默认值已经变化，请重新生成规划"
	case errors.Is(err, database.ErrStorageDiscoveryQuota):
		status, code, message = http.StatusConflict, "storage_metadata_budget", "发现记录达到容量上限，已保留已有结果"
	}
	c.JSON(status, gin.H{"code": code, "error": message})
}

func storageBody(c *gin.Context, value any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	err := decoder.Decode(value)
	if err == nil {
		var extra any
		if decoder.Decode(&extra) != io.EOF {
			err = errors.New("trailing data")
		}
	}
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": "invalid_storage_request", "error": "存储发现请求格式无效"})
		return false
	}
	return true
}

func storageProfileState() (*string, string, map[string]string, error) {
	record, err := database.GetNASProfile(database.LocalEnvironmentID)
	var raw *string
	if err == nil {
		value := record.ProfileJSON
		raw = &value
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, "", nil, err
	}
	paths := map[string]string{"media": "", "photo": "", "music": "", "comic": "", "novel": ""}
	if raw != nil {
		var overrides deployment.ProfileOverrides
		if err = json.Unmarshal([]byte(*raw), &overrides); err != nil {
			return nil, "", nil, err
		}
		if p := overrides.LibraryPaths; p != nil {
			paths = map[string]string{"media": p.Media, "photo": p.Photo, "music": p.Music, "comic": p.Comic, "novel": p.Novel}
		}
	}
	return raw, storageProfileHash(raw), paths, nil
}

func storageProfileHash(raw *string) string {
	value := "absent"
	if raw != nil {
		value = "present\x00" + *raw
	}
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func getStorageDiscoveryStatus(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 6*time.Second)
	defer cancel()
	_, hash, paths, err := storageProfileState()
	if err != nil {
		storageError(c, err)
		return
	}
	var runValue any
	var snapshotValue any
	run, err := database.LatestStorageDiscoveryRun(ctx)
	if err == nil {
		runValue = run
		snapshot, snapshotErr := storagediscovery.SnapshotForRun(ctx, run)
		if snapshotErr != nil {
			storageError(c, snapshotErr)
			return
		}
		if snapshot != nil {
			snapshotValue = storageSnapshotPage(*snapshot, 0)
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		storageError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"run": runValue, "snapshot": snapshotValue, "capabilities": storageDiscoveryService().Capabilities(ctx), "profileHash": hash, "currentPaths": paths})
}

func storagePageOffset(c *gin.Context) (int, bool) {
	raw := c.DefaultQuery("offset", "0")
	offset, err := strconv.Atoi(raw)
	if err != nil || offset < 0 || offset > 1000000 {
		c.JSON(http.StatusBadRequest, gin.H{"code": "invalid_offset", "error": "分页位置无效"})
		return 0, false
	}
	return offset, true
}

func candidatePage(candidates []storagediscovery.Candidate, offset int) ([]storagediscovery.Candidate, any) {
	if offset >= len(candidates) {
		return []storagediscovery.Candidate{}, nil
	}
	end := offset + 200
	if end > len(candidates) {
		end = len(candidates)
	}
	var next any
	if end < len(candidates) {
		next = end
	}
	return candidates[offset:end], next
}

func storageSnapshotPage(snapshot storagediscovery.Snapshot, offset int) gin.H {
	candidates, next := candidatePage(snapshot.Candidates, offset)
	scopes := []gin.H{}
	for _, source := range snapshot.Sources {
		if len(scopes) == 200 {
			break
		}
		scopes = append(scopes, gin.H{"path": source.Path, "fsType": source.ExpectedMount.FSType, "excludedPaths": source.Exclude[:min(len(source.Exclude), 32)], "excludedCount": len(source.Exclude)})
	}
	return gin.H{"id": snapshot.ID, "schemaVersion": snapshot.SchemaVersion, "observedAt": snapshot.ObservedAt, "daemonIdentity": snapshot.DaemonIdentity, "topologyState": snapshot.TopologyState, "state": snapshot.State, "candidates": candidates, "coverage": snapshot.Coverage[:min(len(snapshot.Coverage), 200)], "coverageCount": len(snapshot.Coverage), "candidateCount": len(snapshot.Candidates), "nextOffset": next, "offset": offset, "scopes": scopes, "scopeCount": len(snapshot.Sources)}
}

func getStorageDiscoverySnapshot(c *gin.Context) {
	offset, ok := storagePageOffset(c)
	if !ok {
		return
	}
	doc, err := database.GetStorageDiscoveryDocument(c.Request.Context(), "snapshot", c.Param("id"))
	if err != nil {
		storageError(c, err)
		return
	}
	var snapshot storagediscovery.Snapshot
	if err = json.Unmarshal([]byte(doc.PayloadJSON), &snapshot); err != nil {
		storageError(c, err)
		return
	}
	c.JSON(http.StatusOK, storageSnapshotPage(snapshot, offset))
}

func startStorageDiscovery(c *gin.Context) {
	var body struct{}
	if !storageBody(c, &body) {
		return
	}
	run, err := storageDiscoveryService().Start(c.Request.Context())
	if err != nil {
		storageError(c, err)
		return
	}
	c.JSON(http.StatusAccepted, run)
}

func controlStorageDiscovery(c *gin.Context) {
	var body struct{}
	if !storageBody(c, &body) {
		return
	}
	action := c.Param("action")
	if action != "pause" && action != "resume" && action != "cancel" {
		c.JSON(http.StatusNotFound, gin.H{"error": "操作不存在"})
		return
	}
	run, err := storageDiscoveryService().Control(c.Request.Context(), c.Param("id"), action)
	if err != nil {
		storageError(c, err)
		return
	}
	c.JSON(http.StatusOK, run)
}

func storagePlanPage(plan storagediscovery.Plan, offset int) gin.H {
	candidates, next := candidatePage(plan.Candidates, offset)
	return gin.H{"id": plan.ID, "snapshotId": plan.SnapshotID, "baseProfileHash": plan.BaseProfileHash, "currentPaths": plan.CurrentPaths, "candidates": candidates, "coverage": plan.Coverage[:min(len(plan.Coverage), 200)], "coverageCount": len(plan.Coverage), "candidateCount": len(plan.Candidates), "nextOffset": next, "offset": offset}
}

func createStoragePlan(c *gin.Context) {
	var body struct {
		SnapshotID string `json:"snapshotId"`
	}
	if !storageBody(c, &body) {
		return
	}
	doc, err := database.GetStorageDiscoveryDocument(c.Request.Context(), "snapshot", body.SnapshotID)
	if err != nil {
		storageError(c, err)
		return
	}
	var snapshot storagediscovery.Snapshot
	if err = json.Unmarshal([]byte(doc.PayloadJSON), &snapshot); err != nil {
		storageError(c, err)
		return
	}
	_, hash, paths, err := storageProfileState()
	if err != nil {
		storageError(c, err)
		return
	}
	plan := storagediscovery.BuildPlan(snapshot, paths, hash)
	raw, err := json.Marshal(plan)
	if err != nil {
		storageError(c, err)
		return
	}
	err = database.SaveStorageDiscoveryDocument(c.Request.Context(), "plan", database.StorageDiscoveryDocument{ID: plan.ID, RunID: doc.RunID, DaemonID: doc.DaemonID, SnapshotID: snapshot.ID, PayloadJSON: string(raw)})
	if err != nil {
		storageError(c, err)
		return
	}
	c.JSON(http.StatusCreated, storagePlanPage(plan, 0))
}

func getStoragePlan(c *gin.Context) {
	offset, ok := storagePageOffset(c)
	if !ok {
		return
	}
	doc, err := database.GetStorageDiscoveryDocument(c.Request.Context(), "plan", c.Param("id"))
	if err != nil {
		storageError(c, err)
		return
	}
	var plan storagediscovery.Plan
	if err = json.Unmarshal([]byte(doc.PayloadJSON), &plan); err != nil {
		storageError(c, err)
		return
	}
	// Adoption state is derived, never a second copy of deployment defaults.
	_, _, paths, err := storageProfileState()
	if err != nil {
		storageError(c, err)
		return
	}
	for i := range plan.Candidates {
		candidate := &plan.Candidates[i]
		candidate.Adopted = false
		for _, p := range paths {
			if p != "" && p == candidate.HostPath {
				candidate.Adopted = true
				break
			}
		}
	}
	c.JSON(http.StatusOK, storagePlanPage(plan, offset))
}

func mergeStorageLibrarySelections(raw string, selected map[string]string) (string, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		return "", err
	}
	if fields == nil {
		fields = map[string]json.RawMessage{}
	}
	paths := map[string]string{}
	if p := fields["libraryPaths"]; len(p) > 0 {
		if err := json.Unmarshal(p, &paths); err != nil {
			return "", err
		}
	}
	if paths == nil {
		paths = map[string]string{}
	}
	for category, p := range selected {
		switch category {
		case "media", "photo", "music", "comic", "novel":
		default:
			return "", storagediscovery.ErrStale
		}
		if !path.IsAbs(p) || p == "/" || path.Clean(p) != p || strings.ContainsAny(p, "\x00\r\n") {
			return "", storagediscovery.ErrStale
		}
		paths[category] = p
	}
	encoded, err := json.Marshal(paths)
	if err != nil {
		return "", err
	}
	fields["libraryPaths"] = encoded
	encoded, err = json.Marshal(fields)
	return string(encoded), err
}

func adoptStoragePlan(c *gin.Context) {
	var body struct {
		SnapshotID      string            `json:"snapshotId"`
		BaseProfileHash string            `json:"baseProfileHash"`
		Selections      map[string]string `json:"selections"`
	}
	if !storageBody(c, &body) {
		return
	}
	if len(body.Selections) == 0 || len(body.Selections) > 5 {
		storageError(c, storagediscovery.ErrStale)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Minute)
	defer cancel()
	doc, err := database.GetStorageDiscoveryDocument(ctx, "plan", c.Param("id"))
	if err != nil {
		storageError(c, err)
		return
	}
	var plan storagediscovery.Plan
	if err = json.Unmarshal([]byte(doc.PayloadJSON), &plan); err != nil {
		storageError(c, err)
		return
	}
	if body.SnapshotID != plan.SnapshotID || body.BaseProfileHash != plan.BaseProfileHash {
		storageError(c, storagediscovery.ErrStale)
		return
	}
	snapshotDoc, err := database.GetStorageDiscoveryDocument(ctx, "snapshot", plan.SnapshotID)
	if err != nil {
		storageError(c, err)
		return
	}
	var snapshot storagediscovery.Snapshot
	if err = json.Unmarshal([]byte(snapshotDoc.PayloadJSON), &snapshot); err != nil {
		storageError(c, err)
		return
	}
	selected := map[string]string{}
	candidates := []storagediscovery.Candidate{}
	for category, id := range body.Selections {
		found := false
		for _, candidate := range plan.Candidates {
			if candidate.ID != id {
				continue
			}
			if candidate.ProjectionCategory() != category || category == "" || candidate.Role != "library" || candidate.AccessState != "readable" || candidate.Identity.Inode == 0 {
				storageError(c, storagediscovery.ErrStale)
				return
			}
			selected[category] = candidate.HostPath
			candidates = append(candidates, candidate)
			found = true
			break
		}
		if !found {
			storageError(c, storagediscovery.ErrStale)
			return
		}
	}
	previous, hash, currentPaths, err := storageProfileState()
	if err != nil {
		storageError(c, err)
		return
	}
	unchanged := true
	for category, p := range selected {
		if currentPaths[category] != p {
			unchanged = false
		}
	}
	// A repeat after a successful CAS is an observation, not another write.
	if unchanged {
		profile, resolveErr := resolveEnvironmentProfile("local", deployment.ProfileOverrides{})
		if resolveErr != nil {
			storageError(c, resolveErr)
			return
		}
		c.JSON(http.StatusOK, gin.H{"profile": profile})
		return
	}
	if hash != body.BaseProfileHash {
		storageError(c, storagediscovery.ErrStale)
		return
	}
	if err = storageDiscoveryService().Validate(ctx, doc.RunID, snapshot, candidates); err != nil {
		storageError(c, err)
		return
	}
	raw := "{}"
	if previous != nil {
		raw = *previous
	}
	next, err := mergeStorageLibrarySelections(raw, selected)
	if err != nil {
		storageError(c, err)
		return
	}
	var overrides deployment.ProfileOverrides
	if err = json.Unmarshal([]byte(next), &overrides); err != nil {
		storageError(c, err)
		return
	}
	base, err := defaultLocalNASProfile()
	if err != nil {
		storageError(c, err)
		return
	}
	if _, err = deployment.ResolveProfile("local", base, overrides); err != nil {
		storageError(c, storagediscovery.ErrStale)
		return
	}
	if err = database.CompareAndSwapLocalNASProfile(ctx, previous, next); err != nil {
		storageError(c, err)
		return
	}
	profile, err := resolveEnvironmentProfile("local", deployment.ProfileOverrides{})
	if err != nil {
		storageError(c, err)
		return
	}
	recordLocalEnvironmentProfileUpdated()
	c.JSON(http.StatusOK, gin.H{"profile": profile})
}
