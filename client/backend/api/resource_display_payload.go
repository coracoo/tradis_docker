package api

import (
	"bytes"
	"dockerpanel/backend/pkg/cleanup"
	"encoding/json"
	"errors"
	"time"
)

// Deliberately independent of SDK/business structs: future fields are private by default.
type persistedComposeDisplay struct {
	Name               string    `json:"name"`
	ComposeProjectName string    `json:"composeProjectName,omitempty"`
	IdentitySource     string    `json:"identitySource,omitempty"`
	Path               string    `json:"path"`
	AutoStart          bool      `json:"autoStart"`
	Containers         int       `json:"containers"`
	Status             string    `json:"status"`
	UpdateAvailable    bool      `json:"updateAvailable"`
	UpdateCount        int       `json:"updateCount"`
	CreateTime         time.Time `json:"createTime"`
	IsSelf             bool      `json:"isSelf"`
	IsManaged          bool      `json:"isManaged"`
	InvalidName        bool      `json:"invalidName"`
}

type persistedImageDisplay struct {
	ID          string   `json:"Id"`
	ParentID    string   `json:"ParentId"`
	RepoTags    []string `json:"RepoTags"`
	RepoDigests []string `json:"RepoDigests"`
	Created     int64    `json:"Created"`
	Size        int64    `json:"Size"`
	SharedSize  int64    `json:"SharedSize"`
	VirtualSize int64    `json:"VirtualSize"`
	Containers  int64    `json:"Containers"`
}

type persistedCleanupItem struct {
	Key       string `json:"key"`
	Category  string `json:"category"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	SizeBytes int64  `json:"sizeBytes"`
	SizeState string `json:"sizeState"`
}
type persistedCleanupCategory struct {
	Key                   string                 `json:"key"`
	Label                 string                 `json:"label"`
	Risk                  string                 `json:"risk"`
	Recommendation        string                 `json:"recommendation"`
	RecommendationReason  string                 `json:"recommendationReason"`
	DefaultSelected       bool                   `json:"defaultSelected"`
	Count                 int                    `json:"count"`
	KnownReclaimableBytes int64                  `json:"knownReclaimableBytes"`
	UnknownSizeCount      int                    `json:"unknownSizeCount"`
	Items                 []persistedCleanupItem `json:"items"`
}
type persistedCleanupDisplay struct {
	EvaluatedAt time.Time `json:"evaluatedAt"`
	Summary     struct {
		CandidateCount        int   `json:"candidateCount"`
		KnownReclaimableBytes int64 `json:"knownReclaimableBytes"`
		UnknownSizeCount      int   `json:"unknownSizeCount"`
	} `json:"summary"`
	Categories      []persistedCleanupCategory `json:"categories"`
	ImageSizesScope string                     `json:"imageSizesScope,omitempty"`
	ImageSizes      map[string]int64           `json:"imageSizes,omitempty"`
}

func resourceDisplayPayload(kind string, data []byte) ([]byte, error) {
	var value any
	var required []string
	switch kind {
	case "inventory":
		required = []string{"sizes", "updated"}
		value = &dockerInventoryData{}
	case "compose":
		value = &[]persistedComposeDisplay{}
	case "images":
		required = []string{"Images"}
		value = &struct {
			Images []persistedImageDisplay `json:"Images"`
		}{}
	case "cleanup":
		required = []string{"evaluatedAt", "summary", "categories"}
		value = &persistedCleanupDisplay{}
	default:
		return nil, errors.New("unknown display snapshot kind")
	}
	if !json.Valid(data) || bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return nil, errors.New("invalid display snapshot")
	}
	if err := json.Unmarshal(data, value); err != nil {
		return nil, err
	}
	if len(required) > 0 {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(data, &fields); err != nil {
			return nil, err
		}
		for _, field := range required {
			if _, ok := fields[field]; !ok {
				return nil, errors.New("missing display snapshot field")
			}
		}
	}
	if kind == "inventory" {
		data := value.(*dockerInventoryData)
		if data.Sizes == nil {
			data.Sizes = map[string]inventorySizeSample{}
		}
		if data.Updated == nil {
			data.Updated = map[string]time.Time{}
		}
		if data.Failures == nil {
			data.Failures = map[string]inventoryFailure{}
		}
		if data.Attempted == nil {
			data.Attempted = map[string]time.Time{}
		}
		if len(data.Sizes) > 20000 || len(data.Images) > 10000 || len(data.Containers) > 10000 || len(data.Volumes) > 10000 {
			return nil, errors.New("inventory limit exceeded")
		}
		for key, sample := range data.Sizes {
			if sample.Bytes < 0 || sample.ObservedAt.IsZero() {
				delete(data.Sizes, key)
			}
		}
	}
	if kind == "cleanup" {
		display := value.(*persistedCleanupDisplay)
		// Keep the existing evaluation even when optional cache metadata is bad.
		if !cleanupImageDigest.MatchString("sha256:" + display.ImageSizesScope) {
			display.ImageSizesScope, display.ImageSizes = "", nil
		} else {
			cleaned := map[string]int64{}
			for id, size := range display.ImageSizes {
				if len(cleaned) < cleanupImageCacheLimit && cleanupImageDigest.MatchString(id) && size >= 0 {
					cleaned[id] = size
				}
			}
			display.ImageSizes = cleaned
		}
		keys := map[string]struct{}{
			string(cleanup.CategoryBuildCache):       {},
			string(cleanup.CategoryDanglingImage):    {},
			string(cleanup.CategoryUnusedImage):      {},
			string(cleanup.CategoryStoppedContainer): {},
			string(cleanup.CategoryUnusedNetwork):    {},
			string(cleanup.CategoryUnusedVolume):     {},
		}
		categories := value.(*persistedCleanupDisplay).Categories
		if len(categories) != len(keys) {
			return nil, errors.New("invalid cleanup display categories")
		}
		for _, category := range categories {
			if _, ok := keys[category.Key]; !ok {
				return nil, errors.New("invalid cleanup display categories")
			}
			delete(keys, category.Key)
		}
	}
	return json.Marshal(value)
}
