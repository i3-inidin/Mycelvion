// The installation as a file for Docker Compose, which reads JSON as well.

package containers

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/tools/stand/src/installation"
)

const (
	databaseImage = "postgres:18.7-trixie@sha256:6ffe8a1f493d046f17c6ba72238347d9b9c63bf90d1dd385ecee394942eaf8bc"
	eventsImage   = "nats:2.15.4-alpine3.25@sha256:fa092d225d8f01cf6a2e8dd0cb51f2dc9457a4cabc47996c18eb1c0bd79aa523"

	// platform is the network of all units; it has no way to the outside. Only a unit whose
	// description names something outside is also in the other one.
	platform = "platform"
	outside  = "outside"
	subnet   = "172.31.77.0/24"
	// firstHost is the last part of the first address in the subnet that a container gets.
	firstHost = 10
	// port is where every unit of ours answers.
	port = "8443"
)

// file is the part of the Compose format the stand uses.
type file struct {
	Name     string             `json:"name"`
	Networks map[string]network `json:"networks"`
	Services map[string]service `json:"services"`
}

type network struct {
	Internal bool           `json:"internal,omitzero"`
	IPAM     map[string]any `json:"ipam,omitzero"`
}

type service struct {
	Image       string                `json:"image"`
	User        string                `json:"user"`
	Command     []string              `json:"command,omitzero"`
	Environment map[string]string     `json:"environment,omitzero"`
	Volumes     []volume              `json:"volumes,omitzero"`
	Networks    map[string]attachment `json:"networks"`
	Temporary   []string              `json:"tmpfs,omitzero"`
	ReadOnly    bool                  `json:"read_only"`
	Dropped     []string              `json:"cap_drop"`
	Security    []string              `json:"security_opt"`
	Memory      string                `json:"mem_limit"`
	Processes   int                   `json:"pids_limit"`
}

type volume struct {
	Type     string `json:"type"`
	Source   string `json:"source"`
	Target   string `json:"target"`
	ReadOnly bool   `json:"read_only,omitzero"`
}

type attachment struct {
	Address string `json:"ipv4_address,omitzero"`
}

// compose returns the file for the whole installation.
func (s *Stand) composeFile() ([]byte, error) {
	content := file{
		Name: "mycelvion",
		Networks: map[string]network{platform: {
			Internal: true, IPAM: map[string]any{"config": []map[string]string{{"subnet": subnet}}},
		}},
		Services: map[string]service{databaseName: s.database(), eventsName: s.events()},
	}
	for _, unit := range s.installation.Units {
		described := s.unit(unit)
		if unit.Outside != "" {
			described.Networks[outside] = attachment{}
			content.Networks[outside] = network{}
		}
		content.Services[unit.Workload] = described
	}
	return json.Marshal(content, json.Deterministic(true), jsontext.Multiline(true))
}

// container returns what every container has: the rights of whoever runs the stand, so that both
// sides can use the shared directories, and nothing beyond them.
func (s *Stand) container(name, image string) service {
	return service{
		Image: image, User: s.user, ReadOnly: true, Dropped: []string{"ALL"},
		Security: []string{"no-new-privileges:true"}, Memory: "512m", Processes: 512,
		Networks: map[string]attachment{platform: {Address: s.host(name)}},
	}
}

// unit returns the container of one of our units with its settings and only its own directories.
func (s *Stand) unit(unit installation.Unit) service {
	described := s.container(unit.Workload, "mycelvion/"+unit.Name+":"+s.tag)
	described.Environment = map[string]string{}
	for name, value := range s.settings(unit) {
		described.Environment["MYCELVION_"+strings.ToUpper(unit.Component())+"_"+name] = value
	}
	if unit.Workload == Authority {
		described.Volumes = []volume{s.mount("authority", "/data/authority"), s.mount("enrolment", "/data/enrolment")}
		return described
	}
	described.Volumes = []volume{
		s.input("enrolment/"+unit.Workload, "/run/enrolment"), s.mount("identity/"+unit.Workload, "/run/identity"),
	}
	if unit.Database {
		described.Volumes = append(described.Volumes, s.input("database/"+unit.Workload, "/run/database"))
	}
	return described
}

// settings returns the settings of a unit without the prefix of its component. All of them follow
// from its description.
func (s *Stand) settings(unit installation.Unit) map[string]string {
	settings := map[string]string{"INSTALLATION": Name, "PROFILE": "development"}
	if unit.Workload == Authority {
		settings["AUTHORITY_DIR"], settings["CREDENTIAL_DIR"] = "/data/authority", "/data/enrolment"
		names := slices.DeleteFunc(s.names(), func(name string) bool { return name == Authority })
		settings["COMPONENTS"] = strings.Join(names, ",")
		return settings
	}
	settings["K22_ADDRESS"] = "https://" + Authority + ":" + port
	settings["K22_CREDENTIAL_FILE"] = "/run/enrolment/credential"
	settings["K22_BUNDLE_KEY_FILE"] = "/run/enrolment/bundle-key.pem"
	settings["STATE_DIR"] = "/run/identity"
	for _, name := range unit.Calls {
		provider := s.installation.Provider(name)
		address := "https://" + provider + ":" + port
		settings[strings.ToUpper(strings.ReplaceAll(provider, "-", "_"))+"_ADDRESS"] = address
		if name == "k02.identity.v1" {
			settings["ISSUER"] = address
		}
	}
	if unit.UsesEvents() {
		settings["EVENTS_ADDRESS"] = eventsName + ":4222"
	}
	if unit.Database {
		name := databaseOf(unit)
		settings["DATABASE_ADDRESS"], settings["DATABASE_NAME"] = databaseName+":5432", name
		settings["DATABASE_USER"], settings["DATABASE_PASSWORD_FILE"] = name, "/run/database/password"
	}
	return settings
}

// database returns PostgreSQL with post-quantum TLS only. A client needs a certificate of the
// installation and a password.
func (s *Stand) database() service {
	described := s.container(databaseName, databaseImage)
	described.Environment = map[string]string{ //nolint:gosec // names the file of the password
		"PGDATA": "/data/database", "POSTGRES_PASSWORD_FILE": "/run/input/password",
	}
	described.Volumes = []volume{
		s.input("programs/"+databaseName, "/run/input"), s.mount("data/"+databaseName, "/data"),
	}
	described.Temporary = []string{"/tmp", "/var/run/postgresql"}
	described.Command = []string{"postgres"}
	for _, setting := range []string{
		"ssl=on", "ssl_min_protocol_version=TLSv1.3", "ssl_groups=X25519MLKEM768",
		"ssl_cert_file=/run/input/identity.pem", "ssl_key_file=/run/input/identity.pem",
		"ssl_ca_file=/run/input/anchors.pem", "hba_file=/run/input/access.conf",
	} {
		described.Command = append(described.Command, "-c", setting)
	}
	return described
}

// events returns the server of the event transport.
func (s *Stand) events() service {
	described := s.container(eventsName, eventsImage)
	described.Volumes = []volume{s.input("programs/"+eventsName, "/run/input"), s.mount("data/"+eventsName, "/data")}
	described.Command = []string{"--config", "/run/input/nats.json"}
	return described
}

// mount gives a container a directory of the stand.
func (s *Stand) mount(source, target string) volume {
	return volume{Type: "bind", Source: s.path(source), Target: target}
}

// input gives a container a directory of the stand that it cannot change.
func (s *Stand) input(source, target string) volume {
	given := s.mount(source, target)
	given.ReadOnly = true
	return given
}

// host returns the address of a container in the network of the platform.
func (s *Stand) host(name string) string {
	return fmt.Sprintf("%s%d", strings.TrimSuffix(subnet, "0/24"), firstHost+slices.Index(s.names(), name))
}
