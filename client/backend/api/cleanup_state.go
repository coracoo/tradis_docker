package api

import (
	"context"
	"dockerpanel/backend/pkg/cleanup"
	"dockerpanel/backend/pkg/docker"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

var cleanupReadProcessNonce = uuid.NewString()

var cleanupReadStages = []string{"containers", "images", "volumes", "networks", "sizes", "build_cache"}

const cleanupCapacityConcurrency = 2
const cleanupImageCacheLimit = 4096

var cleanupImageDigest = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// The outer resource-display envelope already pins the Docker connection and
// daemon. This optional cache contains only immutable logical image sizes.
type cleanupDisplaySnapshot struct {
	cleanup.Evaluation
	ImageSizesScope string           `json:"imageSizesScope,omitempty"`
	ImageSizes      map[string]int64 `json:"imageSizes,omitempty"`
}

type cleanupStateResponse struct {
	Revision         string                      `json:"revision"`
	Running          bool                        `json:"running"`
	Unchanged        bool                        `json:"unchanged"`
	Evaluation       *cleanup.Evaluation         `json:"evaluation,omitempty"`
	Stages           map[string]string           `json:"stages"`
	Errors           map[string]string           `json:"errors"`
	Diagnostics      map[string]inventoryFailure `json:"diagnostics,omitempty"`
	IdentityVerified bool                        `json:"identityVerified"`
}

type cleanupReadJob struct {
	generation uint64
	cancel     context.CancelFunc
	wanted     map[string]bool
	force      bool
}

// This state is display-only. Deletion always uses collectCleanupEvaluation.
type cleanupReadState struct {
	mu                sync.Mutex
	now               func() time.Time
	factory           func(context.Context) (cleanupReadDockerClient, error)
	generation        uint64
	version           uint64
	evaluation        cleanup.Evaluation
	evaluationVersion uint64
	stages            map[string]string
	errors            map[string]string
	job               *cleanupReadJob
	queued            bool
	persistenceKind   string
	restoreStarted    atomic.Bool
	inventory         dockerInventoryData
	invalidStages     map[string]bool
	invalidSamples    map[string]bool
	imageChanges      map[string]bool
	wanted            map[string]bool
	forceNext         bool
	scopeTarget       string
	scopeDaemon       string
	identityVerified  bool
	changed           chan struct{}
}

func newCleanupReadState(now func() time.Time, factory func(context.Context) (cleanupReadDockerClient, error), persistenceKind ...string) *cleanupReadState {
	state := &cleanupReadState{now: now, factory: factory, stages: map[string]string{}, errors: map[string]string{}}
	state.inventory = newDockerInventoryData()
	state.changed = make(chan struct{})
	state.invalidStages, state.invalidSamples, state.wanted = map[string]bool{}, map[string]bool{}, map[string]bool{}
	state.evaluation = cleanup.Evaluate(cleanup.Snapshot{})
	if len(persistenceKind) > 0 {
		state.persistenceKind = persistenceKind[0]
	}
	for _, stage := range cleanupReadStages {
		state.stages[stage] = "pending"
	}
	return state
}

var cleanupProgressiveState = newCleanupReadState(time.Now, func(ctx context.Context) (cleanupReadDockerClient, error) {
	return docker.NewDockerClientWithContext(ctx)
}, "cleanup")

func invalidateCleanupReadState() { cleanupProgressiveState.invalidate() }

func (state *cleanupReadState) invalidate(stages ...string) {
	state.mu.Lock()
	defer state.mu.Unlock()
	state.generation++
	if len(stages) == 0 {
		stages = []string{"containers", "images", "volumes", "networks"}
	}
	for _, stage := range stages {
		state.invalidStages[stage] = true
		if stage == "images" {
			state.imageChanges = nil
		}
	}
	if state.job != nil {
		state.job.cancel()
	}
	// Invalidation alone does not create demand. Preserve any already queued read.
}

func getCleanupReadState(c *gin.Context) {
	if _, ok := localEnvironmentScope(c); !ok {
		return
	}
	c.JSON(http.StatusOK, cleanupProgressiveState.read(c.Query("revision"), c.Query("refresh") == "true"))
}

func (state *cleanupReadState) read(revision string, refresh bool) cleanupStateResponse {
	return state.readFor(revision, refresh, cleanupReadStages...)
}

func (state *cleanupReadState) readFor(revision string, refresh bool, wanted ...string) cleanupStateResponse {
	force := refresh && revision == ""
	state.prepareInventoryScope()
	state.restoreInventory()
	state.mu.Lock()
	defer state.mu.Unlock()
	if resourceReadContext().Err() == nil {
		if state.job != nil {
			missing := false
			for _, stage := range wanted {
				if stage == "images" && !state.inventoryDueLocked(stage, force) {
					continue
				}
				needsStage := !state.job.wanted[stage] || state.job.generation != state.generation
				if needsStage {
					state.wanted[stage] = true
				}
				missing = missing || needsStage
			}
			// The active producer already fulfils refreshes for its requested stages,
			// even if one stage finished while a slower capacity task is still running.
			if state.job.generation != state.generation || missing {
				state.queued = true
				state.forceNext = state.forceNext || force
			}
		} else {
			if state.inventoryNeedsReadLocked(force, wanted) {
				for _, stage := range wanted {
					state.wanted[stage] = true
				}
				if force {
					state.generation++
				}
				state.forceNext = force
				state.startLocked()
			}
		}
	}
	current := fmt.Sprintf("%s-%d-%d", cleanupReadProcessNonce, state.generation, state.version)
	response := cleanupStateResponse{Revision: current, Running: state.job != nil, Unchanged: revision == current, Stages: map[string]string{}, Errors: map[string]string{}, Diagnostics: map[string]inventoryFailure{}, IdentityVerified: state.identityVerified}
	for key, value := range state.inventory.Failures {
		response.Diagnostics[key] = value
	}
	for key, value := range state.stages {
		response.Stages[key] = value
	}
	for key, value := range state.errors {
		response.Errors[key] = value
	}
	if !response.Unchanged {
		evaluation := cloneCleanupReadEvaluation(state.evaluation)
		response.Evaluation = &evaluation
	}
	return response
}

// startLocked owns the scan lifecycle; HTTP cancellation does not cancel it.
func (state *cleanupReadState) startLocked() {
	ctx, cancel := docker.WithCleanupTimeoutFrom(resourceReadContext())
	job := &cleanupReadJob{generation: state.generation, cancel: cancel}
	job.wanted, state.wanted = state.wanted, map[string]bool{}
	job.force, state.forceNext = state.forceNext, false
	state.job = job
	state.queued = false
	for stage := range job.wanted {
		if stage == "all_sizes" {
			continue
		}
		if state.inventoryDueLocked(stage, job.force) {
			state.stages[stage] = "running"
			if stage == "sizes" || stage == "build_cache" {
				state.stages[stage] = "pending"
			}
		}
	}
	state.version++
	go state.scan(ctx, job)
}

func (state *cleanupReadState) publish(ctx context.Context, job *cleanupReadJob, update func()) {
	state.mu.Lock()
	if state.job != job || job.generation != state.generation || ctx.Err() != nil {
		state.mu.Unlock()
		return
	}
	previous := state.evaluationVersion
	update()
	state.version++
	close(state.changed)
	state.changed = make(chan struct{})
	var snapshot responseSnapshot
	if state.evaluationVersion != previous {
		if state.persistenceKind != "" {
			data, err := json.Marshal(state.inventory)
			if err == nil {
				snapshot = resourceDisplaySnapshot(ctx, data, state.now())
			}
		}
	}
	state.mu.Unlock()
	if snapshot.identity != nil {
		queueResourceDisplaySnapshot("inventory", snapshot)
	}
}

func (state *cleanupReadState) finish(job *cleanupReadJob) {
	job.cancel()
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.job != job {
		return
	}
	state.job = nil
	close(state.changed)
	state.changed = make(chan struct{})
	if job.generation != state.generation {
		if state.queued && resourceReadContext().Err() == nil {
			state.startLocked()
		}
		return
	}
	state.version++
	if state.queued && resourceReadContext().Err() == nil {
		state.startLocked()
	}
}

func (state *cleanupReadState) recomputeSummary() {
	state.evaluationVersion++
	state.evaluation.EvaluatedAt = state.now()
	state.evaluation.Summary = cleanup.Summary{}
	for i := range state.evaluation.Categories {
		category := &state.evaluation.Categories[i]
		category.Count = len(category.Items)
		category.KnownReclaimableBytes, category.UnknownSizeCount = 0, 0
		for _, item := range category.Items {
			if item.SizeState == cleanup.SizeKnown {
				category.KnownReclaimableBytes += item.SizeBytes
			} else if item.SizeState == cleanup.SizeUnknown {
				category.UnknownSizeCount++
			}
		}
		state.evaluation.Summary.CandidateCount += category.Count
		state.evaluation.Summary.KnownReclaimableBytes += category.KnownReclaimableBytes
		state.evaluation.Summary.UnknownSizeCount += category.UnknownSizeCount
	}
}

func cloneCleanupReadEvaluation(source cleanup.Evaluation) cleanup.Evaluation {
	result := source
	result.Categories = append([]cleanup.CategoryEvaluation(nil), source.Categories...)
	for i := range result.Categories {
		items := source.Categories[i].Items
		result.Categories[i].Items = make([]cleanup.Item, len(items))
		copy(result.Categories[i].Items, items)
		for j := range items {
			result.Categories[i].Items[j].RelatedContainers = append([]string(nil), items[j].RelatedContainers...)
		}
	}
	return result
}
