package api

import (
	"net/http"
	"net/http/httputil"
	"net/url"
)

// The no-auth helper has its own trust boundary; this proxy is public/local in
// both editions and is only reached after the panel's administrator check.
func newVolumeBrowserProxy(target *url.URL, subPath string) *httputil.ReverseProxy {
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.ModifyResponse = isolateVolumeBrowserResponse
	proxy.Director = func(req *http.Request) {
		req.URL.Scheme = target.Scheme
		req.URL.Host = target.Host
		req.URL.Path = subPath
		req.URL.RawPath = ""
		req.Host = target.Host
		// No ambient panel authentication belongs here. Even with FB_NOAUTH,
		// FileBrowser requires its own login-issued X-Auth JWT for file APIs.
		// Allow that helper header and file-transfer headers only. A denylist
		// misses custom auth headers and noncanonical keys supplied by callers.
		for key := range req.Header {
			switch http.CanonicalHeaderKey(key) {
			case "Accept", "Accept-Encoding", "Accept-Language", "User-Agent",
				"Content-Type", "Content-Length", "Content-Range", "Content-Disposition",
				"Range", "If-Range", "If-Match", "If-None-Match", "If-Modified-Since",
				"If-Unmodified-Since", "Cache-Control", "X-Auth":
			default:
				delete(req.Header, key)
			}
		}
		// ReverseProxy otherwise recreates this identity header after Director.
		req.Header["X-Forwarded-For"] = nil
	}
	// Filter at the transport boundary: volumeBrowseProxy installs its own
	// ModifyResponse for HTML rewriting, which must not replace this filter.
	proxy.Transport = volumeBrowserCookieTransport{base: http.DefaultTransport}
	return proxy
}

// The helper must not create or replace cookies on the panel's origin.
func isolateVolumeBrowserResponse(resp *http.Response) error {
	resp.Header.Del("Set-Cookie")
	resp.Header.Del("Set-Cookie2")
	return nil
}

// Reuse the standard shared transport; do not allocate a new connection pool.
// No-auth helper responses must not overwrite any cookie on the panel origin.
type volumeBrowserCookieTransport struct{ base http.RoundTripper }

func (t volumeBrowserCookieTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if resp != nil {
		for key := range resp.Header {
			switch http.CanonicalHeaderKey(key) {
			case "Set-Cookie", "Set-Cookie2":
				delete(resp.Header, key)
			}
		}
	}
	return resp, err
}
