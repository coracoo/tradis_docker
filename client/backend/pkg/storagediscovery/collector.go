package storagediscovery

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"dockerpanel/backend/pkg/docker"
	"github.com/docker/docker/api/types"
)

type metadataClient interface {
	Info(context.Context) (types.Info, error)
	ContainerList(context.Context, types.ContainerListOptions) ([]types.Container, error)
	ContainerInspect(context.Context, string) (types.ContainerJSON, error)
	DaemonHost() string
}

func Collect(ctx context.Context, cli *docker.Client, h Hints) (Snapshot, error) {
	return collect(ctx, cli, h)
}

// collect intentionally accepts only passive Docker methods. It never persists
// raw Inspect, labels, environment, commands or driver options.
func collect(ctx context.Context, cli metadataClient, h Hints) (Snapshot, error) {
	s := Snapshot{ID: newID(), SchemaVersion: SchemaVersion, RuleVersion: RuleVersion, EnvironmentID: "local", ObservedAt: time.Now().UTC(), SourceKind: "docker_metadata", TopologyState: "unavailable", State: "partial", Candidates: []Candidate{}, Mounts: []Mount{}, SelfMounts: []Mount{}, Volumes: []Volume{}, Sources: []Source{}, Coverage: []Issue{}}
	info, err := cli.Info(ctx)
	if err != nil || strings.TrimSpace(info.ID) == "" {
		s.Coverage = append(s.Coverage, Issue{Code: "daemon_identity_unavailable", State: "unavailable", Message: "无法确认当前 Docker 主机身份"})
		return s, errors.New("storage daemon identity unavailable")
	}
	s.DaemonIdentity = info.ID
	s.DockerRootDir = info.DockerRootDir
	local := strings.HasPrefix(cli.DaemonHost(), "unix://") && info.OSType == "linux"
	platform := strings.ToLower(info.OperatingSystem + " " + info.Name)
	if strings.Contains(platform, "docker desktop") || strings.Contains(platform, "docker-desktop") {
		local = false
	}
	for _, opt := range info.SecurityOptions {
		if strings.Contains(strings.ToLower(opt), "rootless") {
			local = false
		}
	}
	if h.SelfContainerID != "" {
		self, selfErr := cli.ContainerInspect(ctx, h.SelfContainerID)
		if selfErr == nil && self.ContainerJSONBase != nil && len(h.SelfContainerID) >= 12 && strings.HasPrefix(self.ID, h.SelfContainerID) {
			for _, point := range self.Mounts {
				s.SelfMounts = append(s.SelfMounts, projectMount(point, AppBinding{ContainerID: self.ID}))
			}
			s.EnhancedEligible = local
		} else {
			s.Coverage = append(s.Coverage, Issue{Code: "self_identity_unverified", State: "unavailable", Message: "无法核验当前 TRADIS 容器与 Docker 主机的关联"})
		}
	} else {
		s.Coverage = append(s.Coverage, Issue{Code: "self_identity_unverified", State: "unavailable", Message: "未识别当前 TRADIS 容器"})
	}
	if !local {
		s.Coverage = append(s.Coverage, Issue{Code: "host_scope_unverified", State: "metadata_only", Message: "远程、Desktop 或 rootless 主机仅收集 Docker 元数据"})
	}
	containers, listErr := cli.ContainerList(ctx, types.ContainerListOptions{All: true})
	if listErr != nil {
		s.Coverage = append(s.Coverage, Issue{Code: "container_list_unavailable", State: "unavailable", Message: "应用挂载列表不可用，不能判断为空"})
	} else {
		for _, c := range containers {
			name := ""
			if len(c.Names) > 0 {
				name = strings.TrimPrefix(c.Names[0], "/")
			}
			binding := AppBinding{ContainerID: c.ID, Name: name, Image: c.Image, Project: c.Labels["com.docker.compose.project"]}
			for _, point := range c.Mounts {
				s.Mounts = append(s.Mounts, projectMount(point, binding))
			}
		}
		s.Coverage = append(s.Coverage, Issue{Code: "container_mounts_observed", State: "complete", Message: "已收集运行和停止容器的挂载摘要"})
	}
	volumes := map[string]*Volume{}
	paths := map[string]bool{}
	for _, m := range s.Mounts {
		if m.Type == "bind" && strings.HasPrefix(m.Source, "/") {
			paths[m.Source] = true
		}
		if m.Type == "volume" && m.VolumeName != "" {
			key := m.Driver + "\x00" + m.VolumeName
			if volumes[key] == nil {
				volumes[key] = &Volume{Name: m.VolumeName, Driver: m.Driver, AppBindings: []AppBinding{}}
			}
			volumes[key].AppBindings = append(volumes[key].AppBindings, m.Binding)
		}
	}
	for _, p := range libraryLocations(h.LibraryPaths) {
		if strings.HasPrefix(p, "/") {
			paths[p] = true
		}
	}
	h = EffectiveHints(s, h)
	for p := range paths {
		visible, state := MapHostPath(p, s.SelfMounts)
		c := Candidate{ID: evidenceID(s.ID, p), HostPath: p, TradisPath: visible, MappingState: state, AccessState: "metadata_only", AppBindings: bindingsFor(p, s.Mounts)}
		Classify(&c, nil, h.LibraryPaths)
		for _, root := range h.ProjectRoots {
			if within(root, p) {
				c.Role = "app_data"
				c.Reasons = append(c.Reasons, "configured_project_root")
			}
		}
		for _, root := range h.DataRoots {
			if within(root, p) {
				c.Role = "app_data"
				c.Reasons = append(c.Reasons, "configured_tradis_data")
			}
		}
		for _, root := range h.BackupRoots {
			if within(root, p) {
				c.Role = "backup"
				c.Reasons = append(c.Reasons, "configured_backup_root")
			}
		}
		if within(s.DockerRootDir, p) {
			c.Role = "app_data"
			c.Reasons = append(c.Reasons, "docker_internal_storage")
		}
		s.Candidates = append(s.Candidates, c)
	}
	sort.Slice(s.Candidates, func(i, j int) bool { return s.Candidates[i].HostPath < s.Candidates[j].HostPath })
	for _, v := range volumes {
		s.Volumes = append(s.Volumes, *v)
	}
	sort.Slice(s.Volumes, func(i, j int) bool { return s.Volumes[i].Name < s.Volumes[j].Name })
	s.Coverage = append(s.Coverage, Issue{Code: "unreferenced_volumes_uncovered", State: "uncovered", Message: "未被容器引用的卷未查询；不调用卷插件"}, Issue{Code: "directory_contents_unobserved", State: "uncovered", Message: "被动元数据不能证明目录存在、可读或实际内容"})
	return s, nil
}

func projectMount(p types.MountPoint, b AppBinding) Mount {
	b.AppPath = p.Destination
	b.ReadOnly = !p.RW
	m := Mount{Type: string(p.Type), Destination: p.Destination, ReadOnly: !p.RW, Binding: b}
	if m.Type == "bind" {
		m.Source = p.Source
	}
	if m.Type == "volume" {
		m.VolumeName = p.Name
		m.Driver = p.Driver
	}
	return m
}
