// Package containerplatform holds public Docker/OCI architecture facts shared
// by the local and Full AppStore paths. An absent declaration stays unknown.
package containerplatform

import "strings"

// Normalize accepts OCI platforms and common kernel/CPU aliases. ARM variants
// are retained: arm/v6, arm/v7 and arm64 are different deployment targets.
func Normalize(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if strings.HasPrefix(value, "linux/") {
		value = strings.TrimPrefix(value, "linux/")
	} else if strings.Count(value, "/") > 0 && !strings.HasPrefix(value, "arm/") && !strings.HasPrefix(value, "arm64/") && !strings.HasPrefix(value, "amd64/") {
		return value
	}
	switch value {
	case "unknown", "unspecified":
		return ""
	case "x86_64", "x86-64", "x64":
		return "amd64"
	case "aarch64", "arm64/v8":
		return "arm64"
	case "armhf", "armv7", "armv7l":
		return "arm/v7"
	case "armv6", "armv6l":
		return "arm/v6"
	case "arm32":
		return "arm"
	case "i386", "i686":
		return "386"
	}
	return value
}

// Compatibility never assumes emulation is installed. Unknown declarations or
// missing ARM variants cannot establish incompatibility and remain visible.
func Compatibility(target string, supported []string) string {
	target = Normalize(target)
	if target == "" || len(supported) == 0 {
		return "unknown"
	}
	unknown := false
	for _, candidate := range supported {
		candidate = Normalize(candidate)
		if candidate == target && candidate != "arm" {
			return "supported"
		}
		if candidate == "" || strings.ContainsAny(candidate, "${}") || candidate == "all" || candidate == "*" || (strings.HasPrefix(candidate, "arm/") && target == "arm") || (candidate == "arm" && strings.HasPrefix(target, "arm/")) || candidate == "arm" && target == "arm" {
			unknown = true
		}
	}
	if unknown {
		return "unknown"
	}
	return "unsupported"
}
