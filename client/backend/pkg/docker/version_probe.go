package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/client"
)

// ProbeServerVersion reads only the daemon's unversioned /version endpoint.
// A daemon requiring a newer API than this SDK must remain diagnosable before
// a compatibility change. Reuse the normal host/socket/TLS factory, but never
// change the API version or transport of a shared pool client.
func ProbeServerVersion(parent context.Context) (types.Version, error) {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return types.Version{}, err
	}
	cli, err := createClient()
	if err != nil {
		return types.Version{}, err
	}
	defer cli.Close()
	host, err := client.ParseHostURL(cli.DaemonHost())
	if err != nil {
		return types.Version{}, errors.New("invalid Docker probe endpoint")
	}
	httpClient := cli.HTTPClient()
	endpoint := &url.URL{Scheme: "http", Host: host.Host, Path: strings.TrimRight(host.Path, "/") + "/version"}
	transport, ok := httpClient.Transport.(*http.Transport)
	if !ok {
		return types.Version{}, errors.New("unsupported Docker probe transport")
	}
	if transport.TLSClientConfig != nil || host.Scheme == "https" {
		endpoint.Scheme = "https"
	}
	switch host.Scheme {
	case "unix", "npipe":
		endpoint.Host = client.DummyHost
	case "tcp", "http", "https":
	default:
		return types.Version{}, errors.New("unsupported Docker probe endpoint")
	}
	// The SDK returns an HTTP-client copy. Do not follow a daemon/proxy redirect
	// to another host or silently downgrade TLS during a configuration decision.
	httpClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return types.Version{}, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return types.Version{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return types.Version{}, fmt.Errorf("Docker version probe returned HTTP %d", resp.StatusCode)
	}
	const maxVersionBytes = 64 * 1024
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxVersionBytes+1))
	if err != nil {
		return types.Version{}, err
	}
	if len(body) > maxVersionBytes {
		return types.Version{}, errors.New("Docker version response exceeds the probe budget")
	}
	var version *types.Version
	if err := json.Unmarshal(body, &version); err != nil || version == nil {
		return types.Version{}, errors.New("invalid Docker version response")
	}
	return *version, nil
}
