// Package storagediscovery contains public, local-only storage observations.
// Observations never grant write access or change deployment defaults.
package storagediscovery

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"dockerpanel/backend/pkg/storageprobe"
)

const SchemaVersion = 1
const RuleVersion = "s0-1"
const PolicyVersion = "local-readonly-1"

type Issue struct {
	Code    string `json:"code"`
	State   string `json:"state"`
	Message string `json:"message"`
	Path    string `json:"path,omitempty"`
}

type Hints struct {
	LibraryPaths    map[string]string
	ProjectRoots    []string
	DataRoots       []string
	BackupRoots     []string
	SelfContainerID string
}

type AppBinding struct {
	ContainerID string `json:"containerId"`
	Name        string `json:"name"`
	Image       string `json:"image"`
	Project     string `json:"project,omitempty"`
	AppPath     string `json:"appPath"`
	ReadOnly    bool   `json:"readOnly"`
}

type Mount struct {
	Type        string     `json:"type"`
	Source      string     `json:"source,omitempty"`
	Destination string     `json:"destination"`
	ReadOnly    bool       `json:"readOnly"`
	VolumeName  string     `json:"volumeName,omitempty"`
	Driver      string     `json:"driver,omitempty"`
	Binding     AppBinding `json:"binding"`
}

type Volume struct {
	Name        string       `json:"name"`
	Driver      string       `json:"driver"`
	AppBindings []AppBinding `json:"appBindings"`
}

type Source struct {
	ID            string                     `json:"id"`
	Path          string                     `json:"path"`
	ExpectedMount storageprobe.MountIdentity `json:"expectedMount"`
	Exclude       []string                   `json:"exclude"`
}

type Candidate struct {
	ID             string                     `json:"id"`
	HostPath       string                     `json:"hostPath"`
	TradisPath     string                     `json:"tradisPath,omitempty"`
	SourcePath     string                     `json:"sourcePath,omitempty"`
	RelativePath   string                     `json:"relativePath,omitempty"`
	Role           string                     `json:"role"`
	Category       string                     `json:"category"`
	Confidence     string                     `json:"confidence"`
	Reasons        []string                   `json:"reasons"`
	AccessState    string                     `json:"accessState"`
	MappingState   string                     `json:"mappingState"`
	Identity       storageprobe.Identity      `json:"identity"`
	FileSystem     storageprobe.MountIdentity `json:"fileSystem"`
	AvailableBytes *uint64                    `json:"availableBytes,omitempty"`
	TotalBytes     *uint64                    `json:"totalBytes,omitempty"`
	AppBindings    []AppBinding               `json:"appBindings"`
	Adopted        bool                       `json:"adopted"`
}

type Snapshot struct {
	ID                string                     `json:"id"`
	SchemaVersion     int                        `json:"schemaVersion"`
	RuleVersion       string                     `json:"ruleVersion"`
	EnvironmentID     string                     `json:"environmentId"`
	DaemonIdentity    string                     `json:"daemonIdentity"`
	ObserverNamespace string                     `json:"observerNamespace"`
	SourceKind        string                     `json:"sourceKind"`
	ObservedAt        time.Time                  `json:"observedAt"`
	TopologyState     string                     `json:"topologyState"`
	State             string                     `json:"state"`
	EnhancedEligible  bool                       `json:"enhancedEligible"`
	DockerRootDir     string                     `json:"dockerRootDir,omitempty"`
	Candidates        []Candidate                `json:"candidates"`
	Mounts            []Mount                    `json:"mounts"`
	SelfMounts        []Mount                    `json:"selfMounts"`
	Volumes           []Volume                   `json:"volumes"`
	Topology          []storageprobe.MountRecord `json:"topology"`
	Sources           []Source                   `json:"sources"`
	Coverage          []Issue                    `json:"coverage"`
}

type Plan struct {
	ID              string            `json:"id"`
	SnapshotID      string            `json:"snapshotId"`
	BaseProfileHash string            `json:"baseProfileHash"`
	CurrentPaths    map[string]string `json:"currentPaths"`
	Candidates      []Candidate       `json:"candidates"`
	Coverage        []Issue           `json:"coverage"`
}

func newID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("storage discovery entropy unavailable")
	}
	return hex.EncodeToString(b[:])
}

func evidenceID(snapshot, path string) string {
	s := sha256.Sum256([]byte(snapshot + "\x00" + path))
	return hex.EncodeToString(s[:16])
}
