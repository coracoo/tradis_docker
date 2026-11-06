// Package containerports supplies public Full/Community default Web/API ports.
// Defaults are discovery candidates, never observations of a user's deployment.
package containerports

import (
	_ "embed"
	"encoding/json"
	"strings"

	"github.com/docker/distribution/reference"
)

//go:embed catalog.json
var catalogJSON []byte

type Port struct {
	Number int    `json:"number"`
	Scheme string `json:"scheme"`
	Kind   string `json:"kind"`
}

type Application struct {
	ID                  string   `json:"id"`
	Name                string   `json:"name"`
	Images              []string `json:"images"`
	Ports               []Port   `json:"ports"`
	Sources             []string `json:"sources"`
	Notes               string   `json:"notes,omitempty"`
	ExcludeTagFragments []string `json:"excludeTagFragments,omitempty"`
}

type Registry struct {
	SchemaVersion int           `json:"schemaVersion"`
	VerifiedAt    string        `json:"verifiedAt"`
	Applications  []Application `json:"applications"`
}

var registry = func() Registry {
	var value Registry
	if err := json.Unmarshal(catalogJSON, &value); err != nil {
		panic("invalid embedded container port catalog: " + err.Error())
	}
	return value
}()

// Catalog returns detached metadata. Reading it performs no network requests.
func Catalog() Registry {
	value := registry
	value.Applications = make([]Application, len(registry.Applications))
	for i, app := range registry.Applications {
		value.Applications[i] = copyApplication(app)
	}
	return value
}

// LookupImage matches a normalized repository, never a container name or suffix.
func LookupImage(image string) (Application, bool) {
	repository := normalizeImage(image)
	if repository == "" {
		return Application{}, false
	}
	for _, app := range registry.Applications {
		for _, known := range app.Images {
			if normalizeImage(known) == repository {
				parsed, _ := reference.ParseNormalizedNamed(strings.TrimSpace(image))
				if tagged, ok := parsed.(reference.NamedTagged); ok {
					for _, fragment := range app.ExcludeTagFragments {
						if strings.Contains(strings.ToLower(tagged.Tag()), fragment) {
							return Application{}, false
						}
					}
				}
				return copyApplication(app), true
			}
		}
	}
	return Application{}, false
}

// ConnectionPorts prefers API-capable endpoints for an existing connector ID.
// Callers still verify the actual API before saving credentials or granting use.
func ConnectionPorts(id string) []Port {
	app, ok := LookupID(id)
	if !ok {
		return nil
	}
	return portsFor(app, "api")
}

// LookupID returns detached metadata for an existing application connector ID.
func LookupID(id string) (Application, bool) {
	for _, app := range registry.Applications {
		if app.ID == strings.ToLower(strings.TrimSpace(id)) {
			return copyApplication(app), true
		}
	}
	return Application{}, false
}

// NavigationPorts prefers a page over a separate API port. API-only services
// remain discoverable (for example Ollama), after the caller verifies HTTP.
func NavigationPorts(image string) []Port {
	app, ok := LookupImage(image)
	if !ok {
		return nil
	}
	return portsFor(app, "web")
}

func portsFor(app Application, kind string) []Port {
	var result []Port
	for _, port := range app.Ports {
		if port.Kind == kind || port.Kind == "web-api" {
			result = append(result, port)
		}
	}
	if len(result) == 0 {
		return append([]Port(nil), app.Ports...)
	}
	return result
}

func normalizeImage(image string) string {
	parsed, err := reference.ParseNormalizedNamed(strings.TrimSpace(image))
	if err != nil {
		return ""
	}
	return reference.TrimNamed(parsed).Name()
}

func copyApplication(app Application) Application {
	app.Images = append([]string(nil), app.Images...)
	app.Ports = append([]Port(nil), app.Ports...)
	app.Sources = append([]string(nil), app.Sources...)
	app.ExcludeTagFragments = append([]string(nil), app.ExcludeTagFragments...)
	return app
}
