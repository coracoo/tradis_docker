package storagediscovery

import (
	"path"
	"slices"
	"sort"
	"strings"

	"dockerpanel/backend/pkg/deployment"
)

func (c Candidate) ProjectionCategory() string {
	if c.Role != "library" {
		return ""
	}
	if strings.HasPrefix(c.Category, "media.") {
		return "media"
	}
	switch c.Category {
	case "photo", "music", "comic", "novel":
		return c.Category
	}
	return ""
}

func BuildPlan(s Snapshot, current map[string]string, baseProfileHash string) Plan {
	p := Plan{ID: newID(), SnapshotID: s.ID, BaseProfileHash: baseProfileHash, CurrentPaths: map[string]string{}, Candidates: append([]Candidate{}, s.Candidates...), Coverage: append([]Issue{}, s.Coverage...)}
	for k, v := range current {
		p.CurrentPaths[k] = v
	}
	childCategories := map[string]map[string]bool{}
	for _, child := range s.Candidates {
		category := child.ProjectionCategory()
		if category == "" {
			continue
		}
		for parent := path.Dir(child.HostPath); parent != "." && parent != "/"; parent = path.Dir(parent) {
			if childCategories[parent] == nil {
				childCategories[parent] = map[string]bool{}
			}
			childCategories[parent][category] = true
		}
	}
	for i := range p.Candidates {
		c := &p.Candidates[i]
		c.Reasons = append([]string{}, c.Reasons...)
		c.Adopted = false
		for _, v := range current {
			if libraryPathContains(v, c.HostPath) {
				c.Adopted = true
			}
		}
		// A parent with independently classified, different library kinds is a
		// mixed container, not a broader replacement for one of its children.
		if !c.Adopted && c.Role == "library" {
			if len(childCategories[c.HostPath]) > 1 {
				c.Category = "mixed"
				c.Reasons = append(c.Reasons, "child_library_categories:mixed")
			}
		}
	}
	sort.Slice(p.Candidates, func(i, j int) bool { return p.Candidates[i].HostPath < p.Candidates[j].HostPath })
	return p
}

func libraryPathContains(locations, candidate string) bool {
	return slices.Contains(deployment.SplitLibraryPaths(locations), path.Clean(candidate))
}

func libraryLocations(libraries map[string]string) []string {
	paths := []string{}
	for _, locations := range libraries {
		paths = append(paths, deployment.SplitLibraryPaths(locations)...)
	}
	sort.Strings(paths)
	return slices.Compact(paths)
}
