package storagediscovery

import (
	"path"
	"sort"
	"strings"

	"dockerpanel/backend/pkg/storageprobe"
)

// within is lexical only: it authorizes no filesystem access or symlink traversal.
func within(root, target string) bool {
	if !strings.HasPrefix(root, "/") || !strings.HasPrefix(target, "/") {
		return false
	}
	root, target = path.Clean(root), path.Clean(target)
	return root == "/" || target == root || strings.HasPrefix(target, root+"/")
}

func relative(root, target string) string {
	if root == target {
		return "."
	}
	return strings.TrimPrefix(strings.TrimPrefix(target, strings.TrimSuffix(root, "/")), "/")
}

// MapHostPath chooses the most specific host bind, then verifies its entire
// destination route against every mount type. A volume can shadow a bind too.
// Multiple aliases remain in SelfMounts; one deterministic visible alias is shown.
func MapHostPath(host string, mounts []Mount) (string, string) {
	var candidates []Mount
	for _, m := range mounts {
		if m.Type == "bind" && within(m.Source, host) && strings.HasPrefix(m.Destination, "/") {
			candidates = append(candidates, m)
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		if len(candidates[i].Source) != len(candidates[j].Source) {
			return len(candidates[i].Source) > len(candidates[j].Source)
		}
		return candidates[i].Destination < candidates[j].Destination
	})
	shadowed := false
	for _, m := range candidates {
		dest := path.Join(m.Destination, relative(m.Source, host))
		blocked := false
		for _, child := range mounts {
			if child.Destination != m.Destination && within(m.Destination, child.Destination) && within(child.Destination, dest) {
				blocked = true
				break
			}
		}
		if !blocked {
			return dest, "verified"
		}
		shadowed = true
	}
	if shadowed {
		return "", "shadowed"
	}
	return "", "not_visible"
}

// MapContainerPath reverses only the most specific destination mount. A nested
// volume or tmpfs invalidates the parent bind translation for that pathname.
func MapContainerPath(containerPath string, mounts []Mount) (string, string) {
	if !strings.HasPrefix(containerPath, "/") {
		return "", "unverified"
	}
	containerPath = path.Clean(containerPath)
	var selected *Mount
	ambiguous := false
	for i := range mounts {
		m := &mounts[i]
		if !within(m.Destination, containerPath) {
			continue
		}
		if selected == nil || len(m.Destination) > len(selected.Destination) {
			selected = m
			ambiguous = false
		} else if len(m.Destination) == len(selected.Destination) {
			ambiguous = true
		}
	}
	if selected == nil {
		return "", "not_visible"
	}
	if ambiguous || selected.Type != "bind" || !strings.HasPrefix(selected.Source, "/") {
		return "", "shadowed"
	}
	return path.Join(selected.Source, relative(selected.Destination, containerPath)), "verified"
}

// EffectiveHints conservatively keeps caller paths and also translates paths
// which are container-side settings into actual host exclusions. Descendant
// binds are included even when the configured parent has no host mapping.
func EffectiveHints(s Snapshot, h Hints) Hints {
	expand := func(roots []string) []string {
		set := map[string]bool{}
		for _, root := range roots {
			if !strings.HasPrefix(root, "/") {
				continue
			}
			root = path.Clean(root)
			set[root] = true
			if host, state := MapContainerPath(root, s.SelfMounts); state == "verified" {
				set[host] = true
			}
			for _, m := range s.SelfMounts {
				if m.Type == "bind" && within(root, m.Destination) && strings.HasPrefix(m.Source, "/") {
					if host, state := MapContainerPath(m.Destination, s.SelfMounts); state == "verified" {
						set[host] = true
					}
				}
			}
		}
		result := make([]string, 0, len(set))
		for p := range set {
			result = append(result, p)
		}
		sort.Strings(result)
		return result
	}
	h.DataRoots = expand(h.DataRoots)
	h.ProjectRoots = expand(h.ProjectRoots)
	h.BackupRoots = expand(h.BackupRoots)
	return h
}

func bindingsFor(host string, mounts []Mount) []AppBinding {
	result := []AppBinding{}
	for _, m := range mounts {
		if m.Type != "bind" || !within(m.Source, host) {
			continue
		}
		b := m.Binding
		b.AppPath = path.Join(m.Destination, relative(m.Source, host))
		// Apply shadow rules within this specific container.
		blocked := false
		for _, c := range mounts {
			if c.Binding.ContainerID == b.ContainerID && c.Destination != m.Destination && within(m.Destination, c.Destination) && within(c.Destination, b.AppPath) {
				blocked = true
				break
			}
		}
		if !blocked {
			result = append(result, b)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].ContainerID+result[i].AppPath < result[j].ContainerID+result[j].AppPath
	})
	return result
}

// FileSystemRelation is evidence only. It does not imply writable access,
// independent capacity, or that a rename across mounts would be atomic.
func FileSystemRelation(a, b storageprobe.MountIdentity, observationA, observationB string) string {
	if observationA == "" || observationA != observationB {
		return "unknown"
	}
	if a.MajorMinor == "" || b.MajorMinor == "" || a.FSType == "" || b.FSType == "" {
		return "unknown"
	}
	if a.MajorMinor != b.MajorMinor || a.FSType != b.FSType {
		return "evidence_different"
	}
	if a.Root == "" || b.Root == "" || a.Root != b.Root {
		return "unknown" // Do not equate different subvolume/bind roots.
	}
	return "evidence_same"
}
