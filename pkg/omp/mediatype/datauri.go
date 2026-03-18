// Package mediatype provides utilities for parsing data URIs used in
// multimodal content (e.g., "data:image/jpeg;base64,...").
package mediatype

import "strings"

// ParseDataURI splits a data URI into its media type and base64-encoded data.
// Returns empty strings if the URI is not a valid base64 data URI.
func ParseDataURI(uri string) (mimeType, data string, ok bool) {
	// Expected format: data:<mediatype>;base64,<data>
	if !strings.HasPrefix(uri, "data:") {
		return "", "", false
	}
	rest := uri[len("data:"):]
	semicolon := strings.Index(rest, ";base64,")
	if semicolon < 0 {
		return "", "", false
	}
	return rest[:semicolon], rest[semicolon+len(";base64,"):], true
}

// IsDataURI reports whether the string is a base64 data URI.
func IsDataURI(uri string) bool {
	return strings.HasPrefix(uri, "data:") && strings.Contains(uri, ";base64,")
}
