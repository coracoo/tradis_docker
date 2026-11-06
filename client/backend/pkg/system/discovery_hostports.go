package system

// Public Full/Community: bounded, read-only discovery on the configured Docker
// connection. Host-network ports have no Docker published-port mapping.
import (
	"context"
	"net"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"dockerpanel/backend/pkg/containerports"
	"dockerpanel/backend/pkg/database"
	tradisdocker "dockerpanel/backend/pkg/docker"
	"dockerpanel/backend/pkg/settings"
	"github.com/docker/docker/api/types"
)

// DiscoverHostNetworkTCPPorts reads only the configured Docker daemon. Callers
// handling remote Agent hosts must not use this as a fallback for those hosts.
// Image declarations and explicit labels are retained; previous navigation
// ports and supported image defaults additionally require an HTTP response.
func DiscoverHostNetworkTCPPorts(ctx context.Context, containerID string, labels map[string]string) ([]int, bool) {
	ports, ok := DiscoverHostNetworkWebPorts(ctx, containerID, labels)
	return hostNetworkPortNumbers(ports), ok
}

// DiscoverHostNetworkWebPorts retains the protocol confirmed by a bounded HTTP
// probe. It observes only the currently configured Docker daemon.
func DiscoverHostNetworkWebPorts(ctx context.Context, containerID string, labels map[string]string) ([]containerports.Port, bool) {
	return discoverHostNetworkWebPortsWithFilter(ctx, containerID, labels, nil)
}

func discoverHostNetworkWebPortsWithFilter(ctx context.Context, containerID string, labels map[string]string, allowed func(int) bool) ([]containerports.Port, bool) {
	containerID = strings.TrimSpace(containerID)
	if containerID == "" || ctx == nil || ctx.Err() != nil {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var observed types.ContainerJSON
	var daemonHost string
	if err := tradisdocker.WithClient(ctx, func(cli *tradisdocker.Client) error {
		var err error
		observed, err = cli.ContainerInspect(ctx, containerID)
		daemonHost = cli.DaemonHost()
		return err
	}); err != nil {
		return nil, false
	}
	lan := ""
	if database.GetDB() != nil {
		if configured, err := settings.GetSettings(); err == nil {
			lan = configured.LanUrl
		}
	}
	return discoverHostNetworkWebPortCandidatesWithFilter(ctx, observed, labels, hostNetworkNavigationPorts(ctx, containerID, observed), daemonHost, lan, probeWebContext, allowed)
}

func discoverHostNetworkPortCandidates(ctx context.Context, observed types.ContainerJSON, labels map[string]string, previous []int, daemonHost, lan string, probe func(context.Context, string) bool) ([]int, bool) {
	ports, ok := discoverHostNetworkWebPortCandidates(ctx, observed, labels, previous, daemonHost, lan, probe)
	return hostNetworkPortNumbers(ports), ok
}

func hostNetworkPortNumbers(ports []containerports.Port) []int {
	var numbers []int
	for _, port := range ports {
		numbers = append(numbers, port.Number)
	}
	return numbers
}

func discoverHostNetworkWebPortCandidates(ctx context.Context, observed types.ContainerJSON, labels map[string]string, previous []int, daemonHost, lan string, probe func(context.Context, string) bool) ([]containerports.Port, bool) {
	return discoverHostNetworkWebPortCandidatesWithFilter(ctx, observed, labels, previous, daemonHost, lan, probe, nil)
}

func discoverHostNetworkWebPortCandidatesWithFilter(ctx context.Context, observed types.ContainerJSON, labels map[string]string, previous []int, daemonHost, lan string, probe func(context.Context, string) bool, allowed func(int) bool) ([]containerports.Port, bool) {
	if ctx == nil {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if ctx.Err() != nil || observed.ContainerJSONBase == nil || observed.HostConfig == nil || !strings.EqualFold(string(observed.HostConfig.NetworkMode), "host") || observed.Config == nil {
		return nil, false
	}
	ports := []int{}
	for declared := range observed.Config.ExposedPorts {
		if declared.Proto() != "tcp" {
			continue
		}
		if value, err := strconv.Atoi(declared.Port()); err == nil && value > 0 && value <= 65535 {
			ports = append(ports, value)
		}
	}
	if port := explicitNavigationLabelPort(mergeNavigationLabels(observed.Config.Labels, labels)); port > 0 && port <= 65535 {
		ports = append(ports, port)
	}
	if len(ports) > 0 {
		sort.Ints(ports)
		var declared []containerports.Port
		known := containerports.NavigationPorts(observed.Config.Image)
		for _, number := range dedupeSortedInts(ports) {
			if allowed != nil && !allowed(number) {
				continue
			}
			port := containerports.Port{Number: number, Kind: "web"}
			for _, candidate := range known {
				if candidate.Number == number {
					port = candidate
					break
				}
			}
			declared = append(declared, port)
		}
		return declared, len(declared) > 0
	}
	if observed.State == nil || !observed.State.Running {
		return nil, false
	}
	var candidates []containerports.Port
	for _, number := range previous {
		candidates = append(candidates, containerports.Port{Number: number, Kind: "web"})
	}
	candidates = append(candidates, containerports.NavigationPorts(observed.Config.Image)...)
	seen := map[int]bool{}
	for _, port := range candidates {
		if port.Number < 1 || port.Number > 65535 || seen[port.Number] || len(seen) >= 8 {
			continue
		}
		if allowed != nil && !allowed(port.Number) {
			continue
		}
		seen[port.Number] = true
		for _, target := range hostNetworkProbeTargetsWithScheme(daemonHost, lan, port.Number, port.Scheme) {
			if ctx.Err() != nil {
				return nil, false
			}
			if probe(ctx, target) {
				endpoint, _ := url.Parse(target)
				port.Scheme = endpoint.Scheme
				return []containerports.Port{port}, true
			}
		}
	}
	return nil, false
}

func hostNetworkProbeTargets(daemonHost, lan string, port int) []string {
	return hostNetworkProbeTargetsWithScheme(daemonHost, lan, port, "")
}

func hostNetworkProbeTargetsWithScheme(daemonHost, lan string, port int, scheme string) []string {
	preferred := "http"
	alternative := "https"
	if scheme == "https" {
		preferred, alternative = "https", "http"
	}
	daemon, err := url.Parse(daemonHost)
	if err != nil {
		return nil
	}
	if daemon.Scheme == "tcp" || daemon.Scheme == "http" || daemon.Scheme == "https" {
		if daemon.Hostname() == "" {
			return nil
		}
		address := net.JoinHostPort(daemon.Hostname(), strconv.Itoa(port))
		return []string{preferred + "://" + address, alternative + "://" + address}
	}
	if daemon.Scheme != "unix" && daemon.Scheme != "npipe" {
		return nil
	}
	if base, err := url.Parse(strings.TrimSpace(lan)); err == nil && (base.Scheme == "http" || base.Scheme == "https") && base.Hostname() != "" {
		address := net.JoinHostPort(base.Hostname(), strconv.Itoa(port))
		if scheme == "" && base.Scheme == "https" {
			preferred, alternative = "https", "http"
		}
		return []string{preferred + "://" + address, alternative + "://" + address}
	}
	var targets []string
	for _, host := range []string{"127.0.0.1", "host.docker.internal"} {
		address := net.JoinHostPort(host, strconv.Itoa(port))
		targets = append(targets, preferred+"://"+address, alternative+"://"+address)
	}
	return targets
}

func hostNetworkNavigationPorts(ctx context.Context, containerID string, observed types.ContainerJSON) []int {
	db := database.GetDB()
	if db == nil || observed.Config == nil {
		return nil
	}
	project := composeProjectFromLabels(observed.Config.Labels)
	service := strings.TrimSpace(observed.Config.Labels["com.docker.compose.service"])
	rows, err := db.QueryContext(ctx, `SELECT COALESCE(lan_url,''),COALESCE(wan_url,''),COALESCE(url,'') FROM navigation_items WHERE is_auto=1 AND container_id IN (?,?,?) ORDER BY id LIMIT 8`, containerID, composeServiceNavigationSourceKey(project, service), navigationComposeSourceKey(project))
	if err != nil {
		return nil
	}
	defer rows.Close()
	ports := []int{}
	for rows.Next() {
		var lan, wan, advertised string
		if rows.Scan(&lan, &wan, &advertised) != nil {
			return nil
		}
		ports = append(ports, database.ExplicitNavigationPorts(lan, wan, advertised)...)
	}
	return ports
}
