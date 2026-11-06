package api

// PUBLIC: local Compose display scan, shared by Full and Community. Evidence is
// scoped to one read; live mutation validation and identity persistence are separate.
import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"dockerpanel/backend/pkg/database"
	"github.com/docker/docker/api/types"
	"gopkg.in/yaml.v3"
)

type composeScanDocument struct {
	path   string
	name   string
	images []string
}

type composeScanDocuments struct {
	ctx      context.Context
	sources  map[string]database.ComposeGitSource
	projects map[string]*composeScanDocument
	files    map[string]*composeScanDocument
	readFile func(string) ([]byte, error)
}

// The existing discovery policy accepts the validator callback, so file
// priority, bounded Git search and symlink checks are shared with mutations.
func (scan *composeScanDocuments) project(dir string) *composeScanDocument {
	dir = filepath.Clean(dir)
	if scan.projects == nil {
		scan.projects = make(map[string]*composeScanDocument)
		scan.files = make(map[string]*composeScanDocument)
	}
	if document, ok := scan.projects[dir]; ok {
		return document
	}
	check := func(path string) bool { return scan.file(path).path != "" }
	var path string
	if source, imported := scan.sources[filepath.Base(dir)]; imported {
		path, _ = findImportedComposeFileWithCheck(dir, source.ComposePath, check)
	} else {
		path, _ = findManualComposeFileWithCheck(dir, check)
	}
	document := &composeScanDocument{}
	if path != "" {
		document = scan.files[filepath.Clean(path)]
	}
	scan.projects[dir] = document
	return document
}

func (scan *composeScanDocuments) file(path string) *composeScanDocument {
	path = filepath.Clean(path)
	if document, ok := scan.files[path]; ok {
		return document
	}
	document := &composeScanDocument{}
	scan.files[path] = document
	if scan.ctx.Err() != nil {
		return document
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return document
	}
	read := scan.readFile
	if read == nil {
		read = os.ReadFile
	}
	content, err := read(path)
	if err != nil || scan.ctx.Err() != nil {
		return document
	}
	var node yaml.Node
	if yaml.Unmarshal(content, &node) != nil {
		return document
	}
	var root map[string]any
	if node.Decode(&root) != nil {
		return document
	}
	services, ok := root["services"].(map[string]any)
	if !ok || len(services) == 0 {
		return document
	}
	document.path = path
	// Reuse the parsed node for the legacy string-field decoder. This retains
	// numeric spelling, aliases and YAML merges without parsing the file again.
	var explicit struct {
		Name string `yaml:"name"`
	}
	if node.Decode(&explicit) == nil {
		name := strings.TrimSpace(explicit.Name)
		if isExactComposeProjectName(name) {
			document.name = name
		}
	}
	for _, raw := range services {
		service, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if image, ok := service["image"].(string); ok && strings.TrimSpace(image) != "" {
			document.images = append(document.images, strings.TrimSpace(image))
		}
	}
	return document
}

type composeScanIdentity struct {
	documents  *composeScanDocuments
	bindings   []database.ComposeProjectIdentity
	containers []types.Container
}

func composeIdentityObservedNames(ctx context.Context, dir string, scan *composeScanIdentity) ([]string, error) {
	if scan == nil {
		return observeComposeProjectNames(ctx, dir)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return observedComposeProjectNamesFromContainers(scan.containers, dir)
}

func (scan *composeScanIdentity) remember(record database.ComposeProjectIdentity, obsolete []database.ComposeProjectIdentity) {
	kept := scan.bindings[:0]
	for _, binding := range scan.bindings {
		replaced := binding.RelativePath == record.RelativePath
		for _, previous := range obsolete {
			replaced = replaced || binding.RelativePath == previous.RelativePath
		}
		if !replaced {
			kept = append(kept, binding)
		}
	}
	scan.bindings = append(kept, record)
}

type composeScanImageInspector interface {
	ImageInspectWithRaw(context.Context, string) (types.ImageInspect, []byte, error)
}

type composeScanImageNames struct {
	client composeScanImageInspector
	names  map[string]string
}

func firstComposeScanImageTag(tags []string, fallback string) string {
	for _, tag := range tags {
		if tag != "" && tag != "<none>:<none>" {
			return tag
		}
	}
	return fallback
}

// Reuse only the already verified, fresh current-daemon inventory. This read
// never starts inventory work or enumerates images. Otherwise inspect on demand.
func newComposeScanImageNames(ctx context.Context, cli composeScanImageInspector) *composeScanImageNames {
	names := &composeScanImageNames{client: cli, names: make(map[string]string)}
	identity, _ := ctx.Value(resourceDisplayIdentityKey{}).(*resourceDisplayIdentity)
	if identity == nil || identity.Daemon == "" || identity.Target != currentResourceDisplayIdentity().Target {
		return names
	}
	state := cleanupProgressiveState
	state.mu.Lock()
	defer state.mu.Unlock()
	if !state.identityVerified || state.scopeTarget != identity.Target || state.scopeDaemon != identity.Daemon || state.invalidStages["images"] || state.inventory.Failures["images"].Code != "" {
		return names
	}
	stamp := state.inventory.Updated["images"]
	if full := state.inventory.Updated["images_full"]; !full.IsZero() {
		stamp = full
	}
	if stamp.IsZero() || state.now().Sub(stamp) >= inventoryIndexTTL {
		return names
	}
	for _, image := range state.inventory.Images {
		names.names[image.ID] = firstComposeScanImageTag(image.RepoTags, image.ID)
	}
	return names
}

func (names *composeScanImageNames) resolve(ctx context.Context, ref string) string {
	if !strings.HasPrefix(ref, "sha256:") || ctx.Err() != nil {
		return ref
	}
	if name, ok := names.names[ref]; ok {
		return name
	}
	// Record both successful and failed lookups once per distinct ID per scan.
	name := ref
	image, _, err := names.client.ImageInspectWithRaw(ctx, ref)
	if err == nil && strings.HasPrefix(image.ID, ref) {
		name = firstComposeScanImageTag(image.RepoTags, ref)
	}
	names.names[ref] = name
	return name
}
