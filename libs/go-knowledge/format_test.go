// Tests of the formats whose text K09 can read.

package knowledge_test

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
)

func TestFormatsWithText(t *testing.T) {
	for mediaType, expected := range map[string]bool{
		"text/plain": true, "text/html; charset=utf-8": true, "Application/PDF": true, "message/rfc822": true,
		"application/vnd.openxmlformats-officedocument.wordprocessingml.document": true,
		"application/vnd.oasis.opendocument.text":                                 true, "application/msword": true,
		"application/octet-stream": false, "image/png": false, "video/mp4": false, "textual/plain": false, "": false,
	} {
		if found := knowledge.HasText(mediaType); found != expected {
			t.Errorf("%q has text: %t", mediaType, found)
		}
	}
}
