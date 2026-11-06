package templatecompiler

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// validateServiceSemantics checks facts available in a standalone source bundle.
// Decode resolves YAML aliases and merge keys without changing the source tree
// used for bindings. This is deliberately not a replacement for Compose config:
// interpolated values and resources supplied by include are resolved at deploy.
func (c *compiler) validateServiceSemantics(root *yaml.Node) {
	var model map[string]any
	if err := root.Decode(&model); err != nil {
		c.error("invalid_compose_yaml", err.Error(), c.bundle.ComposePath, "", root.Line, root.Column)
		return
	}
	services := semanticMap(model["services"])
	for service, value := range services {
		node := semanticMap(value)
		if node == nil {
			continue // Structural diagnostics belong to the source parser.
		}
		base := "services." + service
		if semanticString(node["image"]) == "" && node["build"] == nil && node["extends"] == nil && node["provider"] == nil {
			c.error("missing_service_image", fmt.Sprintf("service %s must declare image or build", service), c.bundle.ComposePath, base, 0, 0)
		}
		if model["include"] == nil {
			c.validateReferences(node["networks"], semanticMap(model["networks"]), "network", base+".networks")
			c.validateReferences(node["depends_on"], services, "dependency", base+".depends_on")
			c.validateNamedVolumes(node["volumes"], semanticMap(model["volumes"]), base+".volumes")
		}
		c.validateLiteralPorts(node["ports"], base+".ports")
	}
}

func semanticMap(value any) map[string]any {
	result, _ := value.(map[string]any)
	return result
}

func semanticString(value any) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(value))
}

func (c *compiler) validateReferences(value any, declared map[string]any, kind, yamlPath string) {
	check := func(name string, options any) {
		if name == "" || len(scanInterpolations(name)) > 0 || (kind == "network" && name == "default") {
			return
		}
		if kind == "dependency" && semanticMap(options)["required"] == false {
			return
		}
		if _, exists := declared[name]; !exists {
			c.error("undefined_"+kind, fmt.Sprintf("references undefined %s %s", kind, name), c.bundle.ComposePath, yamlPath, 0, 0)
		}
	}
	switch refs := value.(type) {
	case []any:
		for _, ref := range refs {
			check(semanticString(ref), nil)
		}
	case map[string]any:
		names := make([]string, 0, len(refs))
		for name := range refs {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			check(name, refs[name])
		}
	}
}

func (c *compiler) validateNamedVolumes(value any, declared map[string]any, yamlPath string) {
	volumes, _ := value.([]any)
	for i, volume := range volumes {
		source := ""
		switch mount := volume.(type) {
		case string:
			if len(scanInterpolations(mount)) > 0 {
				continue // Interpolation may introduce a bind path, including colons.
			}
			source, _, _ = strings.Cut(mount, ":")
			if !strings.Contains(mount, ":") || strings.HasPrefix(source, ".") || strings.HasPrefix(source, "/") || strings.HasPrefix(source, "~") || strings.HasPrefix(source, "\\") {
				continue
			}
			if len(source) == 1 && len(mount) > 2 && (mount[2] == '\\' || mount[2] == '/') {
				continue // Windows drive-letter bind mount.
			}
		case map[string]any:
			if semanticString(mount["type"]) != "volume" {
				continue
			}
			source = semanticString(mount["source"])
		}
		if source == "" || len(scanInterpolations(source)) > 0 {
			continue
		}
		if _, exists := declared[source]; !exists {
			c.error("undefined_volume", fmt.Sprintf("references undefined volume %s", source), c.bundle.ComposePath, fmt.Sprintf("%s[%d]", yamlPath, i), 0, 0)
		}
	}
}

func (c *compiler) validateLiteralPorts(value any, yamlPath string) {
	ports, _ := value.([]any)
	for i, port := range ports {
		published, target := "", ""
		if mapping := semanticMap(port); mapping != nil {
			published, target = semanticString(mapping["published"]), semanticString(mapping["target"])
		} else {
			value := semanticString(port)
			if len(scanInterpolations(value)) > 0 {
				continue
			}
			value, _, _ = strings.Cut(value, "/")
			parts := strings.Split(value, ":")
			target = parts[len(parts)-1]
			if len(parts) >= 2 {
				published = parts[len(parts)-2]
			}
		}
		if invalidLiteralPortRange(published, 0) || invalidLiteralPortRange(target, 1) {
			c.error("invalid_port_range", "literal target ports must be within 1-65535 and published ports within 0-65535, with ascending ranges", c.bundle.ComposePath, fmt.Sprintf("%s[%d]", yamlPath, i), 0, 0)
		}
	}
}

func invalidLiteralPortRange(value string, minimum uint64) bool {
	if value == "" || len(scanInterpolations(value)) > 0 {
		return false
	}
	for _, char := range value {
		if (char < '0' || char > '9') && char != '-' {
			return false // Only validate numeric literals, not general Compose syntax.
		}
	}
	parts := strings.Split(value, "-")
	if len(parts) > 2 {
		return true
	}
	previous := minimum
	for _, part := range parts {
		number, err := strconv.ParseUint(part, 10, 16)
		if err != nil || number < previous {
			return true
		}
		previous = number
	}
	return false
}
