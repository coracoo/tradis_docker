package config

import (
	"net/http"
	"strings"
)

// ProtectUserAssetResponse applies to user images and bundled project icons.
// In particular a directly opened SVG must not become an authenticated
// same-origin document. This is containment, not an SVG sanitizer. Static
// vector/raster images remain usable; external subresources and scripts do not.
// Keep application HTML/JS outside this policy or the Vue shell cannot boot.
func ProtectUserAssetResponse(header http.Header, requestPath string) {
	asset := false
	for _, prefix := range []string{"/data/pic", "/uploads/icons", "/assets/app-icons"} {
		if requestPath == prefix || strings.HasPrefix(requestPath, prefix+"/") {
			asset = true
			break
		}
	}
	if !asset {
		return
	}
	header.Set("Content-Security-Policy", "sandbox; default-src 'none'; style-src 'unsafe-inline'")
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Referrer-Policy", "no-referrer")
}
