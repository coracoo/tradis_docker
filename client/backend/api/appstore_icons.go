package api

// Public Full/Community: a source-bound cache of catalog-registered icons.
// This endpoint never accepts a remote URL from the requesting browser.
import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"dockerpanel/backend/pkg/cloudflare"
	"dockerpanel/backend/pkg/config"
	"github.com/gin-gonic/gin"
	"golang.org/x/sync/singleflight"
)

const appStoreIconPrefix = "/api/appstore/icons/"
const appStoreIconMaxBytes = 2 << 20
const appStoreIconTTL = 24 * time.Hour
const appStoreIconRetryDelay = 5 * time.Minute

var appStoreIconKeys = regexp.MustCompile(`^[a-f0-9]{64}$`)
var appStoreIconFlights singleflight.Group
var appStoreIconSlots = make(chan struct{}, 8)
var errAppStoreIcon = errors.New("应用图标暂时不可用")

type appStoreIconEntry struct {
	Source       string    `json:"source"`
	URL          string    `json:"url"`
	Revision     string    `json:"revision"`
	ContentType  string    `json:"contentType,omitempty"`
	Data         []byte    `json:"data,omitempty"`
	Digest       string    `json:"digest,omitempty"`
	ETag         string    `json:"etag,omitempty"`
	LastModified string    `json:"lastModified,omitempty"`
	CheckedAt    time.Time `json:"checkedAt,omitempty"`
	RetryAfter   time.Time `json:"retryAfter,omitempty"`
	Failures     int       `json:"failures,omitempty"`
}

func appStoreIconSource() string {
	if client := getCDNClient(); client != nil {
		return strings.TrimRight(client.AssetBaseURL(), "/")
	}
	return strings.TrimRight(appStoreEditionFallbackAssetBase(), "/")
}

func appStoreIconHash(value string) string {
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:])
}

func (entry appStoreIconEntry) key() string {
	return appStoreIconHash(entry.Source + "\x00" + entry.URL + "\x00" + entry.Revision)
}

func appStoreIconPath(source, key string) string {
	return filepath.Join(getAppCacheDir(), "icons-v1", source, key+".json")
}

func appStoreIconAllowedURL(raw, source string) bool {
	u, err := url.Parse(raw)
	base, baseErr := url.Parse(source)
	if err != nil || baseErr != nil || base.Host == "" || base.User != nil || (base.Scheme != "https" && base.Scheme != "http") ||
		u.Host == "" || u.User != nil || u.Fragment != "" || (u.Scheme != "https" && u.Scheme != "http") ||
		!appStoreIconSafePath(u.Path) || !appStoreIconSafePath(base.Path) {
		return false
	}
	// GitHub private attachment links carry expiring credentials. They are not
	// stable catalog assets and must never be fetched or retained for retries.
	if strings.EqualFold(u.Hostname(), "private-user-images.githubusercontent.com") {
		return false
	}
	// The current catalog may reference third-party artwork. Registration binds
	// it to this source; private access is separately scoped to an explicitly
	// local configured source, never inherited by its third-party references.
	return true
}

func appStoreIconSafePath(value string) bool {
	// URL.Path is already decoded once. A residual percent escape could become
	// a traversal/separator after another decoding layer; ordinary spaces and
	// Unicode filenames remain valid. Do not silently normalize aliases.
	if strings.ContainsAny(value, "%\\\x00\r\n") {
		return false
	}
	return value == "" || value == "/" || path.Clean(value) == strings.TrimSuffix(value, "/")
}

func appStoreIconPort(u *url.URL) string {
	if u.Port() != "" {
		return u.Port()
	}
	if u.Scheme == "https" {
		return "443"
	}
	return "80"
}

func appStoreIconWithinSource(u, source *url.URL) bool {
	if u.Scheme != source.Scheme || !strings.EqualFold(u.Hostname(), source.Hostname()) || appStoreIconPort(u) != appStoreIconPort(source) || !appStoreIconSafePath(u.Path) || !appStoreIconSafePath(source.Path) {
		return false
	}
	directory := strings.TrimRight(source.Path, "/")
	return u.Path == directory || strings.HasPrefix(u.Path, directory+"/")
}

func appStoreIconPrivateSource(entry appStoreIconEntry) *url.URL {
	u, err := url.Parse(entry.URL)
	source, sourceErr := url.Parse(entry.Source)
	if err != nil || sourceErr != nil || !appStoreIconAllowedURL(entry.URL, entry.Source) || source.RawQuery != "" || source.Fragment != "" || !appStoreIconWithinSource(u, source) {
		return nil
	}
	host := strings.ToLower(source.Hostname())
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsPrivate() || ip.IsLoopback() {
			return source
		}
		return nil
	}
	if host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".lan") || !strings.Contains(host, ".") {
		return source
	}
	// A public DNS name rebinding to a private address is never local consent.
	return nil
}

func appStoreIconPrivateIPAllowed(source *url.URL, host, port string, ip net.IP) bool {
	if source == nil || !strings.EqualFold(host, source.Hostname()) || port != appStoreIconPort(source) || ip == nil {
		return false
	}
	if literal := net.ParseIP(source.Hostname()); literal != nil {
		return ip.Equal(literal) && (ip.IsPrivate() || ip.IsLoopback())
	}
	if strings.EqualFold(source.Hostname(), "localhost") {
		return ip.IsLoopback()
	}
	return ip.IsPrivate()
}

func appStoreCachedIconURL(app *App, base string) string {
	raw := strings.TrimSpace(app.Logo)
	if raw == "" {
		return ""
	}
	// Keep bundled artwork and the historical generic catalog placeholder local.
	if strings.HasPrefix(raw, "/assets/app-icons/") || strings.HasPrefix(raw, "/app-art/") {
		return raw
	}
	if u, err := url.Parse(raw); err == nil && (u.Hostname() == "bing.com" || strings.HasSuffix(u.Hostname(), ".bing.com") || u.Hostname() == "bing.net" || strings.HasSuffix(u.Hostname(), ".bing.net")) && strings.Contains(raw, "OIP-C.Yb_TWldxJ4Czo6cYCVc2nwHaEq") {
		return "/app-art/tradis-app-default.png"
	}
	source := appStoreIconSource()
	if source == "" || strings.TrimRight(cloudflare.NewCDNClient(base).AssetBaseURL(), "/") != source {
		return ""
	}
	sourceKey := appStoreIconHash(source)
	if strings.HasPrefix(raw, appStoreIconPrefix) {
		parts := strings.Split(strings.TrimPrefix(raw, appStoreIconPrefix), "/")
		if len(parts) == 2 && parts[0] == sourceKey && appStoreIconKeys.MatchString(parts[1]) {
			return raw
		}
		return ""
	}
	// Relative /uploads URLs use the current edition's resolved asset base.
	raw = resolveAppStoreAssetURL(raw, base)
	if source == "" || !appStoreIconAllowedURL(raw, source) {
		return ""
	}
	entry := appStoreIconEntry{Source: source, URL: raw, Revision: app.Version + "\x00" + app.UpdatedAt.UTC().Format(time.RFC3339Nano)}
	key := entry.key()
	filename := appStoreIconPath(sourceKey, key)
	_, err, _ := appStoreIconFlights.Do(filename, func() (any, error) {
		if _, err := os.Stat(filename); err == nil {
			return nil, nil
		}
		return nil, writeAppStoreIcon(filename, entry)
	})
	if err != nil {
		return ""
	}
	return appStoreIconPrefix + sourceKey + "/" + key
}

func writeAppStoreIcon(filename string, entry appStoreIconEntry) error {
	if err := os.MkdirAll(filepath.Dir(filename), 0755); err != nil {
		return err
	}
	data, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(filename), ".icon-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err = file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), filename)
}

func readAppStoreIcon(filename, source, key string) (appStoreIconEntry, error) {
	var entry appStoreIconEntry
	file, err := os.Open(filename)
	if err != nil {
		return entry, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 12<<20))
	if err != nil || json.Unmarshal(data, &entry) != nil || entry.Source != source || entry.key() != key || !appStoreIconAllowedURL(entry.URL, source) {
		return appStoreIconEntry{}, errAppStoreIcon
	}
	if len(entry.Data) > 0 && (len(entry.Data) > 8<<20 || entry.Digest != appStoreIconHash(string(entry.Data))) {
		return appStoreIconEntry{}, errAppStoreIcon
	}
	return entry, nil
}

func appStoreIconResource(registered appStoreIconEntry) (appStoreIconEntry, string, error) {
	// Browser URLs retain the template revision. The durable body and cooldown
	// belong to the source and exact artwork URL, shared by every revision.
	resource := registered
	resource.Revision = ""
	sourceKey, key := appStoreIconHash(resource.Source), resource.key()
	filename := filepath.Join(getAppCacheDir(), "icons-v1", sourceKey, "resources", key+".json")
	if stored, err := readAppStoreIcon(filename, resource.Source, key); err == nil {
		return stored, filename, nil
	}
	result, err, _ := appStoreIconFlights.Do(filename+":init", func() (any, error) {
		if stored, err := readAppStoreIcon(filename, resource.Source, key); err == nil {
			return stored, nil
		}
		// Adopt verified legacy bodies without downloading them again after an
		// upgrade or template update. Never inspect a previous source directory.
		files, _ := os.ReadDir(filepath.Dir(filepath.Dir(filename)))
		for _, file := range files {
			candidateKey := strings.TrimSuffix(file.Name(), ".json")
			if file.IsDir() || !strings.HasSuffix(file.Name(), ".json") || !appStoreIconKeys.MatchString(candidateKey) {
				continue
			}
			candidate, readErr := readAppStoreIcon(filepath.Join(filepath.Dir(filepath.Dir(filename)), file.Name()), resource.Source, candidateKey)
			if readErr != nil || candidate.URL != resource.URL {
				continue
			}
			if len(candidate.Data) > 0 && (len(resource.Data) == 0 || candidate.CheckedAt.After(resource.CheckedAt)) {
				resource.ContentType, resource.Data, resource.Digest = candidate.ContentType, candidate.Data, candidate.Digest
				resource.ETag, resource.LastModified, resource.CheckedAt = candidate.ETag, candidate.LastModified, candidate.CheckedAt
			}
			if candidate.RetryAfter.After(resource.RetryAfter) {
				resource.RetryAfter, resource.Failures = candidate.RetryAfter, candidate.Failures
			}
		}
		return resource, writeAppStoreIcon(filename, resource)
	})
	return result.(appStoreIconEntry), filename, err
}

func refreshAppStoreIcon(filename string, resource appStoreIconEntry) <-chan singleflight.Result {
	return appStoreIconFlights.DoChan(filename, func() (any, error) {
		current, err := readAppStoreIcon(filename, resource.Source, resource.key())
		if err != nil {
			return resource, err
		}
		if (len(current.Data) > 0 && time.Since(current.CheckedAt) < appStoreIconTTL) || time.Now().Before(current.RetryAfter) {
			return current, nil
		}
		// A bounded shared download survives a disconnected browser. Revisions
		// and concurrent cards wait on the same resource rather than its aliases.
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		updated, downloadErr := downloadAppStoreIcon(ctx, current)
		if downloadErr != nil {
			updated = current
			updated.Failures = min(max(current.Failures, 0), 9) + 1
			delay := min(appStoreIconRetryDelay*time.Duration(1<<uint(updated.Failures-1)), appStoreIconTTL)
			updated.RetryAfter = time.Now().Add(delay)
		}
		// A cache write failure must not discard a usable, verified body.
		return updated, writeAppStoreIcon(filename, updated)
	})
}

func appStoreIconUnavailable(c *gin.Context, retryAfter time.Time) {
	seconds := int((time.Until(retryAfter) + time.Second - 1) / time.Second)
	if seconds < 1 {
		seconds = int(appStoreIconRetryDelay / time.Second)
	}
	c.Header("Cache-Control", "private, max-age="+strconv.Itoa(min(seconds, int(appStoreIconRetryDelay/time.Second))))
	c.Header("Retry-After", strconv.Itoa(seconds))
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Referrer-Policy", "no-referrer")
	// An optional unavailable image has no representation. A short cacheable
	// miss lets the existing image error fallback run without repeated 502s.
	c.Status(http.StatusNoContent)
}

func getAppStoreIcon(c *gin.Context) {
	sourceKey, key := c.Param("source"), c.Param("key")
	source := appStoreIconSource()
	if source == "" || !appStoreIconKeys.MatchString(sourceKey) || !appStoreIconKeys.MatchString(key) || sourceKey != appStoreIconHash(source) {
		c.Status(http.StatusNotFound)
		return
	}
	filename := appStoreIconPath(sourceKey, key)
	registered, err := readAppStoreIcon(filename, source, key)
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	entry, resourceFilename, cacheErr := appStoreIconResource(registered)
	if cacheErr == nil && !time.Now().Before(entry.RetryAfter) && (len(entry.Data) == 0 || time.Since(entry.CheckedAt) >= appStoreIconTTL) {
		pending := refreshAppStoreIcon(resourceFilename, entry)
		// Stale content is immediately usable while its shared revalidation runs.
		if len(entry.Data) == 0 {
			select {
			case <-c.Request.Context().Done():
				return
			case result := <-pending:
				entry = result.Val.(appStoreIconEntry)
			}
		}
	}
	if len(entry.Data) == 0 {
		appStoreIconUnavailable(c, entry.RetryAfter)
		return
	}
	c.Header("Cache-Control", "private, max-age=86400")
	if time.Now().Before(entry.RetryAfter) || time.Since(entry.CheckedAt) >= appStoreIconTTL {
		c.Header("Cache-Control", "private, max-age=300")
	}
	c.Header("Content-Type", entry.ContentType)
	c.Header("ETag", `"`+entry.Digest+`"`)
	c.Header("Content-Security-Policy", "sandbox; default-src 'none'; style-src 'unsafe-inline'")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Referrer-Policy", "no-referrer")
	http.ServeContent(c.Writer, c.Request, key, entry.CheckedAt, bytes.NewReader(entry.Data))
}

var appStoreIconClient = func(entry appStoreIconEntry) *http.Client {
	return newAppStoreIconClient(net.DefaultResolver.LookupIPAddr, (&net.Dialer{Timeout: 5 * time.Second}).DialContext, appStoreIconPrivateSource(entry))
}

func downloadAppStoreIcon(ctx context.Context, entry appStoreIconEntry) (appStoreIconEntry, error) {
	select {
	case appStoreIconSlots <- struct{}{}:
		defer func() { <-appStoreIconSlots }()
	case <-ctx.Done():
		return entry, ctx.Err()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, entry.URL, nil)
	if err != nil {
		return entry, err
	}
	if entry.ETag != "" {
		req.Header.Set("If-None-Match", entry.ETag)
	}
	if entry.LastModified != "" {
		req.Header.Set("If-Modified-Since", entry.LastModified)
	}
	client := appStoreIconClient(entry)
	privateSource := appStoreIconPrivateSource(entry)
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) >= 4 || !appStoreIconAllowedURL(next.URL.String(), entry.Source) || (req.URL.Scheme == "https" && next.URL.Scheme != "https") {
			return errAppStoreIcon
		}
		if privateSource != nil && strings.EqualFold(next.URL.Hostname(), privateSource.Hostname()) && appStoreIconPort(next.URL) == appStoreIconPort(privateSource) && !appStoreIconWithinSource(next.URL, privateSource) {
			return errAppStoreIcon
		}
		return nil
	}
	response, err := client.Do(req)
	if err != nil {
		return entry, errAppStoreIcon
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotModified && len(entry.Data) > 0 {
		entry.CheckedAt, entry.RetryAfter = time.Now(), time.Time{}
		entry.Failures = 0
		return entry, nil
	}
	contentType, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	allowed := map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true, "image/svg+xml": true, "image/x-icon": true, "image/vnd.microsoft.icon": true}
	if response.StatusCode != http.StatusOK || !allowed[contentType] || response.ContentLength > appStoreIconMaxBytes {
		return entry, errAppStoreIcon
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, appStoreIconMaxBytes+1))
	if err != nil || len(raw) > appStoreIconMaxBytes {
		return entry, errAppStoreIcon
	}
	clean, ext, err := config.NormalizeIconContent(raw)
	if err != nil {
		return entry, errAppStoreIcon
	}
	entry.ContentType = map[string]string{".png": "image/png", ".svg": "image/svg+xml", ".webp": "image/webp", ".ico": "image/x-icon"}[ext]
	if entry.ContentType == "" {
		return entry, errAppStoreIcon
	}
	entry.Data, entry.Digest = clean, appStoreIconHash(string(clean))
	entry.CheckedAt, entry.RetryAfter = time.Now(), time.Time{}
	entry.Failures = 0
	entry.ETag, entry.LastModified = response.Header.Get("ETag"), response.Header.Get("Last-Modified")
	return entry, nil
}

func appStoreIconPublicIP(ip net.IP) bool {
	if ip == nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return false
	}
	for _, cidr := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "198.18.0.0/15", "240.0.0.0/4", "64:ff9b::/96", "64:ff9b:1::/48", "2002::/16"} {
		_, block, _ := net.ParseCIDR(cidr)
		if block.Contains(ip) {
			return false
		}
	}
	return true
}

func newAppStoreIconClient(resolve func(context.Context, string) ([]net.IPAddr, error), dial func(context.Context, string, string) (net.Conn, error), privateSource *url.URL) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DisableKeepAlives = true
	transport.MaxResponseHeaderBytes = 1 << 20
	transport.TLSHandshakeTimeout, transport.ResponseHeaderTimeout = 5*time.Second, 10*time.Second
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		addresses, err := resolve(ctx, host)
		if err != nil || len(addresses) == 0 {
			return nil, errAppStoreIcon
		}
		for _, resolved := range addresses {
			if resolved.Zone != "" || (!appStoreIconPublicIP(resolved.IP) && !appStoreIconPrivateIPAllowed(privateSource, host, port, resolved.IP)) {
				return nil, errAppStoreIcon
			}
		}
		for _, resolved := range addresses {
			connection, dialErr := dial(ctx, network, net.JoinHostPort(resolved.IP.String(), port))
			if dialErr == nil {
				return connection, nil
			}
			err = dialErr
		}
		return nil, err
	}
	return &http.Client{Transport: transport, Timeout: 15 * time.Second}
}
