// Package artifact validates plugin display icons inside a package.
package artifact

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"unicode/utf8"
)

// MaxIconSize bounds the bytes copied into every template list response.
const MaxIconSize = 256 << 10

const (
	IconContentTypePNG  = "image/png"
	IconContentTypeSVG  = "image/svg+xml"
	IconContentTypeWebP = "image/webp"
)

// Icon is the verified display image declared by a v2 manifest.
type Icon struct {
	Data        []byte
	ContentType string
	SHA256      string
}

func readIcon(name string, data []byte) (Icon, error) {
	if len(data) == 0 || len(data) > MaxIconSize {
		return Icon{}, fmt.Errorf("icon %q must be a non-empty image no larger than %d KiB", name, MaxIconSize>>10)
	}
	var contentType string
	switch strings.ToLower(path.Ext(name)) {
	case ".png":
		if !bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
			return Icon{}, fmt.Errorf("icon %q does not contain PNG data", name)
		}
		contentType = IconContentTypePNG
	case ".webp":
		if len(data) < 12 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
			return Icon{}, fmt.Errorf("icon %q does not contain WebP data", name)
		}
		contentType = IconContentTypeWebP
	case ".svg":
		trimmed := bytes.TrimSpace(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")))
		if !utf8.Valid(trimmed) {
			return Icon{}, fmt.Errorf("icon %q must be UTF-8 SVG text", name)
		}
		decoder := xml.NewDecoder(bytes.NewReader(trimmed))
		for {
			token, err := decoder.Token()
			if errors.Is(err, io.EOF) {
				return Icon{}, fmt.Errorf("icon %q has no SVG root element", name)
			}
			if err != nil {
				return Icon{}, fmt.Errorf("icon %q is not valid SVG XML: %w", name, err)
			}
			start, ok := token.(xml.StartElement)
			if !ok {
				continue
			}
			if start.Name.Local != "svg" {
				return Icon{}, fmt.Errorf("icon %q root element must be svg", name)
			}
			break
		}
		contentType = IconContentTypeSVG
	default:
		return Icon{}, fmt.Errorf("icon %q must use .svg, .png or .webp", name)
	}
	sum := sha256.Sum256(data)
	return Icon{
		Data:        append([]byte(nil), data...),
		ContentType: contentType,
		SHA256:      "sha256:" + hex.EncodeToString(sum[:]),
	}, nil
}
