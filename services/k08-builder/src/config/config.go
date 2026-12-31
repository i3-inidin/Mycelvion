// Package config reads what the operator decides for K08.
package config

import (
	"errors"
	"regexp"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
)

// model is the form of the ID of a model (ModelId in k10.model.v1).
var model = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,62}$`)

// Judges returns the models that may judge rubrics: those of the setting JUDGES, separated by commas, the preferred
// one first. Without them people decide every rubric.
func Judges(settings *config.Reader) ([]string, error) {
	var judges []string
	for name := range strings.SplitSeq(settings.Optional("JUDGES", ""), ",") {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if !model.MatchString(name) {
			return nil, errors.New("the setting JUDGES must be a list of models of K10, separated by commas")
		}
		judges = append(judges, name)
	}
	return judges, nil
}
