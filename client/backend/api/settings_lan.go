package api

// Public: identify the panel's own host, never the selected remote Docker host.
import (
	"context"
	"dockerpanel/backend/pkg/docker"
	"net"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

func getLANAddresses(c *gin.Context) {
	result := gin.H{"addresses": []string{}, "suggested": ""}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
	defer cancel()
	self := detectSelfContainerID()
	if self == "" {
		c.JSON(http.StatusOK, result)
		return
	}
	cli, err := docker.NewDockerClientWithContext(ctx)
	if err != nil {
		c.JSON(http.StatusOK, result)
		return
	}
	defer cli.Close()
	view, err := cli.ContainerInspect(ctx, self)
	if err != nil || view.ContainerJSONBase == nil || view.HostConfig == nil || view.HostConfig.NetworkMode != "host" {
		c.JSON(http.StatusOK, result)
		return
	}
	interfaces, err := net.Interfaces()
	if err != nil {
		c.JSON(http.StatusOK, result)
		return
	}
	addresses := lanAddressCandidates(interfaces, func(i net.Interface) ([]net.Addr, error) { return i.Addrs() })
	result["addresses"] = addresses
	local, _ := c.Request.Context().Value(http.LocalAddrContextKey).(net.Addr)
	result["suggested"] = preferredLANAddress(addresses, local)
	c.JSON(http.StatusOK, result)
}

func lanAddressCandidates(interfaces []net.Interface, read func(net.Interface) ([]net.Addr, error)) []string {
	seen := map[string]bool{}
	result := []string{}
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		virtual := false
		for _, prefix := range []string{"docker", "veth", "br-", "virbr", "tun", "tap", "tailscale", "wg"} {
			if strings.HasPrefix(iface.Name, prefix) {
				virtual = true
				break
			}
		}
		if virtual {
			continue
		}
		addrs, err := read(iface)
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ip, _, err := net.ParseCIDR(addr.String())
			if err != nil || ip.To4() == nil || !ip.IsPrivate() {
				continue
			}
			value := "http://" + ip.String()
			if !seen[value] {
				seen[value] = true
				result = append(result, value)
			}
		}
	}
	sort.Strings(result)
	return result
}

func preferredLANAddress(addresses []string, local net.Addr) string {
	if local != nil {
		host, _, err := net.SplitHostPort(local.String())
		if err == nil {
			for _, candidate := range addresses {
				if candidate == "http://"+host {
					return candidate
				}
			}
		}
	}
	if len(addresses) == 1 {
		return addresses[0]
	}
	return ""
}
