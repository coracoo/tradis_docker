package deployment

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// ComposeCapabilityIssues describes concrete host access, not proof that a
// device/path exists or a grant. Callers retain target checks and admission.
func ComposeCapabilityIssues(raw string) ([]PreflightIssue, error) {
	_, services, ok := parsePreflightCompose(raw)
	if !ok {
		return nil, fmt.Errorf("cannot inspect compose host access")
	}
	issues := []PreflightIssue{}
	failures := []error{}
	add := func(code, service, path string) {
		details := map[string]any{"service": service}
		if path != "" {
			details["path"] = path
		}
		issues = append(issues, PreflightIssue{Code: code, Severity: PreflightBlocking, NextActions: []string{"request_capability_approval"}, Details: details})
	}
	for _, name := range sortedMapKeys(services) {
		service, _ := stringMap(services[name])
		if value := service["privileged"]; value != nil {
			enabled, known := value.(bool)
			if !known {
				failures = append(failures, fmt.Errorf("service %s needs a concrete privileged boolean", name))
			}
			if enabled {
				add("privileged_not_approved", name, "")
			}
		}
		for _, field := range []string{"pid", "network_mode"} {
			value := fmt.Sprint(service[field])
			if strings.Contains(value, "$") {
				failures = append(failures, fmt.Errorf("service %s needs a concrete %s", name, field))
				continue
			}
			if strings.EqualFold(strings.TrimSpace(value), "host") {
				code := "host_network_not_allowed"
				if field == "pid" {
					code = "host_pid_not_approved"
				}
				add(code, name, "")
			}
		}
		for _, path := range composeDeviceSources(service["devices"]) {
			if !filepath.IsAbs(path) || strings.Contains(path, "$") {
				failures = append(failures, fmt.Errorf("service %s needs a concrete host device path", name))
				continue
			}
			add("device_not_allowed", name, filepath.Clean(path))
		}
		for _, path := range composeBindSources(service["volumes"]) {
			if strings.Contains(path, "$") {
				failures = append(failures, fmt.Errorf("service %s needs a concrete bind source", name))
				continue
			}
			if filepath.IsAbs(path) {
				add("bind_root_not_allowed", name, filepath.Clean(path))
			}
		}
	}
	return issues, errors.Join(failures...)
}
