package storagediscovery

import (
	"path"
	"sort"
	"strings"

	"dockerpanel/backend/pkg/storageprobe"
)

var namedCategories = map[string]string{
	"movies": "media.movies", "movie": "media.movies", "电影": "media.movies", "影片": "media.movies",
	"tv": "media.series", "shows": "media.series", "series": "media.series", "电视剧": "media.series", "剧集": "media.series",
	"media": "media.other", "videos": "media.other", "影视": "media.other", "视频": "media.other",
	"photos": "photo", "photo": "photo", "pictures": "photo", "dcim": "photo", "照片": "photo", "相册": "photo",
	"music": "music", "音乐": "music", "audio": "music",
	"comic": "comic", "comics": "comic", "manga": "comic", "漫画": "comic",
	"novel": "novel", "novels": "novel", "ebooks": "novel", "小说": "novel", "电子书": "novel",
}

func directoryRole(p string) string {
	for _, part := range strings.Split(strings.ToLower(p), "/") {
		switch part {
		case "config", "appdata", "app_data", "database", "databases", "postgres", "mysql", "cache", "thumbnails", "thumbs":
			return "app_data"
		case "downloads", "download", "incomplete", "下载":
			return "downloads"
		case "backup", "backups", "备份", "照片备份":
			return "backup"
		case "tmp", "temp", "temporary":
			return "temporary"
		}
	}
	return "unknown"
}

func imageRepository(image string) string {
	image = strings.Split(image, "@")[0]
	last := strings.LastIndex(image, ":")
	if last > strings.LastIndex(image, "/") {
		image = image[:last]
	}
	return strings.TrimPrefix(image, "docker.io/")
}

// applicationRole requires an exact known image and a meaningful mount target;
// names and image substrings are not classification evidence.
func applicationRole(b AppBinding) (string, string) {
	repo := imageRepository(b.Image)
	if within("/config", b.AppPath) || within("/cache", b.AppPath) {
		return "app_data", "unknown"
	}
	switch repo {
	case "ghcr.io/immich-app/immich-server":
		if within("/usr/src/app/upload", b.AppPath) || within("/data", b.AppPath) {
			return "app_data", "photo"
		}
	case "jellyfin/jellyfin", "linuxserver/jellyfin", "lscr.io/linuxserver/jellyfin", "plexinc/pms-docker", "linuxserver/plex", "lscr.io/linuxserver/plex":
		if within("/media", b.AppPath) || within("/movies", b.AppPath) || within("/tv", b.AppPath) {
			return "library", "media.other"
		}
	case "deluan/navidrome":
		if within("/music", b.AppPath) {
			return "library", "music"
		}
		if within("/data", b.AppPath) {
			return "app_data", "unknown"
		}
	case "linuxserver/qbittorrent", "lscr.io/linuxserver/qbittorrent", "linuxserver/transmission", "lscr.io/linuxserver/transmission":
		if within("/downloads", b.AppPath) {
			return "downloads", "unknown"
		}
	case "postgres", "library/postgres", "mysql", "library/mysql", "mariadb", "library/mariadb":
		return "app_data", "unknown"
	}
	return "unknown", "unknown"
}

func sampleCategory(exts map[string]uint64) string {
	counts := map[string]uint64{}
	var total uint64
	for ext, n := range exts {
		total += n
		category := ""
		switch strings.TrimPrefix(strings.ToLower(ext), ".") {
		case "mkv", "mp4", "avi", "mov", "m4v", "ts":
			category = "media.other"
		case "jpg", "jpeg", "png", "heic", "raw", "cr2", "nef":
			category = "photo"
		case "mp3", "flac", "m4a", "wav", "ogg", "aac":
			category = "music"
		case "cbz", "cbr":
			category = "comic"
		case "epub", "mobi", "azw", "azw3":
			category = "novel"
		}
		if category != "" {
			counts[category] += n
		}
	}
	if total < 3 {
		return "unknown"
	}
	best := ""
	var count uint64
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if counts[k] > count {
			best = k
			count = counts[k]
		}
	}
	if count >= 3 && count*5 >= total*4 {
		return best
	}
	if len(counts) > 1 {
		return "mixed"
	}
	return "unknown"
}

func Classify(c *Candidate, exts map[string]uint64, current map[string]string) {
	c.Role = directoryRole(c.HostPath)
	c.Category = "unknown"
	c.Confidence = "unknown"
	c.Reasons = []string{}
	c.Adopted = false
	if c.Role != "unknown" {
		c.Reasons = append(c.Reasons, "directory_role:"+c.Role)
		c.Confidence = "plausible"
	}
	bindings := append([]AppBinding{}, c.AppBindings...)
	sort.Slice(bindings, func(i, j int) bool {
		return bindings[i].Image+"\x00"+bindings[i].AppPath+"\x00"+bindings[i].ContainerID < bindings[j].Image+"\x00"+bindings[j].AppPath+"\x00"+bindings[j].ContainerID
	})
	for _, b := range bindings {
		role, category := applicationRole(b)
		if role == "unknown" {
			continue
		}
		c.Reasons = append(c.Reasons, "application_mount_role:"+role)
		if role != "library" {
			c.Role = role
			c.Confidence = "strong"
		} else if c.Role == "unknown" {
			c.Role = role
			c.Confidence = "strong"
		}
		if category != "unknown" {
			if c.Category != "unknown" && c.Category != category {
				c.Category = "mixed"
			} else {
				c.Category = category
			}
		}
	}
	if category := namedCategories[strings.ToLower(path.Base(c.HostPath))]; category != "" {
		c.Reasons = append(c.Reasons, "directory_name:"+category)
		if c.Category == "unknown" || (c.Category == "media.other" && strings.HasPrefix(category, "media.")) {
			c.Category = category
		} else if c.Category != category {
			c.Reasons = append(c.Reasons, "conflicting_directory_category:"+category)
		}
		if c.Role == "unknown" {
			c.Role = "library"
			c.Confidence = "plausible"
		}
	}
	if category := sampleCategory(exts); category != "unknown" {
		c.Reasons = append(c.Reasons, "bounded_extension_sample:"+category)
		if c.Category == "unknown" {
			c.Category = category
		}
		if c.Role == "unknown" {
			c.Confidence = "plausible"
		} // samples alone do not prove a library's purpose
	}
	keys := make([]string, 0, len(current))
	for k := range current {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if libraryPathContains(current[key], c.HostPath) {
			c.Adopted = true
			c.Reasons = append(c.Reasons, "administrator_selection:"+key)
			if c.Role == "unknown" || c.Role == "library" {
				c.Role = "library"
				c.Category = key
				if key == "media" {
					c.Category = "media.other"
				}
				c.Confidence = "strong"
			}
		}
	}
	if len(c.Reasons) == 0 {
		c.Reasons = append(c.Reasons, "insufficient_evidence")
	}
}

func AddDirectory(s *Snapshot, source Source, d storageprobe.Directory) {
	if !storageprobe.ValidRelativePath(d.Path) {
		return
	}
	host := path.Join(source.Path, d.Path)
	if !within(source.Path, host) || ExcludedPath(host, Hints{}) {
		return
	}
	for _, exclusion := range source.Exclude {
		if within(path.Join(source.Path, exclusion), host) {
			return
		}
	}
	c := Candidate{ID: evidenceID(s.ID, host), HostPath: host, SourcePath: source.Path, RelativePath: d.Path, Identity: d.Identity, FileSystem: source.ExpectedMount, AccessState: "readable", AppBindings: bindingsFor(host, s.Mounts)}
	c.TradisPath, c.MappingState = MapHostPath(host, s.SelfMounts)
	c.AvailableBytes, c.TotalBytes = d.AvailableBytes, d.TotalBytes
	if d.Identity.Inode == 0 {
		c.AccessState = "metadata_only"
	}
	switch d.Reason {
	case "permission_denied", "missing", "timeout":
		c.AccessState = d.Reason
	case "directory_changed", "directory_boundary_changed":
		c.AccessState = "metadata_only"
		c.MappingState = "stale"
	case "symlink_or_not_directory", "metadata_unavailable":
		c.AccessState = "metadata_only"
	}
	Classify(&c, d.Extensions, nil)
	// A resumed directory replaces its earlier coverage observation. Keeping a
	// transient entry budget warning forever would misreport a completed retry.
	coverage := s.Coverage[:0]
	for _, issue := range s.Coverage {
		if issue.Path != host || (issue.Code != "directory_partial" && issue.Code != "directory_entries_excluded") {
			coverage = append(coverage, issue)
		}
	}
	s.Coverage = coverage
	if d.Skipped > 0 {
		s.Coverage = append(s.Coverage, Issue{Code: "directory_entries_excluded", State: "excluded", Message: "隐藏、敏感或子挂载目录已按策略跳过", Path: host})
	}
	if !d.Complete {
		s.Coverage = append(s.Coverage, Issue{Code: "directory_partial", State: "partial", Message: d.Reason, Path: host})
	}
	for i := range s.Candidates {
		if s.Candidates[i].HostPath == host {
			if s.Candidates[i].Adopted {
				c.Adopted = true
				c.Reasons = append(c.Reasons, "administrator_selection")
				if c.Role == "unknown" && s.Candidates[i].Role == "library" {
					c.Role = "library"
					c.Category = s.Candidates[i].Category
					c.Confidence = "strong"
				}
			}
			s.Candidates[i] = c
			return
		}
	}
	s.Candidates = append(s.Candidates, c)
}
