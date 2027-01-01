// The list of who gets tokens for whom, for the configuration of K02.

package api

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-installation"
)

// Audiences returns the list as a JSON document with this one member, a line for each component, so that a review
// shows what a release changes.
func Audiences(listed []installation.Audience) (string, error) {
	lines := make([]string, len(listed))
	for index, each := range listed {
		line, err := json.Marshal(each, jsontext.SpaceAfterColon(true), jsontext.SpaceAfterComma(true))
		if err != nil {
			return "", err
		}
		lines[index] = "    " + string(line)
	}
	return "{\n  \"audiences\": [\n" + strings.Join(lines, ",\n") + "\n  ]\n}\n", nil
}
