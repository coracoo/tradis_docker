// Package nasfacts supplies public, source-backed NAS conventions. Suggestions
// are preferences, never proof of a mount, permission, or a live Docker endpoint.
package nasfacts

import (
	_ "embed"
	"encoding/json"
	"path"
	"regexp"
	"strconv"
	"strings"
)

//go:embed catalog.json
var catalogJSON []byte

type Source struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	URL       string `json:"url,omitempty"`
	Kind      string `json:"kind"`
	CheckedAt string `json:"checkedAt"`
	Revision  string `json:"revision,omitempty"`
	SHA256    string `json:"sha256,omitempty"`
}

type Fact struct {
	ID                  string   `json:"id"`
	Kind                string   `json:"kind"`
	Value               string   `json:"value"`
	Applicability       string   `json:"applicability"`
	EvidenceLevel       string   `json:"evidenceLevel"`
	SourceIDs           []string `json:"sourceIds"`
	RequiresObservation bool     `json:"requiresObservation"`
	Notes               string   `json:"notes,omitempty"`
}

type Profile struct {
	ID                      string   `json:"id"`
	Name                    string   `json:"name"`
	Aliases                 []string `json:"aliases"`
	ProjectRootTemplate     string   `json:"projectRootTemplate"`
	ProjectRootTemplateKind string   `json:"projectRootTemplateKind"`
	DockerSockets           []string `json:"dockerSockets"`
	DaemonConfigCandidates  []string `json:"daemonConfigCandidates"`
	Facts                   []Fact   `json:"facts"`
}

type Registry struct {
	SchemaVersion      int       `json:"schemaVersion"`
	VerifiedAt         string    `json:"verifiedAt"`
	ReviewIntervalDays int       `json:"reviewIntervalDays"`
	Sources            []Source  `json:"sources"`
	CommonFacts        []Fact    `json:"commonFacts"`
	Profiles           []Profile `json:"profiles"`
}

// Observations must come from the selected target, not the controller process.
// StorageRoots contains native host paths, not API aliases or container paths.
// An effective uid after sudo does not identify the intended application user.
type Observations struct {
	ProjectRoot  string
	DockerSocket string
	StorageRoots []string
	UID          *int
	GID          *int
}

type Defaults struct {
	Kind                   string   `json:"kind"`
	Brand                  string   `json:"brand"`
	ProjectRoot            string   `json:"projectRoot,omitempty"`
	DockerSocket           string   `json:"dockerSocket"`
	PUID                   *int     `json:"puid,omitempty"`
	PGID                   *int     `json:"pgid,omitempty"`
	ProjectRootTemplate    string   `json:"projectRootTemplate"`
	DockerSocketCandidates []string `json:"dockerSocketCandidates"`
	DaemonConfigCandidates []string `json:"daemonConfigCandidates"`
	SourceFacts            []string `json:"sourceFacts"`
	RequiresObservation    []string `json:"requiresObservation"`
}

var registry = func() Registry {
	var result Registry
	if err := json.Unmarshal(catalogJSON, &result); err != nil {
		panic("invalid embedded NAS facts catalog: " + err.Error())
	}
	return result
}()

// Catalog returns detached public metadata, without user settings or observations.
func Catalog() Registry {
	return clone(registry)
}

// Lookup normalizes brand aliases only; it never infers a brand from a path or IP.
func Lookup(brand string) (Profile, bool) {
	name := strings.ToLower(strings.TrimSpace(brand))
	for _, profile := range registry.Profiles {
		if profile.ID == name || strings.ToLower(profile.Name) == name {
			return clone(profile), true
		}
		for _, alias := range profile.Aliases {
			if strings.ToLower(alias) == name {
				return clone(profile), true
			}
		}
	}
	return Profile{}, false
}

func clone[T any](value T) T {
	raw, _ := json.Marshal(value)
	var result T
	_ = json.Unmarshal(raw, &result)
	return result
}

var (
	fnAccountRoot = regexp.MustCompile(`^/vol[1-9][0-9]*/[0-9]+(?:/docker)?$`)
	fnVolumeRoot  = regexp.MustCompile(`^/vol[1-9][0-9]*$`)
	volumeRoot    = regexp.MustCompile(`^/volume[1-9][0-9]*(?:/docker)?$`)
	zosDataRoot   = regexp.MustCompile(`^/tmp/zfsv?[0-9]+/[^/]+/[^/]+/data(?:/docker)?$`)
	qnapContainer = regexp.MustCompile(`^/share/(?:[^/]+/)?Container$`)
)

// Suggest resolves unambiguous target observations into candidate defaults. A
// path assembled here still needs the existing deployment path/permission check.
// Missing facts remain missing; in particular there is no default UID or GID.
func Suggest(brand string, observed Observations) Defaults {
	profile, ok := Lookup(brand)
	if !ok {
		profile, _ = Lookup("generic")
	}
	result := Defaults{
		Kind:  "candidate-defaults",
		Brand: profile.ID, ProjectRootTemplate: profile.ProjectRootTemplate,
		DockerSocket:           "/var/run/docker.sock",
		DockerSocketCandidates: append([]string{}, profile.DockerSockets...),
		DaemonConfigCandidates: append([]string{}, profile.DaemonConfigCandidates...),
		PUID:                   copyIdentity(observed.UID), PGID: copyIdentity(observed.GID),
		SourceFacts: []string{}, RequiresObservation: []string{},
	}
	for _, fact := range registry.CommonFacts {
		result.SourceFacts = append(result.SourceFacts, fact.ID)
	}
	for _, fact := range profile.Facts {
		result.SourceFacts = append(result.SourceFacts, fact.ID)
	}
	if socket := nativePath(observed.DockerSocket); socket != "" {
		result.DockerSocket = socket
		result.DockerSocketCandidates = appendUnique(result.DockerSocketCandidates, socket)
	} else {
		result.RequiresObservation = append(result.RequiresObservation, "dockerSocket")
	}
	result.ProjectRoot = nativePath(observed.ProjectRoot)
	if result.ProjectRoot == "" {
		result.ProjectRoot = projectRootFromStorage(profile.ID, observed)
		// A discovered storage root does not establish the child docker directory.
		result.RequiresObservation = append(result.RequiresObservation, "projectRoot")
	}
	if result.PUID == nil {
		result.RequiresObservation = append(result.RequiresObservation, "puid")
	}
	if result.PGID == nil {
		result.RequiresObservation = append(result.RequiresObservation, "pgid")
	}
	return result
}

func projectRootFromStorage(brand string, observed Observations) string {
	roots := []string{}
	for _, raw := range observed.StorageRoots {
		root := nativePath(raw)
		if root == "" {
			continue
		}
		candidate := ""
		switch brand {
		case "fnos":
			if fnAccountRoot.MatchString(root) {
				if observed.UID != nil && strings.Split(root, "/")[2] != strconv.Itoa(*observed.UID) {
					continue
				}
				candidate = dockerDirectory(root)
			} else if fnVolumeRoot.MatchString(root) && observed.UID != nil && *observed.UID > 0 {
				candidate = path.Join(root, strconv.Itoa(*observed.UID), "docker")
			}
		case "zos":
			if zosDataRoot.MatchString(root) {
				candidate = dockerDirectory(root)
			}
		case "synology", "ugos":
			if volumeRoot.MatchString(root) {
				candidate = dockerDirectory(root)
			}
		case "qnap":
			if qnapContainer.MatchString(root) {
				candidate = root
			}
		}
		if candidate != "" {
			roots = appendUnique(roots, candidate)
		}
	}
	// The observed canonical QNAP share alias takes precedence over physical aliases.
	if brand == "qnap" {
		for _, root := range roots {
			if root == "/share/Container" {
				return root
			}
		}
	}
	if len(roots) == 1 {
		return roots[0]
	}
	// Multiple storage pools have no implicit first-volume preference.
	return ""
}

func nativePath(raw string) string {
	value := strings.TrimSpace(raw)
	if !strings.HasPrefix(value, "/") || strings.ContainsAny(value, "{}[]$\x00\r\n") {
		return ""
	}
	for _, segment := range strings.Split(value, "/") {
		if segment == ".." {
			return ""
		}
	}
	value = path.Clean(value)
	if value == "/" {
		return ""
	}
	return value
}

func dockerDirectory(root string) string {
	if path.Base(root) == "docker" {
		return root
	}
	return path.Join(root, "docker")
}

func copyIdentity(value *int) *int {
	if value == nil || *value < 0 {
		return nil
	}
	result := *value
	return &result
}

func appendUnique(values []string, value string) []string {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}
