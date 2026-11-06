package composeconvert

// Public Full/Community: editable migration mount paths, without moving data.
import (
	"encoding/json"
	"errors"
	"path"
	"strings"

	"github.com/docker/docker/api/types"
)

type MountPathEdit struct {
	OriginalTarget string `json:"originalTarget"`
	Source         string `json:"source"`
	Target         string `json:"target"`
}

func absoluteMountPath(value string) bool {
	return len(value) <= 4096 && strings.HasPrefix(value, "/") && path.Clean(value) == value && !strings.ContainsAny(value, "\x00\r\n\\")
}

// ApplyMountPaths returns a detached expected configuration for conversion and
// verification. The observed source stays intact for fingerprinting and recovery.
func ApplyMountPaths(source types.ContainerJSON, edits []MountPathEdit) (types.ContainerJSON, error) {
	if len(edits) == 0 {
		return source, nil
	}
	invalid := errors.New("挂载路径无效，请填写绝对路径；数据卷名称保持不变")
	if len(edits) > 128 || source.Config == nil {
		return source, invalid
	}
	data, err := json.Marshal(source)
	if err != nil {
		return source, err
	}
	var expected types.ContainerJSON
	if err := json.Unmarshal(data, &expected); err != nil {
		return source, err
	}
	byTarget := map[string]MountPathEdit{}
	for _, edit := range edits {
		if _, exists := byTarget[edit.OriginalTarget]; exists || !absoluteMountPath(edit.Target) {
			return source, invalid
		}
		byTarget[edit.OriginalTarget] = edit
	}
	seen := map[string]bool{}
	if expected.HostConfig != nil {
		for _, edit := range edits {
			if _, exists := expected.HostConfig.Tmpfs[edit.Target]; exists && edit.Target != edit.OriginalTarget {
				return source, invalid
			}
		}
	}
	declared := map[string]struct{}{}
	for target := range expected.Config.Volumes {
		if edit, ok := byTarget[target]; ok {
			target = edit.Target
		}
		declared[target] = struct{}{}
	}
	for index := range expected.Mounts {
		mount := &expected.Mounts[index]
		if edit, ok := byTarget[mount.Destination]; ok {
			switch mount.Type {
			case "bind":
				if !absoluteMountPath(edit.Source) {
					return source, invalid
				}
				mount.Source = edit.Source
			case "volume":
				if edit.Source != mount.Name {
					return source, invalid
				}
			default:
				return source, invalid
			}
			delete(byTarget, mount.Destination)
			mount.Destination = edit.Target
		}
		if seen[mount.Destination] {
			return source, invalid
		}
		seen[mount.Destination] = true
	}
	if len(byTarget) > 0 {
		return source, invalid
	}
	expected.Config.Volumes = declared
	return expected, nil
}
