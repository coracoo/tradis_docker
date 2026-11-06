package config

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"regexp"
	"strings"
)

const iconMaxBytes = 8 << 20
const iconMaxPixels = 4 << 20

// NormalizeIconContent decides format from content, never a supplied extension.
// Decoded PNG/JPEG/GIF are reduced to one metadata-free PNG frame. WebP/ICO
// retain their binary format after bounded container validation and remain
// behind the same nosniff/sandbox response policy. SVG uses a static allowlist.
func NormalizeIconContent(raw []byte) ([]byte, string, error) {
	if len(raw) == 0 || len(raw) > iconMaxBytes {
		return nil, "", errors.New("图标为空或超过 8 MiB")
	}
	clean := bytes.TrimSpace(bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf}))
	if bytes.HasPrefix(clean, []byte("<")) {
		out, err := staticSVG(clean)
		return out, ".svg", err
	}
	if len(raw) >= 12 && string(raw[:4]) == "RIFF" && string(raw[8:12]) == "WEBP" {
		if !validWebPContainer(raw) {
			return nil, "", errors.New("WebP 容器格式无效")
		}
		return raw, ".webp", nil
	}
	if len(raw) >= 6 && bytes.Equal(raw[:4], []byte{0, 0, 1, 0}) {
		if !validICOContainer(raw) {
			return nil, "", errors.New("ICO 容器格式无效")
		}
		return raw, ".ico", nil
	}
	info, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || info.Width <= 0 || info.Height <= 0 || int64(info.Width)*int64(info.Height) > iconMaxPixels {
		return nil, "", errors.New("图标不是可解码的 PNG/JPEG/GIF/SVG/WebP/ICO，或像素尺寸过大")
	}
	if format != "png" && format != "jpeg" && format != "gif" {
		return nil, "", errors.New("不支持的图标格式")
	}
	decoded, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, "", errors.New("图标内容损坏")
	}
	var out boundedIconBuffer
	if err := png.Encode(&out, decoded); err != nil {
		return nil, "", errors.New("图标编码后超过大小限制")
	}
	return out.Bytes(), ".png", nil
}

type boundedIconBuffer struct{ bytes.Buffer }

func (b *boundedIconBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > iconMaxBytes {
		return 0, errors.New("icon too large")
	}
	return b.Buffer.Write(p)
}

func validWebPContainer(raw []byte) bool {
	if int64(binary.LittleEndian.Uint32(raw[4:8]))+8 != int64(len(raw)) {
		return false
	}
	visual := false
	for at := 12; at < len(raw); {
		if len(raw)-at < 8 {
			return false
		}
		kind := string(raw[at : at+4])
		size := int64(binary.LittleEndian.Uint32(raw[at+4 : at+8]))
		end := int64(at) + 8 + size
		if end > int64(len(raw)) {
			return false
		}
		chunk := raw[at+8 : int(end)]
		width, height := 0, 0
		switch kind {
		case "VP8 ":
			if len(chunk) < 10 || !bytes.Equal(chunk[3:6], []byte{0x9d, 1, 0x2a}) {
				return false
			}
			width = int(binary.LittleEndian.Uint16(chunk[6:8]) & 0x3fff)
			height = int(binary.LittleEndian.Uint16(chunk[8:10]) & 0x3fff)
			visual = true
		case "VP8L":
			if len(chunk) < 5 || chunk[0] != 0x2f {
				return false
			}
			bits := binary.LittleEndian.Uint32(chunk[1:5])
			width = int(bits&0x3fff) + 1
			height = int((bits>>14)&0x3fff) + 1
			visual = true
		case "VP8X":
			if len(chunk) != 10 {
				return false
			}
			width = int(chunk[4]) | int(chunk[5])<<8 | int(chunk[6])<<16
			height = int(chunk[7]) | int(chunk[8])<<8 | int(chunk[9])<<16
			width++
			height++
			visual = true
		}
		if width < 0 || height < 0 || int64(width)*int64(height) > iconMaxPixels {
			return false
		}
		at = int(end + (size & 1))
		if at > len(raw) {
			return false
		}
	}
	return visual
}
func validICOContainer(raw []byte) bool {
	count := int(binary.LittleEndian.Uint16(raw[4:6]))
	if count < 1 || count > 256 || len(raw) < 6+16*count {
		return false
	}
	for i := 0; i < count; i++ {
		at := 6 + 16*i
		size := int64(binary.LittleEndian.Uint32(raw[at+8 : at+12]))
		offset := int64(binary.LittleEndian.Uint32(raw[at+12 : at+16]))
		if size < 8 || offset < int64(6+16*count) || offset+size > int64(len(raw)) {
			return false
		}
		body := raw[int(offset):int(offset+size)]
		pngData := bytes.HasPrefix(body, []byte{137, 80, 78, 71, 13, 10, 26, 10})
		dib := len(body) >= 40 && binary.LittleEndian.Uint32(body[:4]) >= 40
		if !pngData && !dib {
			return false
		}
		if pngData {
			info, _, err := image.DecodeConfig(bytes.NewReader(body))
			if err != nil || info.Width < 1 || info.Height < 1 || info.Width > 256 || info.Height > 256 {
				return false
			}
		}
		if dib {
			width := int32(binary.LittleEndian.Uint32(body[4:8]))
			height := int32(binary.LittleEndian.Uint32(body[8:12]))
			if width < 1 || width > 256 || height < 1 || height > 512 || int64(binary.LittleEndian.Uint32(body[:4])) > int64(len(body)) {
				return false
			}
		}
	}
	return true
}

var svgElements = stringSet("svg g defs path rect circle ellipse line polyline polygon text tspan title desc linearGradient radialGradient stop clipPath mask")
var svgAttributes = stringSet("id viewBox width height x y x1 y1 x2 y2 cx cy r rx ry d points transform preserveAspectRatio fill stroke stroke-width fill-rule clip-rule opacity fill-opacity stroke-opacity stroke-linecap stroke-linejoin stroke-miterlimit stroke-dasharray stroke-dashoffset clip-path mask offset stop-color stop-opacity gradientUnits gradientTransform spreadMethod fx fy font-family font-size font-weight text-anchor dominant-baseline")
var svgFragmentPaint = regexp.MustCompile(`^url\(\s*['"]?#[A-Za-z_][A-Za-z0-9_.:-]{0,127}['"]?\s*\)$`)
var svgColor = regexp.MustCompile(`(?i)^(?:[a-z]+|#[0-9a-f]{3,8}|(?:rgb|rgba|hsl|hsla)\([0-9.% ,+\-/]+\))$`)

func stringSet(raw string) map[string]bool {
	out := map[string]bool{}
	for _, s := range strings.Fields(raw) {
		out[s] = true
	}
	return out
}
func staticSVG(raw []byte) ([]byte, error) {
	if len(raw) > 2<<20 {
		return nil, errors.New("SVG 超过 2 MiB")
	}
	dec := xml.NewDecoder(bytes.NewReader(raw))
	var out boundedIconBuffer
	enc := xml.NewEncoder(&out)
	stack := []bool{}
	roots := 0
	tokens := 0
	for {
		token, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, errors.New("SVG XML 无效")
		}
		tokens++
		if tokens > 25000 {
			return nil, errors.New("SVG 节点过多")
		}
		switch t := token.(type) {
		case xml.Directive:
			return nil, errors.New("SVG 不允许 DTD/实体声明")
		case xml.ProcInst:
			if t.Target != "xml" || roots != 0 {
				return nil, errors.New("SVG 不允许处理指令")
			}
		case xml.StartElement:
			if len(stack) >= 64 {
				return nil, errors.New("SVG 层级过深")
			}
			if len(stack) == 0 {
				roots++
				if roots != 1 || t.Name.Local != "svg" || (t.Name.Space != "" && t.Name.Space != "http://www.w3.org/2000/svg") {
					return nil, errors.New("文件不是独立 SVG")
				}
			}
			allowed := svgElements[t.Name.Local] && (t.Name.Space == "" || t.Name.Space == "http://www.w3.org/2000/svg") && (len(stack) == 0 || stack[len(stack)-1])
			stack = append(stack, allowed)
			if !allowed {
				continue
			}
			attrs := []xml.Attr{}
			if len(stack) == 1 {
				attrs = append(attrs, xml.Attr{Name: xml.Name{Local: "xmlns"}, Value: "http://www.w3.org/2000/svg"})
			}
			for _, a := range t.Attr {
				if a.Name.Space != "" || !svgAttributes[a.Name.Local] || len(a.Value) > 1<<18 || strings.ContainsAny(a.Value, "\\\x00\r\n<>\u2028\u2029") {
					continue
				}
				if a.Name.Local == "fill" || a.Name.Local == "stroke" || a.Name.Local == "stop-color" {
					if !svgColor.MatchString(a.Value) && !svgFragmentPaint.MatchString(a.Value) {
						continue
					}
				}
				if a.Name.Local == "clip-path" || a.Name.Local == "mask" {
					if a.Value != "none" && !svgFragmentPaint.MatchString(a.Value) {
						continue
					}
				}
				attrs = append(attrs, xml.Attr{Name: xml.Name{Local: a.Name.Local}, Value: a.Value})
			}
			if err := enc.EncodeToken(xml.StartElement{Name: xml.Name{Local: t.Name.Local}, Attr: attrs}); err != nil {
				return nil, err
			}
		case xml.EndElement:
			if len(stack) == 0 {
				return nil, errors.New("SVG 层级错误")
			}
			allowed := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if allowed {
				if err := enc.EncodeToken(xml.EndElement{Name: xml.Name{Local: t.Name.Local}}); err != nil {
					return nil, err
				}
			}
		case xml.CharData:
			if len(stack) > 0 && stack[len(stack)-1] {
				if err := enc.EncodeToken(t); err != nil {
					return nil, err
				}
			} else if len(stack) == 0 && len(bytes.TrimSpace(t)) > 0 {
				return nil, errors.New("SVG 根节点外存在内容")
			}
		}
	}
	if roots != 1 || len(stack) != 0 {
		return nil, errors.New("SVG 不完整")
	}
	if err := enc.Flush(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
