// What the stand writes before anything starts: a directory for everything a container keeps, passwords,
// the configuration documents of the units, the outside world and the file for Compose.

package containers

import (
	"crypto/rand"
	"os"

	"github.com/i3-inidin/Mycelvion/tools/stand/src/outside"
)

// access says who may connect to the database: somebody with a certificate and a password.
const access = "local all all trust\nhostssl all all all scram-sha-256 clientcert=verify-ca\n"

// prepare writes all files that are known before the start.
func (s *Stand) prepare() error {
	for _, each := range s.directories() {
		if err := os.MkdirAll(s.path(each), 0o700); err != nil {
			return err
		}
	}
	if err := outside.Create(s.path("outside"), s.installation.Groups); err != nil {
		return err
	}
	documents, err := s.documents()
	if err != nil {
		return err
	}
	for name, text := range documents {
		if err := os.WriteFile(s.path(name), text, 0o600); err != nil {
			return err
		}
	}
	if err := s.listAudiences(); err != nil {
		return err
	}
	return s.writeFiles()
}

// directories returns the directories that containers see and those the stand itself needs.
func (s *Stand) directories() []string {
	needed := []string{
		"authority", "enrolment", "acting", "data/" + databaseName, "data/" + eventsName,
		"programs/" + databaseName, "programs/" + eventsName, "programs/" + administrator,
		readinessFiles,
	}
	for _, unit := range s.installation.Units {
		for _, place := range unit.Places() {
			needed = append(needed, "identity/"+place, "enrolment/"+place)
			for _, each := range unit.Volumes {
				needed = append(needed, kept(place, each))
			}
		}
		if unit.Keeper != "" {
			needed = append(needed, "database/"+unit.Keeper)
		}
		if unit.Configuration != "" {
			needed = append(needed, "configuration/"+unit.Workload)
		}
	}
	return needed
}

// documents returns the contents of the files by their names.
func (s *Stand) documents() (map[string][]byte, error) {
	content, err := s.composeFile()
	if err != nil {
		return nil, err
	}
	documents := map[string][]byte{
		"compose.json":                              content,
		"programs/" + databaseName + "/password":    []byte(rand.Text()),
		"programs/" + databaseName + "/access.conf": []byte(access),
	}
	for _, unit := range s.installation.Units {
		if unit.Keeper != "" {
			documents["database/"+unit.Keeper+"/password"] = []byte(rand.Text())
		}
		if unit.Configuration == "" {
			continue
		}
		documents["configuration/"+unit.Workload+"/configuration.json"], err = outside.Fill(
			s.path("outside"), unit.Document)
		if err != nil {
			return nil, err
		}
	}
	return documents, nil
}
