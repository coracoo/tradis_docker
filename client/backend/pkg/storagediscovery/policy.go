package storagediscovery

import (
	"path"
	"sort"
	"strings"

	"dockerpanel/backend/pkg/storageprobe"
)

var systemRoots = []string{"/proc", "/sys", "/dev", "/run", "/boot", "/etc", "/usr", "/bin", "/sbin", "/lib", "/lib64", "/var", "/root", "/home", "/tmp"}

// ExcludedPath is applied to every queued directory, not just storage roots.
func ExcludedPath(p string, h Hints) bool {
	if !strings.HasPrefix(p, "/") || path.Clean(p) == "/" {
		return true
	}
	p = path.Clean(p)
	for _, root := range systemRoots {
		if within(root, p) {
			return true
		}
	}
	for _, roots := range [][]string{h.DataRoots, h.ProjectRoots, h.BackupRoots} {
		for _, root := range roots {
			if within(root, p) {
				return true
			}
		}
	}
	for _, part := range strings.Split(p, "/") {
		lower := strings.ToLower(part)
		if strings.HasPrefix(part, ".") || strings.HasPrefix(part, "@") || strings.HasPrefix(part, "#") {
			return true
		}
		switch lower {
		case "$recycle.bin", "recycle", "recycler", "lost+found", "system volume information", "snapshots", "home", "homes":
			return true
		}
	}
	return false
}

func localFileSystem(fs string) bool {
	switch fs {
	case "ext2", "ext3", "ext4", "xfs", "btrfs", "zfs":
		return true
	}
	return false
}

func mountFor(p string, mounts []storageprobe.MountRecord) (storageprobe.MountRecord, bool) {
	var found storageprobe.MountRecord
	ok := false
	for _, m := range mounts {
		if within(m.Mountpoint, p) && (!ok || len(m.Mountpoint) > len(found.Mountpoint)) {
			found = m
			ok = true
		}
	}
	return found, ok
}

// ApplyTopology derives sources only from mount metadata and registered daemon
// binds. Rootfs data binds can qualify; the root filesystem itself never does.
func ApplyTopology(s *Snapshot, mounts []storageprobe.MountRecord, h Hints) {
	h = EffectiveHints(*s, h)
	s.Topology = append([]storageprobe.MountRecord{}, mounts...)
	s.ObserverNamespace = "daemon-proc1-mount-namespace"
	s.TopologyState = "partial" // mounted view cannot prove unmounted disks or logical pools
	s.Sources = []Source{}
	if !s.EnhancedEligible {
		return
	}
	root, rootOK := mountFor("/", mounts)
	if !rootOK || !localFileSystem(root.FSType) {
		s.EnhancedEligible = false
		s.Coverage = append(s.Coverage, Issue{Code: "host_namespace_unverified", State: "metadata_only", Message: "宿主根挂载视图未获核验，可能属于嵌套容器；不执行目录探测"})
		return
	}
	h.DataRoots = append(append([]string{}, h.DataRoots...), s.DockerRootDir)
	paths := map[string]bool{}
	for _, m := range mounts {
		if m.Mountpoint != "/" {
			paths[path.Clean(m.Mountpoint)] = true
		}
	}
	for _, m := range s.Mounts {
		if m.Type == "bind" && strings.HasPrefix(m.Source, "/") {
			paths[path.Clean(m.Source)] = true
		}
	}
	// Administrator paths are hints, requiring independent topology and bind
	// verification before use. Do not open arbitrary profile paths on rootfs.
	for _, p := range libraryLocations(h.LibraryPaths) {
		m, ok := mountFor(p, mounts)
		if ok && m.Mountpoint != "/" && !ExcludedPath(p, h) {
			paths[path.Clean(p)] = true
		}
	}
	ordered := make([]string, 0, len(paths))
	for p := range paths {
		ordered = append(ordered, p)
	}
	sort.Strings(ordered)
	for _, p := range ordered {
		if ExcludedPath(p, h) {
			s.Coverage = append(s.Coverage, Issue{Code: "scope_excluded", State: "excluded", Message: "系统、敏感或管理目录不进入自动扫描", Path: p})
			continue
		}
		if s.DockerRootDir != "" && within(p, s.DockerRootDir) {
			s.Coverage = append(s.Coverage, Issue{Code: "docker_root_parent_excluded", State: "metadata_only", Message: "此范围包含 Docker 内部存储，无法使用强制私有传播的安全挂载；仅探测已独立识别的子目录", Path: p})
			continue
		}
		m, ok := mountFor(p, mounts)
		if !ok || !localFileSystem(m.FSType) {
			s.Coverage = append(s.Coverage, Issue{Code: "metadata_only_filesystem", State: "metadata_only", Message: "网络、自动挂载或未知文件系统仅保留元信息", Path: p})
			continue
		}
		// Avoid duplicate overlapping sources unless separated by a mount boundary.
		covered := false
		for _, src := range s.Sources {
			if within(src.Path, p) {
				parentMount, _ := mountFor(src.Path, mounts)
				if parentMount.ID == m.ID {
					covered = true
					break
				}
			}
		}
		if covered {
			continue
		}
		source := Source{ID: evidenceID(s.ID, "source:"+p), Path: p, ExpectedMount: storageprobe.MountIdentity{MajorMinor: m.MajorMinor, FSType: m.FSType, Root: path.Join(m.Root, relative(m.Mountpoint, p))}, Exclude: []string{}}
		for _, child := range mounts {
			if child.Mountpoint != p && within(p, child.Mountpoint) {
				source.Exclude = append(source.Exclude, relative(p, child.Mountpoint))
			}
		}
		for _, roots := range [][]string{systemRoots, h.DataRoots, h.ProjectRoots, h.BackupRoots} {
			for _, excluded := range roots {
				if excluded != p && within(p, excluded) {
					source.Exclude = append(source.Exclude, relative(p, excluded))
				}
			}
		}
		sort.Strings(source.Exclude)
		s.Sources = append(s.Sources, source)
	}
	s.Coverage = append(s.Coverage, Issue{Code: "unmounted_storage_unknown", State: "uncovered", Message: "未挂载磁盘、厂商逻辑存储池及未证实的根文件系统目录未覆盖"})
}
