// Package storageprobe is the public, fixed-purpose read-only storage protocol.
// It has no Docker, database, network or application initialization dependency.
package storageprobe

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const (
	Version           = "1"
	ProtocolLabel     = "io.tradis.storage-probe.protocol"
	Entrypoint        = "/tradis-storage-probe"
	Topology          = "topology"
	DirectoryMetadata = "directory-metadata"
	PathIdentity      = "path-identity"
	MaxRequestBytes   = 256 << 10
	MaxResultBytes    = 8 << 20
	MaxMountinfoBytes = 2 << 20
	MaxDirectories    = 200
	MaxQueue          = 2000
	MaxEntries        = 20000
	MaxSamples        = 256
	MaxDepth          = 32
)

// Recognize a Linux nsfs identity, not a directory. Keep
// these mounts as boundaries; they can never become a source for file access.
var namespaceMountRoot = regexp.MustCompile(`^(net|mnt|uts|ipc|user|pid|cgroup|time)(_for_children)?:\[[0-9]+\]$`)

type MountIdentity struct {
	MajorMinor string `json:"majorMinor"`
	FSType     string `json:"fsType"`
	Root       string `json:"root"`
}

type MountRecord struct {
	ID         int    `json:"id"`
	ParentID   int    `json:"parentId"`
	MajorMinor string `json:"majorMinor"`
	Root       string `json:"root"`
	Mountpoint string `json:"mountpoint"`
	FSType     string `json:"fsType"`
	Source     string `json:"source,omitempty"`
	ReadOnly   bool   `json:"readOnly"`
}

// VisibleMountStack resolves same-path overmounts using one complete parent
// chain, never row order or the numerical ordering of mount IDs.
func VisibleMountStack(stack []MountRecord) (MountRecord, bool) {
	// Linux can represent the root of a mount tree as its own parent.
	if len(stack) == 1 && stack[0].ID > 0 && stack[0].ParentID == stack[0].ID && stack[0].Mountpoint == "/" {
		return stack[0], true
	}
	byID, parents := map[int]MountRecord{}, map[int]bool{}
	for _, mount := range stack {
		if mount.ID <= 0 || mount.Mountpoint != stack[0].Mountpoint {
			return MountRecord{}, false
		}
		if _, duplicate := byID[mount.ID]; duplicate {
			return MountRecord{}, false
		}
		byID[mount.ID], parents[mount.ParentID] = mount, true
	}
	var top MountRecord
	leaves := 0
	for _, mount := range stack {
		if !parents[mount.ID] {
			top, leaves = mount, leaves+1
		}
	}
	if leaves != 1 {
		return MountRecord{}, false
	}
	current, seen := top, map[int]bool{}
	for !seen[current.ID] {
		seen[current.ID] = true
		parent, exists := byID[current.ParentID]
		if !exists {
			return top, len(seen) == len(stack)
		}
		current = parent
	}
	return MountRecord{}, false
}

// CoveringMount resolves only the deepest covering mountpoint. Its result is
// evidence for subsequent bind identity checks, never authorization by itself.
func CoveringMount(source string, mounts []MountRecord) (MountRecord, error) {
	var stack []MountRecord
	longest := -1
	for _, mount := range mounts {
		if !withinPath(source, mount.Mountpoint) {
			continue
		}
		if len(mount.Mountpoint) > longest {
			stack, longest = []MountRecord{mount}, len(mount.Mountpoint)
		} else if len(mount.Mountpoint) == longest {
			stack = append(stack, mount)
		}
	}
	if len(stack) == 0 {
		return MountRecord{}, errors.New("path_mount_unavailable")
	}
	mount, ok := VisibleMountStack(stack)
	if !ok {
		return MountRecord{}, errors.New("ambiguous_path_mount_view")
	}
	return mount, nil
}

type Identity struct {
	Device    uint64 `json:"device"`
	Inode     uint64 `json:"inode"`
	CTimeSec  int64  `json:"ctimeSec"`
	CTimeNsec int64  `json:"ctimeNsec"`
}

type WorkItem struct {
	Path     string    `json:"path"`
	Expected *Identity `json:"expected,omitempty"`
	// Attempts bounds re-enumeration after a time/entry budget interruption.
	Attempts int `json:"attempts,omitempty"`
}

type Request struct {
	Version   string `json:"version"`
	Operation string `json:"operation"`
	SourceID  string `json:"sourceId,omitempty"`
	// SourcePath is used only against mountinfo, never as an open() target.
	SourcePath         string        `json:"sourcePath,omitempty"`
	ExpectedMount      MountIdentity `json:"expectedMount,omitempty"`
	TopologyHash       string        `json:"topologyHash,omitempty"`
	TopologyExclusions []string      `json:"topologyExclusions,omitempty"`
	Exclude            []string      `json:"exclude,omitempty"`
	Queue              []WorkItem    `json:"queue,omitempty"`
	IdentityPath       string        `json:"identityPath,omitempty"`
	ExpectedIdentity   *Identity     `json:"expectedIdentity,omitempty"`
}

type Directory struct {
	Path           string            `json:"path"`
	Identity       Identity          `json:"identity"`
	Directories    uint64            `json:"directories"`
	Files          uint64            `json:"files"`
	Symlinks       uint64            `json:"symlinks"`
	Other          uint64            `json:"other"`
	Skipped        uint64            `json:"skipped"`
	AvailableBytes *uint64           `json:"availableBytes,omitempty"`
	TotalBytes     *uint64           `json:"totalBytes,omitempty"`
	Extensions     map[string]uint64 `json:"extensions"`
	Complete       bool              `json:"complete"`
	Reason         string            `json:"reason,omitempty"`
}

// Public readonly metadata, optional for older probes. This does not expand
// admitted paths or perform a directory walk.
type Capacity struct {
	TotalBytes     uint64 `json:"totalBytes"`
	AvailableBytes uint64 `json:"availableBytes"`
}

func (c Capacity) Valid() bool {
	return c.TotalBytes > 0 && c.TotalBytes <= 1<<53-1 && c.AvailableBytes <= c.TotalBytes
}

type Result struct {
	Capacity     *Capacity     `json:"capacity,omitempty"`
	Version      string        `json:"version"`
	Operation    string        `json:"operation"`
	SourceID     string        `json:"sourceId,omitempty"`
	State        string        `json:"state"`
	Reason       string        `json:"reason,omitempty"`
	TopologyHash string        `json:"topologyHash,omitempty"`
	Mounts       []MountRecord `json:"mounts,omitempty"`
	Directories  []Directory   `json:"directories,omitempty"`
	Queue        []WorkItem    `json:"queue,omitempty"`
	Identity     *Identity     `json:"identity,omitempty"`
}

func ValidRelativePath(p string) bool {
	return p != "" && len(p) <= 4096 && !strings.ContainsAny(p, "\x00\\\r\n") && !path.IsAbs(p) && path.Clean(p) == p && p != ".." && !strings.HasPrefix(p, "../")
}

func (r Request) Validate() error {
	if r.Version != Version {
		return errors.New("unsupported_protocol")
	}
	if r.Operation == Topology {
		if r.SourceID != "" || r.SourcePath != "" || len(r.TopologyExclusions) != 0 || len(r.Queue) != 0 || len(r.Exclude) != 0 || r.IdentityPath != "" || r.ExpectedIdentity != nil || r.TopologyHash != "" || r.ExpectedMount != (MountIdentity{}) {
			return errors.New("invalid_topology_request")
		}
		return nil
	}
	if r.Operation != DirectoryMetadata && r.Operation != PathIdentity {
		return errors.New("unsupported_operation")
	}
	if r.SourceID == "" || len(r.SourceID) > 128 || len(r.TopologyHash) != 64 || r.ExpectedMount.MajorMinor == "" || r.ExpectedMount.FSType == "" || !path.IsAbs(r.ExpectedMount.Root) || !path.IsAbs(r.SourcePath) || path.Clean(r.SourcePath) != r.SourcePath || r.SourcePath == "/" {
		return errors.New("missing_source_identity")
	}
	if len(r.Exclude) > MaxQueue || len(r.Queue) > MaxQueue {
		return errors.New("request_limit")
	}
	if len(r.TopologyExclusions) > 64 {
		return errors.New("request_limit")
	}
	for _, p := range r.TopologyExclusions {
		if !path.IsAbs(p) || path.Clean(p) != p || p == "/" || withinPath(r.SourcePath, p) {
			return errors.New("invalid_topology_exclusion")
		}
	}
	for _, p := range r.Exclude {
		if !ValidRelativePath(p) || p == "." {
			return errors.New("invalid_exclusion")
		}
	}
	for _, item := range r.Queue {
		if !ValidRelativePath(item.Path) || item.Attempts < 0 || item.Attempts > 2 {
			return errors.New("invalid_queue_path")
		}
	}
	if r.Operation == PathIdentity && (!ValidRelativePath(r.IdentityPath) || len(r.Queue) != 0) {
		return errors.New("invalid_identity_path")
	}
	if r.Operation == DirectoryMetadata && (len(r.Queue) == 0 || r.IdentityPath != "" || r.ExpectedIdentity != nil) {
		return errors.New("invalid_directory_request")
	}
	return nil
}

func DecodeRequest(reader io.Reader) (Request, error) {
	var req Request
	if err := decodeBounded(reader, MaxRequestBytes, &req); err != nil {
		return req, err
	}
	return req, req.Validate()
}

func DecodeResult(reader io.Reader) (Result, error) {
	var result Result
	if err := decodeBounded(reader, MaxResultBytes, &result); err != nil {
		return result, err
	}
	if result.Version != Version || (result.State != "completed" && result.State != "partial" && result.State != "rejected") || len(result.Directories) > MaxDirectories || len(result.Queue) > MaxQueue {
		return result, errors.New("invalid_probe_result")
	}
	for _, d := range result.Directories {
		if !ValidRelativePath(d.Path) || len(d.Extensions) > MaxSamples {
			return Result{}, errors.New("invalid_probe_directory")
		}
	}
	for _, item := range result.Queue {
		if !ValidRelativePath(item.Path) {
			return Result{}, errors.New("invalid_probe_queue")
		}
	}
	return result, nil
}

func decodeBounded(reader io.Reader, limit int64, value any) error {
	data, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return errors.New("protocol_read_failed")
	}
	if int64(len(data)) > limit {
		return errors.New("protocol_limit")
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(value); err != nil {
		return errors.New("invalid_protocol_json")
	}
	var trailing any
	if err := d.Decode(&trailing); err != io.EOF {
		return errors.New("trailing_protocol_data")
	}
	return nil
}

// Public probe metadata. Retain only credential-free network export names for
// explicit path identity checks. Options and local source names stay private.
func NetworkMountSource(fs, source string) string {
	if source == "" || len(source) > 2048 || strings.ContainsAny(source, "@\\") {
		return ""
	}
	for _, c := range source {
		if c < 32 || c == 127 {
			return ""
		}
	}
	switch fs {
	case "nfs", "nfs4":
		if i := strings.Index(source, ":/"); i > 0 {
			host := source[:i]
			if !strings.ContainsAny(host, "/ \t") && (!strings.Contains(host, ":") || net.ParseIP(strings.Trim(host, "[]")) != nil) {
				return source
			}
		}
	case "cifs", "smb3":
		if strings.HasPrefix(source, "//") {
			if i := strings.Index(source[2:], "/"); i > 0 && i+3 < len(source) {
				return source
			}
		}
	}
	return ""
}

// Optional fields and super options may contain credentials and are discarded.
func ParseMountinfo(data []byte) ([]MountRecord, error) {
	if len(data) > MaxMountinfoBytes {
		return nil, errors.New("mountinfo_limit")
	}
	var records []MountRecord
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 4096), 65536)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		sep := -1
		for i, f := range fields {
			if f == "-" {
				sep = i
				break
			}
		}
		if len(fields) < 10 || sep < 6 || len(fields) < sep+4 {
			return nil, errors.New("invalid_mountinfo")
		}
		id, e1 := strconv.Atoi(fields[0])
		parent, e2 := strconv.Atoi(fields[1])
		if e1 != nil || e2 != nil {
			return nil, errors.New("invalid_mountinfo")
		}
		root, e1 := unescapeMount(fields[3])
		point, e2 := unescapeMount(fields[4])
		validRoot := path.IsAbs(root) || (fields[sep+1] == "nsfs" && namespaceMountRoot.MatchString(root))
		if e1 != nil || e2 != nil || !validRoot || !path.IsAbs(point) {
			return nil, errors.New("invalid_mountinfo")
		}
		source, _ := unescapeMount(fields[sep+2])
		records = append(records, MountRecord{ID: id, ParentID: parent, MajorMinor: fields[2], Root: root, Mountpoint: point, FSType: fields[sep+1], Source: NetworkMountSource(fields[sep+1], source), ReadOnly: hasOption(fields[5], "ro")})
		if len(records) > 8192 {
			return nil, errors.New("mountinfo_limit")
		}
	}
	if scanner.Err() != nil {
		return nil, errors.New("invalid_mountinfo")
	}
	return records, nil
}

func unescapeMount(s string) (string, error) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' {
			b.WriteByte(s[i])
			continue
		}
		if i+3 >= len(s) {
			return "", errors.New("invalid_mount_escape")
		}
		switch s[i+1 : i+4] {
		case "040":
			b.WriteByte(' ')
		case "011":
			b.WriteByte('\t')
		case "012":
			b.WriteByte('\n')
		case "134":
			b.WriteByte('\\')
		default:
			return "", errors.New("invalid_mount_escape")
		}
		i += 3
	}
	return b.String(), nil
}

func hasOption(options, want string) bool {
	for _, o := range strings.Split(options, ",") {
		if o == want {
			return true
		}
	}
	return false
}

func withinPath(p, root string) bool {
	return p == root || root == "/" || strings.HasPrefix(p, root+"/")
}

// ComputeTopologyHash binds an observation to the whole covering stack and all child
// mounts in its scope. Excluding the daemon's private data root avoids treating
// this probe's own overlay mount as a NAS topology change.
func ComputeTopologyHash(mounts []MountRecord, source string, excludedRoots []string) string {
	var selected []MountRecord
	var covering []MountRecord
	for i := range mounts {
		m := mounts[i]
		if withinPath(source, m.Mountpoint) {
			if len(covering) == 0 || len(m.Mountpoint) > len(covering[0].Mountpoint) {
				covering = []MountRecord{m}
			} else if m.Mountpoint == covering[0].Mountpoint {
				covering = append(covering, m)
			}
		}
		if !withinPath(m.Mountpoint, source) {
			continue
		}
		skip := false
		for _, root := range excludedRoots {
			if withinPath(m.Mountpoint, root) {
				skip = true
				break
			}
		}
		if !skip {
			selected = append(selected, m)
		}
	}
	if len(covering) > 0 && covering[0].Mountpoint != source {
		selected = append(selected, covering...)
	}
	sort.Slice(selected, func(i, j int) bool {
		if selected[i].Mountpoint == selected[j].Mountpoint {
			return selected[i].ID < selected[j].ID
		}
		return selected[i].Mountpoint < selected[j].Mountpoint
	})
	data, _ := json.Marshal(selected)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
