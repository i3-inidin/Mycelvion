// Formats by the endings of names. The table is here because the image has none of the system.

package directory

import (
	"path"
	"strings"
)

const (
	office   = "application/vnd.openxmlformats-officedocument."
	document = "application/vnd.oasis.opendocument."
	// unknown is the format of a file about which its name says nothing. K09 keeps it, and nobody finds it by
	// its content.
	unknown = "application/octet-stream"
)

// formats are those with text that K09 can read, and pictures.
var formats = map[string]string{
	".csv":  "text/csv",
	".doc":  "application/msword",
	".docx": office + "wordprocessingml.document",
	".eml":  "message/rfc822",
	".epub": "application/epub+zip",
	".htm":  "text/html",
	".html": "text/html",
	".jpeg": "image/jpeg",
	".jpg":  "image/jpeg",
	".json": "application/json",
	".log":  "text/plain",
	".md":   "text/markdown",
	".msg":  "application/vnd.ms-outlook",
	".odp":  document + "presentation",
	".ods":  document + "spreadsheet",
	".odt":  document + "text",
	".pdf":  "application/pdf",
	".png":  "image/png",
	".ppt":  "application/vnd.ms-powerpoint",
	".pptx": office + "presentationml.presentation",
	".rtf":  "application/rtf",
	".txt":  "text/plain",
	".xls":  "application/vnd.ms-excel",
	".xlsx": office + "spreadsheetml.sheet",
	".xml":  "application/xml",
}

// mediaType returns the format of a file with this name.
func mediaType(name string) string {
	if known := formats[strings.ToLower(path.Ext(name))]; known != "" {
		return known
	}
	return unknown
}
