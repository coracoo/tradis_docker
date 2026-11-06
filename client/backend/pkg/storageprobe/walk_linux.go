//go:build linux

package storageprobe

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const sourceTarget = "/source"
const metadataTarget = "/metadata/mountinfo"

// Execute may only read fixed mount metadata and directory entries/stat metadata.
// Ordinary files, including symlink targets, are never opened.
func Execute(ctx context.Context, req Request) Result {
	result := Result{Version: Version, Operation: req.Operation, SourceID: req.SourceID, State: "rejected"}
	reject := func(reason string) Result {
		result.Reason = reason
		result.Directories = nil
		result.Queue = nil
		result.Identity = nil
		return result
	}
	if err := req.Validate(); err != nil {
		return reject(err.Error())
	}
	self, err := readMounts("/proc/self/mountinfo")
	if err != nil {
		return reject(mountReadFailure("probe", err))
	}
	if !readonlyMount(self, metadataTarget) {
		return reject("metadata_not_readonly")
	}
	host, err := readMounts(metadataTarget)
	if err != nil {
		return reject(mountReadFailure("host", err))
	}
	if req.Operation == Topology {
		result.State = "completed"
		result.Mounts = host
		result.TopologyHash = ComputeTopologyHash(host, "/", nil)
		return result
	}
	result.TopologyHash = ComputeTopologyHash(host, req.SourcePath, req.TopologyExclusions)
	if result.TopologyHash != req.TopologyHash {
		return reject("topology_changed")
	}
	if !verifiedSourceMount(self, req.ExpectedMount) {
		return reject("source_mount_not_verified")
	}
	if !verifiedHostMount(host, req) {
		return reject("host_source_not_verified")
	}
	// Independently derive every descendant mount exclusion; caller omission must
	// not reveal the underlying directory hidden by a non-recursive bind.
	for _, m := range host {
		if m.Mountpoint != req.SourcePath && withinPath(m.Mountpoint, req.SourcePath) {
			req.Exclude = append(req.Exclude, strings.TrimPrefix(m.Mountpoint, req.SourcePath+"/"))
		}
	}
	for _, root := range req.TopologyExclusions {
		if withinPath(root, req.SourcePath) {
			req.Exclude = append(req.Exclude, strings.TrimPrefix(root, req.SourcePath+"/"))
		}
	}
	fd, err := unix.Open(sourceTarget, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return reject(accessReason(err))
	}
	defer unix.Close(fd)
	var fs unix.Statfs_t
	if unix.Fstatfs(fd, &fs) != nil || fs.Flags&unix.ST_RDONLY == 0 {
		return reject("source_not_readonly")
	}
	rootID, err := identityFD(fd)
	if err != nil {
		return reject("source_stat_failed")
	}
	if fmt.Sprintf("%d:%d", unix.Major(rootID.Device), unix.Minor(rootID.Device)) != req.ExpectedMount.MajorMinor {
		return reject("source_device_changed")
	}
	if req.Operation == PathIdentity {
		if excluded(req.IdentityPath, req.Exclude) || sensitivePath(req.IdentityPath) {
			return reject("path_excluded")
		}
		target, err := openDirectory(fd, req.IdentityPath)
		if err != nil {
			return reject(accessReason(err))
		}
		defer unix.Close(target)
		identity, err := identityFD(target)
		if err != nil {
			return reject("identity_unavailable")
		}
		if identity.Device != rootID.Device || (req.ExpectedIdentity != nil && identity != *req.ExpectedIdentity) {
			return reject("directory_changed")
		}
		result.Identity = &identity
		var targetFS unix.Statfs_t
		if unix.Fstatfs(target, &targetFS) == nil {
			result.Capacity = capacityForStatfs(targetFS)
		}
		result.State = "completed"
	} else {
		result = walk(ctx, fd, rootID.Device, req, result)
		if capacity := capacityForStatfs(fs); capacity != nil {
			total, available := capacity.TotalBytes, capacity.AvailableBytes
			for i := range result.Directories {
				result.Directories[i].TotalBytes = &total
				result.Directories[i].AvailableBytes = &available
			}
		}
	}
	current, err := readMounts(metadataTarget)
	if err != nil || ComputeTopologyHash(current, req.SourcePath, req.TopologyExclusions) != req.TopologyHash {
		result.State = "rejected"
		return reject("topology_changed")
	}
	return result
}

// Surface capability gaps without returning paths, raw mount sources, options
// or arbitrary operating-system error text to the caller.
func mountReadFailure(view string, err error) string {
	prefix := view + "_mountinfo_"
	switch {
	case errors.Is(err, unix.EACCES), errors.Is(err, unix.EPERM):
		return prefix + "access_denied"
	case errors.Is(err, unix.ENOENT):
		return prefix + "missing"
	case err.Error() == "invalid_mountinfo":
		return prefix + "invalid"
	case err.Error() == "mountinfo_limit":
		return prefix + "limit"
	default:
		return prefix + "unavailable"
	}
}

func readMounts(filename string) ([]MountRecord, error) {
	fd, err := unix.Open(filename, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), "mountinfo")
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxMountinfoBytes+1))
	if err != nil {
		return nil, err
	}
	return ParseMountinfo(data)
}

func readonlyMount(mounts []MountRecord, target string) bool {
	for _, m := range mounts {
		if m.Mountpoint == target {
			return m.ReadOnly
		}
	}
	return false
}

func verifiedSourceMount(mounts []MountRecord, want MountIdentity) bool {
	found := false
	for _, m := range mounts {
		if m.Mountpoint == sourceTarget {
			if found || !m.ReadOnly || m.MajorMinor != want.MajorMinor || m.Root != want.Root || m.FSType != want.FSType {
				return false
			}
			found = true
		}
		if m.Mountpoint != sourceTarget && withinPath(m.Mountpoint, sourceTarget) {
			return false
		}
	}
	return found
}

func verifiedHostMount(mounts []MountRecord, req Request) bool {
	chosen, err := CoveringMount(req.SourcePath, mounts)
	if err != nil {
		return false
	}
	rel := strings.TrimPrefix(strings.TrimPrefix(req.SourcePath, chosen.Mountpoint), "/")
	root := path.Join(chosen.Root, rel)
	return chosen.MajorMinor == req.ExpectedMount.MajorMinor && chosen.FSType == req.ExpectedMount.FSType && root == req.ExpectedMount.Root
}

func capacityForStatfs(fs unix.Statfs_t) *Capacity {
	size := fs.Frsize
	if size <= 0 {
		size = fs.Bsize
	}
	return capacityFromBlocks(size, fs.Blocks, fs.Bavail)
}

func capacityFromBlocks(blockSize int64, blocks, available uint64) *Capacity {
	if blockSize <= 0 || blocks > (1<<53-1)/uint64(blockSize) || available > blocks {
		return nil
	}
	c := &Capacity{TotalBytes: blocks * uint64(blockSize), AvailableBytes: available * uint64(blockSize)}
	if !c.Valid() {
		return nil
	}
	return c
}

func identityFD(fd int) (Identity, error) {
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		return Identity{}, err
	}
	return Identity{Device: uint64(stat.Dev), Inode: stat.Ino, CTimeSec: stat.Ctim.Sec, CTimeNsec: stat.Ctim.Nsec}, nil
}

// Every component is resolved relative to an already-open directory FD. No
// pathname check is relied upon as a substitute for kernel no-follow handling.
func openDirectory(rootFD int, relative string) (int, error) {
	if !ValidRelativePath(relative) {
		return -1, errors.New("invalid_relative_path")
	}
	fd, err := unix.Openat(rootFD, ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, err
	}
	if relative == "." {
		return fd, nil
	}
	for _, component := range strings.Split(relative, "/") {
		next, err := unix.Openat(fd, component, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		unix.Close(fd)
		if err != nil {
			return -1, err
		}
		fd = next
	}
	return fd, nil
}

func excluded(p string, roots []string) bool {
	for _, root := range roots {
		if p == root || strings.HasPrefix(p, root+"/") {
			return true
		}
	}
	return false
}

func sensitivePath(p string) bool {
	for _, part := range strings.Split(p, "/") {
		if part != "." && (strings.HasPrefix(part, ".") || strings.HasPrefix(part, "@") || strings.HasPrefix(part, "#")) {
			return true
		}
		switch strings.ToLower(part) {
		case "home", "homes", "recycle", "recycler", "snapshots", "$recycle.bin", "lost+found", "system volume information":
			return true
		}
	}
	return false
}

func walk(ctx context.Context, rootFD int, device uint64, req Request, result Result) Result {
	deadline := time.Now().Add(25 * time.Second)
	queue := append([]WorkItem(nil), req.Queue...)
	seen := make(map[string]bool, len(queue))
	for _, w := range queue {
		seen[w.Path] = true
	}
	entries := 0
	result.State = "completed"
	for len(queue) > 0 && len(result.Directories) < MaxDirectories && entries < MaxEntries && ctx.Err() == nil && time.Now().Before(deadline) {
		item := queue[0]
		queue = queue[1:]
		if excluded(item.Path, req.Exclude) || sensitivePath(item.Path) {
			result.State = "partial"
			result.Reason = "excluded_directories"
			continue
		}
		fd, err := openDirectory(rootFD, item.Path)
		if err != nil {
			result.Directories = append(result.Directories, Directory{Path: item.Path, Reason: accessReason(err)})
			result.State = "partial"
			continue
		}
		identity, err := identityFD(fd)
		if err != nil || identity.Device != device {
			unix.Close(fd)
			result.Directories = append(result.Directories, Directory{Path: item.Path, Reason: "directory_boundary_changed"})
			result.State = "partial"
			continue
		}
		if item.Expected != nil && identity != *item.Expected {
			unix.Close(fd)
			result.Directories = append(result.Directories, Directory{Path: item.Path, Identity: identity, Reason: "directory_changed"})
			result.State = "partial"
			continue
		}
		d := Directory{Path: item.Path, Identity: identity, Extensions: map[string]uint64{}}
		f := os.NewFile(uintptr(fd), "directory")
		samples := 0
		for entries < MaxEntries && ctx.Err() == nil && time.Now().Before(deadline) {
			batchSize := 128
			if remaining := MaxEntries - entries; remaining < batchSize {
				batchSize = remaining
			}
			batch, readErr := f.Readdirnames(batchSize)
			for _, name := range batch {
				entries++
				rel := path.Join(item.Path, name)
				if excluded(rel, req.Exclude) || sensitivePath(rel) {
					d.Skipped++
					continue
				}
				var stat unix.Stat_t
				if err := unix.Fstatat(fd, name, &stat, unix.AT_SYMLINK_NOFOLLOW); err != nil {
					d.Other++
					d.Reason = "entry_metadata_unavailable"
					continue
				}
				switch stat.Mode & unix.S_IFMT {
				case unix.S_IFDIR:
					d.Directories++
					if stat.Dev != device {
						d.Reason = "directory_boundary_changed"
						continue
					}
					if strings.Count(rel, "/") >= MaxDepth {
						d.Reason = "depth_limit"
						continue
					}
					if !seen[rel] {
						if len(queue) >= MaxQueue {
							d.Reason = "queue_limit"
							continue
						}
						childID := Identity{Device: uint64(stat.Dev), Inode: stat.Ino, CTimeSec: stat.Ctim.Sec, CTimeNsec: stat.Ctim.Nsec}
						queue = append(queue, WorkItem{Path: rel, Expected: &childID})
						seen[rel] = true
					}
				case unix.S_IFREG:
					d.Files++
					if samples < MaxSamples {
						ext := safeExtension(name)
						d.Extensions[ext]++
						samples++
					}
				case unix.S_IFLNK:
					d.Symlinks++
				default:
					d.Other++
				}
			}
			if readErr == io.EOF {
				d.Complete = d.Reason == ""
				break
			}
			if readErr != nil {
				d.Reason = accessReason(readErr)
				break
			}
		}
		after, statErr := identityFD(fd)
		f.Close()
		if statErr != nil || after != identity {
			d.Complete = false
			d.Reason = "directory_changed"
		}
		if !d.Complete {
			if d.Reason == "" {
				d.Reason = "entry_budget"
			}
			// Resume directories by identity and fresh enumeration, never by an
			// unstable readdir offset. Huge directories eventually report a
			// permanent coverage gap instead of retrying indefinitely.
			if d.Reason == "entry_budget" && item.Attempts < 2 && len(queue) < MaxQueue {
				queue = append(queue, WorkItem{Path: item.Path, Expected: &identity, Attempts: item.Attempts + 1})
			} else if d.Reason == "entry_budget" && item.Attempts >= 2 {
				d.Reason = "directory_budget_exhausted"
			}
			result.State = "partial"
			result.Reason = d.Reason
		}
		result.Directories = append(result.Directories, d)
	}
	result.Queue = queue
	if len(queue) > 0 {
		result.State = "partial"
		if result.Reason == "" {
			result.Reason = "slice_budget"
		}
	}
	return result
}

func safeExtension(name string) string {
	ext := strings.ToLower(path.Ext(name))
	switch ext {
	case ".mkv", ".mp4", ".avi", ".mov", ".wmv", ".m4v", ".ts", ".webm", ".iso", ".srt", ".ass", ".nfo", ".jpg", ".jpeg", ".png", ".gif", ".webp", ".heic", ".heif", ".raw", ".cr2", ".nef", ".dng", ".mp3", ".flac", ".aac", ".m4a", ".ogg", ".wav", ".ape", ".cbz", ".cbr", ".epub", ".mobi", ".azw", ".azw3", ".pdf", ".txt", ".sqlite", ".db", ".part", ".torrent", ".zip", ".tar", ".gz":
		return ext
	default:
		return "other"
	}
}

func accessReason(err error) string {
	switch {
	case errors.Is(err, unix.EACCES), errors.Is(err, unix.EPERM):
		return "permission_denied"
	case errors.Is(err, unix.ENOENT):
		return "missing"
	case errors.Is(err, unix.ELOOP), errors.Is(err, unix.ENOTDIR):
		return "symlink_or_not_directory"
	default:
		return "metadata_unavailable"
	}
}
