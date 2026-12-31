// Formats: which items have text that K09 can read.

package knowledge

import (
	"slices"
	"strings"
)

var (
	// textFamilies are the beginnings of the media types with text.
	textFamilies = []string{
		"text/",
		"application/vnd.openxmlformats-officedocument.",
		"application/vnd.oasis.opendocument.",
	}
	// textFormats are the other media types with text.
	textFormats = []string{
		"application/epub+zip", "application/json", "application/msword", "application/pdf", "application/rtf",
		"application/vnd.ms-excel", "application/vnd.ms-outlook", "application/vnd.ms-powerpoint",
		"application/xhtml+xml", "application/xml", mail,
	}
)

// HasText reports whether K09 can read text of an item of this media type. An item of another format is
// kept, but nobody finds it by its content (K09 LLD 3.1).
func HasText(mediaType string) bool {
	format := formatOf(mediaType)
	return slices.Contains(textFormats, format) || slices.ContainsFunc(textFamilies, func(family string) bool {
		return strings.HasPrefix(format, family)
	})
}

// formatOf returns a media type without its parameters and in lower case, as formats are compared.
func formatOf(mediaType string) string {
	format, _, _ := strings.Cut(mediaType, ";")
	return strings.ToLower(strings.TrimSpace(format))
}
