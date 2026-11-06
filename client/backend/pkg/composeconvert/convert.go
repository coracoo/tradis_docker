// Package composeconvert is shared by Full and Community local Docker management.
// It converts observed container configuration without guessing new paths or pulling images.
package composeconvert

import (
	"crypto/sha256"
	"dockerpanel/backend/pkg/secrets"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/docker/go-connections/nat"
	"gopkg.in/yaml.v3"
)

const MigrationLabel = "io.tradis.compose-migration"

type MountSummary struct {
	Type     string `json:"type"`
	Source   string `json:"source"`
	Target   string `json:"target"`
	ReadOnly bool   `json:"readOnly"`
}

type Plan struct {
	Name             string         `json:"name"`
	Image            string         `json:"image"`
	Running          bool           `json:"running"`
	Mounts           []MountSummary `json:"mounts"`
	Ports            []string       `json:"ports"`
	Networks         []string       `json:"networks"`
	EnvironmentCount int            `json:"environmentCount"`
	Environment      []string       `json:"environment"`
	Fingerprint      string         `json:"fingerprint"`
	YAML             string         `json:"-"`
}

var fullID = regexp.MustCompile(`^[a-f0-9]{64}$`)
var validName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)
var cpuThermalMask = regexp.MustCompile(`^/sys/devices/system/cpu/cpu[0-9]+/thermal_throttle$`)

// Fingerprint excludes mutable counters and dynamically assigned addresses.
// It includes the complete source configuration and the original running state.
func Fingerprint(source types.ContainerJSON) string {
	if source.ContainerJSONBase == nil || source.Config == nil || source.HostConfig == nil || source.State == nil {
		return ""
	}
	data, _ := json.Marshal(struct {
		ID, Name, Image                      string
		Running, Paused, Restarting          bool
		Config, HostConfig, Mounts, Networks any
	}{source.ID, source.Name, source.Image, source.State.Running, source.State.Paused, source.State.Restarting, source.Config, source.HostConfig, source.Mounts, networkConfiguration(source)})
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func networkConfiguration(source types.ContainerJSON) any {
	result := map[string]any{}
	if source.NetworkSettings != nil {
		for name, endpoint := range source.NetworkSettings.Networks {
			if endpoint != nil {
				result[name] = []any{endpoint.NetworkID, endpoint.IPAMConfig, endpoint.Aliases, endpoint.Links, endpoint.DriverOpts}
			}
		}
	}
	return result
}

func unsupported(feature string) error {
	return fmt.Errorf("当前容器的%s暂不支持自动迁移，请使用手动 Compose 配置", feature)
}
func literal(value string) string { return strings.ReplaceAll(value, "$", "$$") }
func literals(values []string) []string {
	out := make([]string, len(values))
	for i, value := range values {
		out[i] = literal(value)
	}
	return out
}
func stringValues(values map[string]string) map[string]string {
	out := make(map[string]string, len(values))
	for key, value := range values {
		out[key] = literal(value)
	}
	return out
}

func Convert(source types.ContainerJSON, migrationID string) (Plan, error) {
	plan := Plan{Mounts: []MountSummary{}, Ports: []string{}, Networks: []string{}}
	if source.ContainerJSONBase == nil || source.Config == nil || source.HostConfig == nil || source.State == nil || !fullID.MatchString(source.ID) || !strings.HasPrefix(source.Image, "sha256:") {
		return plan, errors.New("容器配置不完整，请刷新后重试")
	}
	c, h := source.Config, source.HostConfig
	name := strings.TrimPrefix(source.Name, "/")
	if !validName.MatchString(name) || len(name) > 200 {
		return plan, unsupported("名称")
	}
	if c.Labels["com.docker.compose.project"] != "" || c.Labels[MigrationLabel] != "" {
		return plan, errors.New("此容器已经由 Compose 管理")
	}
	if h.AutoRemove || source.State.Paused || source.State.Restarting || source.State.Dead || source.State.Status == "removing" {
		return plan, unsupported("当前状态或自动删除设置")
	}
	if source.Platform != "" && source.Platform != "linux" {
		return plan, unsupported("操作系统")
	}
	if c.StdinOnce || c.ArgsEscaped || c.MacAddress != "" {
		return plan, unsupported("终端或固定 MAC 设置")
	}
	if len(c.Env) > 1024 || len(source.Mounts) > 128 || len(c.Labels) > 256 {
		return plan, unsupported("配置大小")
	}
	if err := checkHostConfiguration(source); err != nil {
		return plan, err
	}
	plan.Name, plan.Image, plan.Running, plan.Fingerprint, plan.EnvironmentCount = name, c.Image, source.State.Running, Fingerprint(source), len(c.Env)
	for _, entry := range c.Env {
		key, value, _ := strings.Cut(entry, "=")
		if secrets.IsSensitiveKey(key) {
			value = "••••••"
		} else {
			value = secrets.RedactURLQuery(secrets.RedactString(value))
		}
		plan.Environment = append(plan.Environment, key+"="+value)
	}
	service := map[string]any{"image": source.Image, "container_name": name, "pull_policy": "never"}
	// Keep the exact local image. Original image reference is descriptive metadata only.
	service["x-tradis-original-image"] = literal(c.Image)
	if c.Hostname != "" {
		service["hostname"] = literal(c.Hostname)
	}
	if c.Domainname != "" {
		service["domainname"] = literal(c.Domainname)
	}
	if c.User != "" {
		service["user"] = literal(c.User)
	}
	if c.WorkingDir != "" {
		service["working_dir"] = literal(c.WorkingDir)
	}
	if c.Cmd != nil {
		service["command"] = literals(c.Cmd)
	}
	if c.Entrypoint != nil {
		service["entrypoint"] = literals(c.Entrypoint)
	}
	if c.Tty {
		service["tty"] = true
	}
	if c.OpenStdin {
		service["stdin_open"] = true
	}
	if c.StopSignal != "" {
		service["stop_signal"] = c.StopSignal
	}
	if c.StopTimeout != nil {
		if *c.StopTimeout < 0 || *c.StopTimeout > 300 {
			return plan, unsupported("停止等待时间")
		}
		service["stop_grace_period"] = (time.Duration(*c.StopTimeout) * time.Second).String()
	}
	if len(c.Env) > 0 {
		env := map[string]string{}
		for _, entry := range c.Env {
			key, value, ok := strings.Cut(entry, "=")
			if !ok || key == "" || strings.ContainsAny(key, "\x00\r\n") {
				return plan, unsupported("环境变量格式")
			}
			if _, exists := env[key]; exists {
				return plan, unsupported("重复环境变量")
			}
			env[key] = literal(value)
		}
		service["environment"] = env
	}
	labels := stringValues(c.Labels)
	for key := range labels {
		if strings.HasPrefix(key, "com.docker.compose.") {
			return plan, unsupported("Compose 标签")
		}
	}
	if migrationID != "" {
		labels[MigrationLabel] = migrationID
	}
	service["labels"] = labels
	if health := c.Healthcheck; health != nil {
		check := map[string]any{"test": literals(health.Test)}
		if health.Interval > 0 {
			check["interval"] = health.Interval.String()
		}
		if health.Timeout > 0 {
			check["timeout"] = health.Timeout.String()
		}
		if health.StartPeriod > 0 {
			check["start_period"] = health.StartPeriod.String()
		}
		if health.Retries > 0 {
			check["retries"] = health.Retries
		}
		service["healthcheck"] = check
	}
	if h.RestartPolicy.Name != "" {
		restart := h.RestartPolicy.Name
		if restart == "on-failure" && h.RestartPolicy.MaximumRetryCount > 0 {
			restart += ":" + strconv.Itoa(h.RestartPolicy.MaximumRetryCount)
		}
		service["restart"] = restart
	}
	if h.ReadonlyRootfs {
		service["read_only"] = true
	}
	if h.Privileged {
		service["privileged"] = true
	}
	if h.Init != nil {
		service["init"] = *h.Init
	}
	if h.ShmSize > 0 {
		service["shm_size"] = h.ShmSize
	}
	for key, values := range map[string][]string{"cap_add": h.CapAdd, "cap_drop": h.CapDrop, "dns": h.DNS, "dns_opt": h.DNSOptions, "dns_search": h.DNSSearch, "extra_hosts": h.ExtraHosts, "group_add": h.GroupAdd, "security_opt": h.SecurityOpt, "device_cgroup_rules": h.DeviceCgroupRules} {
		if len(values) > 0 {
			service[key] = literals(values)
		}
	}
	for key, value := range map[string]string{"ipc": string(h.IpcMode), "pid": string(h.PidMode), "uts": string(h.UTSMode), "userns_mode": string(h.UsernsMode), "runtime": h.Runtime, "cgroup": string(h.CgroupnsMode), "cgroup_parent": h.CgroupParent, "cpuset": h.CpusetCpus} {
		if value != "" {
			service[key] = literal(value)
		}
	}
	for key, value := range map[string]int64{"mem_limit": h.Memory, "mem_reservation": h.MemoryReservation, "memswap_limit": h.MemorySwap, "cpu_shares": h.CPUShares, "cpu_period": h.CPUPeriod, "cpu_quota": h.CPUQuota, "oom_score_adj": int64(h.OomScoreAdj)} {
		if value != 0 {
			service[key] = value
		}
	}
	if h.NanoCPUs != 0 {
		service["cpus"] = float64(h.NanoCPUs) / 1e9
	}
	if h.PidsLimit != nil {
		service["pids_limit"] = *h.PidsLimit
	}
	if h.OomKillDisable != nil {
		service["oom_kill_disable"] = *h.OomKillDisable
	}
	if h.MemorySwappiness != nil {
		service["mem_swappiness"] = *h.MemorySwappiness
	}
	if len(h.Sysctls) > 0 {
		service["sysctls"] = stringValues(h.Sysctls)
	}
	if len(h.StorageOpt) > 0 {
		service["storage_opt"] = stringValues(h.StorageOpt)
	}
	if len(h.Ulimits) > 0 {
		limits := map[string]any{}
		for _, limit := range h.Ulimits {
			if limit == nil {
				return plan, unsupported("资源限制")
			}
			limits[limit.Name] = map[string]int64{"soft": limit.Soft, "hard": limit.Hard}
		}
		service["ulimits"] = limits
	}
	if h.LogConfig.Type != "" {
		service["logging"] = map[string]any{"driver": h.LogConfig.Type, "options": stringValues(h.LogConfig.Config)}
	}
	if len(h.Devices) > 0 {
		devices := []string{}
		for _, device := range h.Devices {
			devices = append(devices, literal(device.PathOnHost+":"+device.PathInContainer+":"+device.CgroupPermissions))
		}
		service["devices"] = devices
	}
	if len(h.DeviceRequests) > 0 {
		requests := []any{}
		for _, request := range h.DeviceRequests {
			if len(request.Capabilities) != 1 {
				return plan, unsupported("设备能力组合")
			}
			item := map[string]any{"capabilities": request.Capabilities[0]}
			if request.Driver != "" {
				item["driver"] = request.Driver
			}
			if len(request.DeviceIDs) > 0 {
				item["device_ids"] = request.DeviceIDs
			} else if request.Count < 0 {
				item["count"] = "all"
			} else {
				item["count"] = request.Count
			}
			if len(request.Options) > 0 {
				item["options"] = stringValues(request.Options)
			}
			requests = append(requests, item)
		}
		service["deploy"] = map[string]any{"resources": map[string]any{"reservations": map[string]any{"devices": requests}}}
	}
	document := map[string]any{"services": map[string]any{"app": service}}
	if err := addMounts(source, service, document, &plan); err != nil {
		return plan, err
	}
	if err := addNetwork(source, service, document, &plan); err != nil {
		return plan, err
	}
	if err := addPorts(source, service, &plan); err != nil {
		return plan, err
	}
	data, err := yaml.Marshal(document)
	if err != nil || len(data) > 1<<20 {
		return plan, errors.New("无法生成有效的 Compose 配置")
	}
	plan.YAML = string(data)
	return plan, nil
}

func addMounts(source types.ContainerJSON, service, document map[string]any, plan *Plan) error {
	mounts, volumes := []any{}, map[string]any{}
	seen := map[string]bool{}
	for _, item := range source.Mounts {
		if seen[item.Destination] || !strings.HasPrefix(item.Destination, "/") {
			return unsupported("挂载目录")
		}
		seen[item.Destination] = true
		entry := map[string]any{"type": item.Type, "target": literal(item.Destination), "read_only": !item.RW}
		summary := MountSummary{Type: string(item.Type), Source: item.Source, Target: item.Destination, ReadOnly: !item.RW}
		switch item.Type {
		case "bind":
			if !strings.HasPrefix(item.Source, "/") {
				return unsupported("挂载来源")
			}
			bind := map[string]any{"create_host_path": false}
			if item.Propagation != "" {
				bind["propagation"] = item.Propagation
			}
			for _, mode := range strings.Split(item.Mode, ",") {
				switch mode {
				case "", "rw", "ro", "rprivate", "rshared", "rslave", "private", "shared", "slave":
				case "z", "Z":
					bind["selinux"] = mode
				default:
					return unsupported("挂载选项")
				}
			}
			entry["source"], entry["bind"] = literal(item.Source), bind
		case "volume":
			if item.Name == "" {
				return unsupported("数据卷身份")
			}
			key := fmt.Sprintf("volume_%d", len(volumes)+1)
			volumes[key] = map[string]any{"external": true, "name": literal(item.Name)}
			entry["source"], entry["volume"] = key, map[string]any{"nocopy": true}
			summary.Source = item.Name
		case "tmpfs":
			if _, ok := source.HostConfig.Tmpfs[item.Destination]; !ok {
				return unsupported("临时文件系统挂载")
			}
			continue
		default:
			return unsupported("挂载类型")
		}
		mounts = append(mounts, entry)
		plan.Mounts = append(plan.Mounts, summary)
	}
	for destination := range source.Config.Volumes {
		if !seen[destination] {
			return unsupported("尚未创建的数据卷")
		}
	}
	for _, item := range source.HostConfig.Mounts {
		if item.Consistency != "" || item.ClusterOptions != nil || item.TmpfsOptions != nil {
			return unsupported("扩展挂载选项")
		}
		if item.BindOptions != nil && item.BindOptions.NonRecursive {
			return unsupported("非递归挂载")
		}
		if item.VolumeOptions != nil && (len(item.VolumeOptions.Labels) > 0 || item.VolumeOptions.DriverConfig != nil) {
			return unsupported("数据卷创建选项")
		}
	}
	if len(source.HostConfig.Tmpfs) > 0 {
		tmpfs := []string{}
		for target, options := range source.HostConfig.Tmpfs {
			value := target
			if options != "" {
				value += ":" + options
			}
			tmpfs = append(tmpfs, literal(value))
			plan.Mounts = append(plan.Mounts, MountSummary{Type: "tmpfs", Target: target})
		}
		sort.Strings(tmpfs)
		service["tmpfs"] = tmpfs
	}
	if len(mounts) > 0 {
		service["volumes"] = mounts
	}
	if len(volumes) > 0 {
		document["volumes"] = volumes
	}
	return nil
}

func addNetwork(source types.ContainerJSON, service, document map[string]any, plan *Plan) error {
	mode := string(source.HostConfig.NetworkMode)
	if source.Config.NetworkDisabled && mode != "none" {
		return unsupported("禁用网络设置")
	}
	if strings.HasPrefix(mode, "container:") {
		return unsupported("共享容器网络")
	}
	if mode == "default" || mode == "" {
		mode = "bridge"
	}
	if mode == "host" || mode == "none" || mode == "bridge" {
		if source.NetworkSettings != nil && len(source.NetworkSettings.Networks) > 1 {
			return unsupported("混合网络")
		}
		service["network_mode"] = mode
		plan.Networks = append(plan.Networks, mode)
		return nil
	}
	if source.NetworkSettings == nil || len(source.NetworkSettings.Networks) != 1 {
		return unsupported("多网络或缺失网络")
	}
	for name, endpoint := range source.NetworkSettings.Networks {
		if endpoint == nil || endpoint.NetworkID == "" || endpoint.IPAMConfig != nil || len(endpoint.Links) > 0 || len(endpoint.DriverOpts) > 0 {
			return unsupported("固定地址或扩展网络选项")
		}
		aliases := []string{}
		for _, alias := range endpoint.Aliases {
			if alias != source.ID && alias != source.ID[:12] {
				aliases = append(aliases, literal(alias))
			}
		}
		service["networks"] = map[string]any{"existing": map[string]any{"aliases": aliases}}
		document["networks"] = map[string]any{"existing": map[string]any{"external": true, "name": literal(name)}}
		plan.Networks = append(plan.Networks, name)
	}
	return nil
}

func addPorts(source types.ContainerJSON, service map[string]any, plan *Plan) error {
	ports, expose := []any{}, []string{}
	keys := []string{}
	for port := range source.Config.ExposedPorts {
		expose = append(expose, string(port))
	}
	sort.Strings(expose)
	if len(expose) > 0 {
		service["expose"] = expose
	}
	for port := range source.HostConfig.PortBindings {
		keys = append(keys, string(port))
	}
	sort.Strings(keys)
	for _, key := range keys {
		port := nat.Port(key)
		target, err := strconv.Atoi(port.Port())
		if err != nil || target < 1 || target > 65535 {
			return unsupported("端口格式")
		}
		bindings := source.HostConfig.PortBindings[port]
		for _, binding := range bindings {
			if binding.HostPort == "" || binding.HostPort == "0" {
				return unsupported("随机宿主端口")
			}
			entry := map[string]any{"target": target, "published": binding.HostPort, "protocol": port.Proto()}
			if binding.HostIP != "" {
				entry["host_ip"] = binding.HostIP
			}
			ports = append(ports, entry)
			plan.Ports = append(plan.Ports, binding.HostIP+":"+binding.HostPort+" → "+key)
		}
	}
	if len(ports) > 0 {
		service["ports"] = ports
	}
	return nil
}

func checkHostConfiguration(source types.ContainerJSON) error {
	h := source.HostConfig
	for _, mode := range []string{string(h.IpcMode), string(h.PidMode), string(h.UTSMode)} {
		if strings.HasPrefix(mode, "container:") {
			return unsupported("共享容器命名空间")
		}
	}
	// The fields below are represented above or runtime attachment metadata.
	supported := strings.Fields("Binds LogConfig NetworkMode PortBindings RestartPolicy VolumeDriver ConsoleSize CapAdd CapDrop CgroupnsMode Dns DnsOptions DnsSearch ExtraHosts GroupAdd IpcMode OomScoreAdj PidMode Privileged ReadonlyRootfs SecurityOpt StorageOpt Tmpfs UTSMode UsernsMode ShmSize Sysctls Runtime Mounts MaskedPaths ReadonlyPaths Init CpuShares Memory NanoCpus CgroupParent CpuPeriod CpuQuota CpusetCpus Devices DeviceCgroupRules DeviceRequests MemoryReservation MemorySwap MemorySwappiness OomKillDisable PidsLimit Ulimits")
	raw, _ := json.Marshal(h)
	fields := map[string]any{}
	_ = json.Unmarshal(raw, &fields)
	for _, key := range supported {
		delete(fields, key)
	}
	for _, value := range fields {
		if !emptyJSON(value) {
			return unsupported("扩展运行配置")
		}
	}
	// Compose cannot express custom OCI path masks. Permit Docker's standard masks only.
	defaultMasked := []string{"/proc/asound", "/proc/acpi", "/proc/kcore", "/proc/keys", "/proc/latency_stats", "/proc/timer_list", "/proc/timer_stats", "/proc/sched_debug", "/proc/scsi", "/sys/firmware"}
	defaultReadonly := []string{"/proc/bus", "/proc/fs", "/proc/irq", "/proc/sys", "/proc/sysrq-trigger"}
	baseMasks := []string{}
	for _, masked := range h.MaskedPaths {
		if masked == "/sys/devices/virtual/powercap" || masked == "/proc/interrupts" || cpuThermalMask.MatchString(masked) {
			continue
		}
		baseMasks = append(baseMasks, masked)
	}
	if !h.Privileged && (!sameStrings(baseMasks, defaultMasked) || !sameStrings(h.ReadonlyPaths, defaultReadonly)) {
		return unsupported("自定义系统路径保护")
	}
	if source.AppArmorProfile != "" && source.AppArmorProfile != "docker-default" {
		found := false
		for _, option := range h.SecurityOpt {
			if option == "apparmor="+source.AppArmorProfile || option == "apparmor:"+source.AppArmorProfile {
				found = true
			}
		}
		if !found {
			return unsupported("AppArmor 配置")
		}
	}
	return nil
}

func emptyJSON(value any) bool {
	switch v := value.(type) {
	case nil:
		return true
	case bool:
		return !v
	case float64:
		return v == 0
	case string:
		return v == ""
	case []any:
		for _, item := range v {
			if !emptyJSON(item) {
				return false
			}
		}
		return true
	case map[string]any:
		return len(v) == 0
	}
	return false
}
func sameStrings(a, b []string) bool {
	x, y := append([]string(nil), a...), append([]string(nil), b...)
	sort.Strings(x)
	sort.Strings(y)
	return reflect.DeepEqual(x, y)
}
