package api

// Public Full/Community: adapt pinned Dufs metadata to panel authentication.
import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
)

const dufsUIResponseLimit = 2 << 20
const dufsIndexResponseLimit = 32 << 20

var errDufsIndexTooLarge = errors.New("Dufs directory index too large")

// Only Dufs-generated metadata is rewritten. Raw JSON files have a disposition
// and file transfers, including partial responses, must remain streamed.
func adaptDufsVolumeJSON(resp *http.Response, prefixes ...string) error {
	contentType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if resp.StatusCode != http.StatusOK || contentType != "application/json" || resp.Header.Get("Content-Disposition") != "" || resp.Request == nil || resp.Request.Method == http.MethodHead {
		return nil
	}
	if _, present := resp.Request.URL.Query()["json"]; !present {
		return nil
	}
	if encoding := resp.Header.Get("Content-Encoding"); encoding != "" && !strings.EqualFold(encoding, "identity") {
		return errors.New("unexpected encoded Dufs metadata")
	}
	if resp.Body == nil {
		return errors.New("missing Dufs metadata")
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, dufsIndexResponseLimit+1))
	if len(body) > dufsIndexResponseLimit {
		return errDufsIndexTooLarge
	}
	if err != nil {
		return errors.New("invalid Dufs metadata size")
	}
	var data map[string]json.RawMessage
	if err := json.Unmarshal(body, &data); err != nil || data == nil {
		return errors.New("invalid Dufs metadata")
	}
	if kind := string(data["kind"]); kind == `"Index"` {
		data["auth"] = json.RawMessage("false")
		data["user"] = json.RawMessage("null")
		rewriteDufsPublicPrefix(data, prefixes)
		body, err = json.Marshal(data)
		if err != nil {
			return err
		}
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	resp.ContentLength = int64(len(body))
	resp.Header.Set("Content-Length", strconv.Itoa(len(body)))
	resp.Header.Del("ETag")
	resp.Header.Del("Content-MD5")
	return nil
}

func adaptDufsVolumeUI(resp *http.Response, prefixes ...string) error {
	contentType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if resp.StatusCode != http.StatusOK || contentType != "text/html" || resp.Header.Get("Content-Disposition") != "" || (resp.Request != nil && resp.Request.Method == http.MethodHead) {
		return nil
	}
	if encoding := resp.Header.Get("Content-Encoding"); encoding != "" && !strings.EqualFold(encoding, "identity") {
		return errors.New("unexpected encoded Dufs UI response")
	}
	if resp.Body == nil {
		return errors.New("missing Dufs UI response")
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, dufsUIResponseLimit+1))
	if err != nil || len(body) > dufsUIResponseLimit {
		return errors.New("invalid Dufs UI response size")
	}
	const startTag = `<template id="index-data">`
	const endTag = `</template>`
	if bytes.Count(body, []byte(startTag)) != 1 {
		return errors.New("missing Dufs UI data")
	}
	start := bytes.Index(body, []byte(startTag)) + len(startTag)
	endOffset := bytes.Index(body[start:], []byte(endTag))
	if endOffset < 0 {
		return errors.New("invalid Dufs UI data boundary")
	}
	end := start + endOffset
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(body[start:end])))
	if err != nil {
		return errors.New("invalid Dufs UI data encoding")
	}
	var data map[string]json.RawMessage
	if err := json.Unmarshal(decoded, &data); err != nil || data == nil {
		return errors.New("invalid Dufs UI data")
	}
	var kind string
	if err := json.Unmarshal(data["kind"], &kind); err != nil || (kind != "Index" && kind != "Edit" && kind != "View") {
		return errors.New("unexpected Dufs UI page")
	}
	// Dufs gates its login controls on auth and token-based downloads on user.
	// The panel authenticates every request; native same-origin downloads need
	// neither helper credentials nor share tokens in the browser.
	data["auth"] = json.RawMessage("false")
	data["user"] = json.RawMessage("null")
	rewriteDufsPublicPrefix(data, prefixes)
	encoded, err := json.Marshal(data)
	if err != nil {
		return errors.New("cannot adapt Dufs UI data")
	}
	var output bytes.Buffer
	output.Write(body[:start])
	output.WriteString(base64.StdEncoding.EncodeToString(encoded))
	output.Write(body[end:])
	html := output.Bytes()
	if len(prefixes) == 2 && prefixes[0] != prefixes[1] {
		// Only built-in HTML reaches here. Its static asset URLs live outside the
		// encoded data block; user file bodies are excluded by disposition above.
		html = bytes.ReplaceAll(html, []byte(prefixes[0]), []byte(prefixes[1]))
	}
	resp.Body = io.NopCloser(bytes.NewReader(html))
	resp.ContentLength = int64(len(html))
	resp.Header.Set("Content-Length", strconv.Itoa(len(html)))
	resp.Header.Del("Content-Encoding")
	resp.Header.Del("ETag")
	resp.Header.Del("Content-MD5")
	return nil
}

func rewriteDufsPublicPrefix(data map[string]json.RawMessage, prefixes []string) {
	if len(prefixes) != 2 || prefixes[0] == prefixes[1] {
		return
	}
	for _, key := range []string{"href", "uri_prefix"} {
		var value string
		if json.Unmarshal(data[key], &value) == nil && strings.HasPrefix(value, prefixes[0]) {
			data[key], _ = json.Marshal(prefixes[1] + strings.TrimPrefix(value, prefixes[0]))
		}
	}
}
