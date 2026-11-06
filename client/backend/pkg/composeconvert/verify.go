package composeconvert

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
)

// ReplacementMatches checks the critical configuration after Compose creation.
// It deliberately ignores Docker-generated IDs, paths, labels and address leases.
func ReplacementMatches(before, after types.ContainerJSON) bool {
	if before.Config == nil || after.Config == nil || before.HostConfig == nil || after.HostConfig == nil || before.Image != after.Image {
		return false
	}
	a, b := before.Config, after.Config
	if !sameStrings(a.Env, b.Env) || !slices.Equal(a.Cmd, b.Cmd) || !slices.Equal(a.Entrypoint, b.Entrypoint) || a.User != b.User || a.WorkingDir != b.WorkingDir || a.Hostname != b.Hostname || a.Domainname != b.Domainname || a.Tty != b.Tty || a.OpenStdin != b.OpenStdin || a.StopSignal != b.StopSignal || !reflect.DeepEqual(a.Healthcheck, b.Healthcheck) {
		return false
	}
	if a.StopTimeout != nil && (b.StopTimeout == nil || *a.StopTimeout != *b.StopTimeout) {
		return false
	}
	if before.HostConfig.RestartPolicy != after.HostConfig.RestartPolicy || before.HostConfig.ReadonlyRootfs != after.HostConfig.ReadonlyRootfs || before.HostConfig.Privileged != after.HostConfig.Privileged {
		return false
	}
	if !replacementHostMatches(before.HostConfig, after.HostConfig) || !replacementNetworkMatches(before, after) || !reflect.DeepEqual(a.ExposedPorts, b.ExposedPorts) {
		return false
	}
	for key, value := range a.Labels {
		if b.Labels[key] != value {
			return false
		}
	}
	if len(before.Mounts) != len(after.Mounts) {
		return false
	}
	for _, original := range before.Mounts {
		found := false
		for _, next := range after.Mounts {
			if original.Type == next.Type && original.Destination == next.Destination && original.RW == next.RW && mountSecurityMatches(original, next) && (original.Type == "volume" && original.Name == next.Name || original.Type != "volume" && original.Source == next.Source) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func mountSecurityMatches(a, b types.MountPoint) bool {
	propagation := func(m types.MountPoint) string {
		if m.Type == "bind" && m.Propagation == "" {
			return "rprivate"
		}
		return string(m.Propagation)
	}
	selinux := func(mode string) string {
		for _, option := range strings.Split(mode, ",") {
			if option == "z" || option == "Z" {
				return option
			}
		}
		return ""
	}
	return propagation(a) == propagation(b) && selinux(a.Mode) == selinux(b.Mode)
}

func replacementHostMatches(before, after *container.HostConfig) bool {
	normalize := func(host *container.HostConfig) map[string]any {
		encoded, _ := json.Marshal(host)
		value := map[string]any{}
		_ = json.Unmarshal(encoded, &value)
		// Mounts and network identity are checked separately; Compose uses long
		// syntax mounts while the source may use Binds. ConsoleSize is runtime UI.
		for _, key := range []string{"Binds", "Mounts", "NetworkMode", "ConsoleSize"} {
			delete(value, key)
		}
		for key, entry := range value {
			if entry == nil {
				delete(value, key)
				continue
			}
			switch list := entry.(type) {
			case []any:
				if len(list) == 0 {
					delete(value, key)
				}
			case map[string]any:
				if len(list) == 0 {
					delete(value, key)
				}
			}
		}
		return value
	}
	return reflect.DeepEqual(normalize(before), normalize(after))
}

func replacementNetworkMatches(before, after types.ContainerJSON) bool {
	mode := func(value container.NetworkMode) string {
		if value == "" || value == "default" {
			return "bridge"
		}
		if value == "host" || value == "bridge" || value == "none" {
			return string(value)
		}
		return "custom"
	}
	if mode(before.HostConfig.NetworkMode) != mode(after.HostConfig.NetworkMode) {
		return false
	}
	if before.NetworkSettings == nil || after.NetworkSettings == nil {
		return before.NetworkSettings == nil && after.NetworkSettings == nil
	}
	a, b := before.NetworkSettings.Networks, after.NetworkSettings.Networks
	if len(a) != len(b) {
		return false
	}
	for name, original := range a {
		next := b[name]
		if original == nil || next == nil || original.NetworkID != next.NetworkID || !reflect.DeepEqual(original.IPAMConfig, next.IPAMConfig) {
			return false
		}
		for _, alias := range original.Aliases {
			if alias == before.ID || len(before.ID) >= 12 && alias == before.ID[:12] {
				continue
			}
			if !slices.Contains(next.Aliases, alias) && alias != strings.TrimPrefix(after.Name, "/") {
				return false
			}
		}
	}
	return true
}
