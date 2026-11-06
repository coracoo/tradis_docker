package api

// Public local Client capability, shared by Full and Community. This inventory
// contains display facts only; mutations must recheck live references.
import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"dockerpanel/backend/pkg/cleanup"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/volume"
)

const inventoryIndexTTL = 5 * time.Minute
const inventorySizeTTL = 15 * time.Minute
const inventoryBuildTTL = 5 * time.Minute

type inventoryContainer struct {
	ID        string   `json:"id"`
	Names     []string `json:"names"`
	Image     string   `json:"image"`
	ImageID   string   `json:"imageId"`
	State     string   `json:"state"`
	Created   int64    `json:"created"`
	Volumes   []string `json:"volumes,omitempty"`
	Networks  []string `json:"networks,omitempty"`
	Protected bool     `json:"protected,omitempty"`
}

type inventoryVolume struct {
	Name        string `json:"name"`
	Driver      string `json:"driver"`
	Scope       string `json:"scope"`
	CreatedAt   string `json:"createdAt"`
	Fingerprint string `json:"fingerprint"`
}

type inventoryNetwork struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Driver string `json:"driver"`
}

type inventoryBuildRecord struct {
	ID         string     `json:"id"`
	Type       string     `json:"type"`
	Size       int64      `json:"size"`
	InUse      bool       `json:"inUse"`
	Shared     bool       `json:"shared"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
	UsageCount int        `json:"usageCount"`
}

type inventorySizeSample struct {
	Bytes       int64     `json:"bytes"`
	ObservedAt  time.Time `json:"observedAt"`
	Fingerprint string    `json:"fingerprint"`
	Source      string    `json:"source"`
}

type inventoryFailure struct {
	Code       string    `json:"code"`
	Operation  string    `json:"operation"`
	Message    string    `json:"message"`
	DurationMS int64     `json:"durationMs"`
	FailedAt   time.Time `json:"failedAt"`
	RetryAt    time.Time `json:"retryAt"`
	Attempts   int       `json:"attempts"`
}

// Deliberate whitelist: no SDK Inspect, Env, Labels, driver options, or commands.
type dockerInventoryData struct {
	Containers []inventoryContainer           `json:"containers"`
	Images     []persistedImageDisplay        `json:"images"`
	Volumes    []inventoryVolume              `json:"volumes"`
	Networks   []inventoryNetwork             `json:"networks"`
	BuildCache []inventoryBuildRecord         `json:"buildCache"`
	Sizes      map[string]inventorySizeSample `json:"sizes"`
	Updated    map[string]time.Time           `json:"updated"`
	Failures   map[string]inventoryFailure    `json:"failures"`
	Attempted  map[string]time.Time           `json:"attempted"`
}

func newDockerInventoryData() dockerInventoryData {
	return dockerInventoryData{Sizes: map[string]inventorySizeSample{}, Updated: map[string]time.Time{}, Failures: map[string]inventoryFailure{}, Attempted: map[string]time.Time{}}
}

func inventoryFingerprint(value any) string {
	data, _ := json.Marshal(value)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (data *dockerInventoryData) snapshot(now time.Time) cleanup.Snapshot {
	snapshot := cleanup.Snapshot{EvaluatedAt: now, ProtectedContainerIDs: map[string]struct{}{}}
	volumeRefs, imageRefs := map[string]int64{}, map[string]int64{}
	for _, item := range data.Containers {
		imageRefs[item.ImageID]++
		for _, name := range item.Volumes {
			volumeRefs[name]++
		}
	}
	for _, item := range data.Containers {
		container := &types.Container{ID: item.ID, Names: item.Names, Image: item.Image, ImageID: item.ImageID, State: item.State, Created: item.Created, SizeRw: -1}
		for _, name := range item.Volumes {
			container.Mounts = append(container.Mounts, types.MountPoint{Name: name})
		}
		if item.Protected {
			snapshot.ProtectedContainerIDs[item.ID] = struct{}{}
		}
		if sample, ok := data.Sizes["container:"+item.ID]; ok {
			container.SizeRw = sample.Bytes
		}
		snapshot.DiskUsage.Containers = append(snapshot.DiskUsage.Containers, container)
	}
	for _, item := range data.Images {
		image := &types.ImageSummary{ID: item.ID, ParentID: item.ParentID, RepoTags: item.RepoTags, RepoDigests: item.RepoDigests, Created: item.Created, Size: -1, SharedSize: -1, Containers: -1}
		if !data.Updated["containers"].IsZero() {
			image.Containers = imageRefs[item.ID]
		}
		if sample, ok := data.Sizes["image:"+item.ID]; ok {
			image.Size = sample.Bytes
		}
		snapshot.DiskUsage.Images = append(snapshot.DiskUsage.Images, image)
	}
	for _, item := range data.Volumes {
		value := &volume.Volume{Name: item.Name, Driver: item.Driver, Scope: item.Scope, CreatedAt: item.CreatedAt}
		value.UsageData = &volume.UsageData{Size: -1, RefCount: volumeRefs[item.Name]}
		if sample, ok := data.Sizes["volume:"+item.Name]; ok && sample.Fingerprint == item.Fingerprint {
			value.UsageData.Size = sample.Bytes
		}
		snapshot.DiskUsage.Volumes = append(snapshot.DiskUsage.Volumes, value)
	}
	for _, item := range data.Networks {
		snapshot.Networks = append(snapshot.Networks, types.NetworkResource{ID: item.ID, Name: item.Name, Driver: item.Driver, Scope: "local"})
	}
	for _, item := range data.BuildCache {
		snapshot.DiskUsage.BuildCache = append(snapshot.DiskUsage.BuildCache, &types.BuildCache{ID: item.ID, Type: item.Type, Size: item.Size, InUse: item.InUse, Shared: item.Shared, CreatedAt: item.CreatedAt, LastUsedAt: item.LastUsedAt, UsageCount: item.UsageCount})
	}
	return snapshot
}

func (state *cleanupReadState) projectInventoryLocked() {
	snapshot := state.inventory.snapshot(state.now())
	evaluation := cleanup.Evaluate(snapshot)
	for i := range evaluation.Categories {
		category := &evaluation.Categories[i]
		stage := map[cleanup.Category]string{cleanup.CategoryStoppedContainer: "containers", cleanup.CategoryDanglingImage: "images", cleanup.CategoryUnusedImage: "images", cleanup.CategoryUnusedVolume: "volumes", cleanup.CategoryUnusedNetwork: "networks", cleanup.CategoryBuildCache: "build_cache"}[category.Key]
		needsReferences := category.Key != cleanup.CategoryBuildCache
		if state.inventory.Updated[stage].IsZero() || needsReferences && (state.inventory.Updated["containers"].IsZero() || state.inventory.Failures["containers"].Code != "") {
			for _, old := range state.evaluation.Categories {
				if old.Key == category.Key {
					// Preserve observations while taking advice from the current policy,
					// including when the historical snapshot predates recommendations.
					category.Items = append([]cleanup.Item(nil), old.Items...)
					break
				}
			}
		}
		for j := range category.Items {
			item := &category.Items[j]
			key := ""
			switch item.Category {
			case cleanup.CategoryStoppedContainer:
				key = "container:" + item.ID
			case cleanup.CategoryUnusedImage, cleanup.CategoryDanglingImage:
				key = "image:" + item.ID
			case cleanup.CategoryUnusedVolume:
				key = "volume:" + item.ID
			case cleanup.CategoryBuildCache:
				item.SizeObservedAt = state.inventory.Updated["build_cache"]
				item.SizeStale = state.now().Sub(item.SizeObservedAt) >= inventoryBuildTTL || state.inventory.Failures["build_cache"].Code != ""
				item.SizeStale = item.SizeStale || !state.identityVerified
			}
			if key != "" {
				if sample, ok := state.inventory.Sizes[key]; ok && (category.Key != cleanup.CategoryUnusedVolume || item.SizeState == cleanup.SizeKnown) {
					item.SizeBytes, item.SizeState, item.SizeObservedAt, item.SizeSource = sample.Bytes, cleanup.SizeKnown, sample.ObservedAt, sample.Source
					item.SizeStale = state.now().Sub(sample.ObservedAt) >= inventorySizeTTL || state.invalidSamples[key] || !state.identityVerified
					kind := strings.SplitN(key, ":", 2)[0]
					item.SizeStale = item.SizeStale || state.inventory.Failures[kind+"_sizes"].Code != "" || state.inventory.Failures[kind+"_sizes:"+item.ID].Code != ""
					if strings.HasPrefix(key, "image:") {
						item.SizeStale = state.invalidSamples[key] || !state.identityVerified
					}
				} else {
					item.SizeBytes, item.SizeState = 0, cleanup.SizeUnknown
				}
			}
		}
	}
	state.evaluation = evaluation
	state.recomputeSummary()
}

func (state *cleanupReadState) prepareInventoryScope() {
	target := currentResourceDisplayIdentity().Target
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.scopeTarget != "" && state.scopeTarget != target {
		state.generation++
		if state.job != nil {
			state.job.cancel()
		}
		state.inventory = newDockerInventoryData()
		state.evaluation = cleanup.Evaluate(cleanup.Snapshot{})
		state.scopeDaemon = ""
		state.identityVerified = false
		state.invalidStages, state.invalidSamples = map[string]bool{}, map[string]bool{}
		state.imageChanges = nil
		state.errors = map[string]string{}
		for _, stage := range cleanupReadStages {
			state.stages[stage] = "pending"
		}
		state.restoreStarted.Store(false)
	}
	state.scopeTarget = target
}

func (state *cleanupReadState) inventoryDueLocked(stage string, force bool) bool {
	// A refresh requests current metadata, not permission to hammer a slow daemon.
	// Resource events clear the affected failure when there is new evidence.
	if failure := state.inventory.Failures[stage]; !failure.RetryAt.IsZero() {
		return !state.now().Before(failure.RetryAt)
	}
	if state.invalidStages[stage] {
		return true
	}
	stamp := state.inventory.Updated[stage]
	if stage == "images" && !state.inventory.Updated["images_full"].IsZero() {
		stamp = state.inventory.Updated["images_full"]
	}
	ttl := inventoryIndexTTL
	if stage == "build_cache" {
		ttl = inventoryBuildTTL
	}
	// Image content is indexed by ID and updated from daemon events. Refreshing a
	// view must not bypass a valid index and enumerate the entire image store again.
	return stamp.IsZero() || (force && stage != "images" && stage != "build_cache" && !strings.HasSuffix(stage, "_sizes")) || state.now().Sub(stamp) >= ttl
}

func (state *cleanupReadState) rememberSize(key string, bytes int64, fingerprint, source string) {
	if bytes < 0 {
		return
	}
	if old, ok := state.inventory.Sizes[key]; strings.HasPrefix(key, "image:") && ok && old.Bytes == bytes && !state.invalidSamples[key] {
		return
	}
	state.inventory.Sizes[key] = inventorySizeSample{Bytes: bytes, ObservedAt: state.now(), Fingerprint: fingerprint, Source: source}
	delete(state.invalidSamples, key)
}

func (state *cleanupReadState) pruneInventorySamplesLocked() {
	live := map[string]bool{}
	for _, item := range state.inventory.Containers {
		live["container:"+item.ID] = true
	}
	for _, item := range state.inventory.Images {
		live["image:"+item.ID] = true
	}
	for _, item := range state.inventory.Volumes {
		live["volume:"+item.Name] = true
	}
	for key := range state.inventory.Sizes {
		kind := strings.SplitN(key, ":", 2)[0]
		stage := map[string]string{"image": "images", "container": "containers", "volume": "volumes"}[kind]
		if !live[key] && !state.inventory.Updated[stage].IsZero() {
			delete(state.inventory.Sizes, key)
			delete(state.invalidSamples, key)
			delete(state.inventory.Attempted, key)
		}
	}
}
