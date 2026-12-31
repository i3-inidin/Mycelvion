// The installation as a file for Docker Compose, which reads JSON as well.

package containers

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/i3-inidin/Mycelvion/tools/stand/src/installation"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/outside"
)

const (
	databaseImage = "postgres:18.7-trixie@sha256:6ffe8a1f493d046f17c6ba72238347d9b9c63bf90d1dd385ecee394942eaf8bc"
	eventsImage   = "nats:2.15.4-scratch@sha256:0991889c3f87631b510ecdf0cd0a93cc119bd4107c07f992419a1bd9349c6f7f"

	// platform is the network of all units; it has no way to the outside. Only a unit whose
	// description names something outside, or somebody who comes in from there, is also in the open one.
	platform    = "platform"
	subnet      = "172.31.77.0/24"
	openNetwork = "outside"
	openSubnet  = "172.31.78.0/24"
	// firstHost is the last part of the first address in a subnet that a container gets.
	firstHost = 10
	// port is where every unit of ours answers.
	port = "8443"
	// identityContract is the contract of whoever issues the tokens. All units of K02 and everybody who
	// checks its tokens know it by the address that browsers use, which leads to K01.
	identityContract = "k02.identity.v1"
)

// file is the part of the Compose format the stand uses.
type file struct {
	Name     string              `json:"name"`
	Networks map[string]network  `json:"networks"`
	Services map[string]service  `json:"services"`
	Volumes  map[string]struct{} `json:"volumes,omitzero"`
}

type network struct {
	Internal bool           `json:"internal,omitzero"`
	IPAM     map[string]any `json:"ipam,omitzero"`
}

type service struct {
	Image       string                `json:"image"`
	User        string                `json:"user"`
	Entry       []string              `json:"entrypoint,omitzero"`
	Command     []string              `json:"command,omitzero"`
	Environment map[string]string     `json:"environment,omitzero"`
	Settings    []string              `json:"env_file,omitzero"`
	Volumes     []volume              `json:"volumes,omitzero"`
	Networks    map[string]attachment `json:"networks,omitzero"`
	NetworkMode string                `json:"network_mode,omitzero"`
	After       map[string]condition  `json:"depends_on,omitzero"`
	Profiles    []string              `json:"profiles,omitzero"`
	Restart     string                `json:"restart,omitzero"`
	Temporary   []string              `json:"tmpfs,omitzero"`
	ReadOnly    bool                  `json:"read_only"`
	Dropped     []string              `json:"cap_drop"`
	Added       []string              `json:"cap_add,omitzero"`
	Security    []string              `json:"security_opt"`
	Memory      string                `json:"mem_limit"`
	Processes   int                   `json:"pids_limit"`
}

type condition struct {
	Condition string `json:"condition"`
}

type volume struct {
	Type     string `json:"type"`
	Source   string `json:"source"`
	Target   string `json:"target"`
	ReadOnly bool   `json:"read_only,omitzero"`
}

type attachment struct {
	Address string   `json:"ipv4_address,omitzero"`
	Aliases []string `json:"aliases,omitzero"`
}

// composeFile returns the file for the whole installation.
func (s *Stand) composeFile() ([]byte, error) {
	content := file{
		Name:     "mycelvion",
		Networks: map[string]network{platform: {Internal: true, IPAM: within(subnet)}},
		Services: map[string]service{databaseName: s.database(), eventsName: s.events()},
		Volumes:  map[string]struct{}{},
	}
	for _, unit := range s.installation.Units {
		if unit.Program != nil {
			s.addProgram(&content, unit)
			continue
		}
		for index, place := range unit.Places() {
			described := s.unit(unit, index)
			if unit.Outside != "" || unit.Door != "" {
				described.Networks[openNetwork] = s.open(unit, place)
			}
			content.Services[place] = described
		}
	}
	if err := s.addOutside(&content); err != nil {
		return nil, err
	}
	return json.Marshal(content, json.Deterministic(true), jsontext.Multiline(true))
}

// within returns the settings of a network with fixed addresses.
func within(subnet string) map[string]any {
	return map[string]any{"config": []map[string]string{{"subnet": subnet}}}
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

// unit returns the container of one instance of a unit with its settings and only its own directories.
func (s *Stand) unit(unit installation.Unit, index int) service {
	place := unit.Places()[index]
	described := s.container(place, "mycelvion/"+unit.Name+":"+s.tag)
	if unit.Instances > 0 {
		described.Networks[platform] = attachment{Address: s.host(place), Aliases: []string{unit.Workload}}
	}
	described.Environment = map[string]string{}
	for name, value := range s.settings(unit, index) {
		described.Environment[setting(unit, name)] = value
	}
	if unit.Workload == Authority {
		described.Volumes = []volume{s.mount("authority", "/data/authority"), s.mount("enrolment", "/data/enrolment")}
		return described
	}
	described.Volumes = []volume{
		s.input("enrolment/"+place, "/run/enrolment"), s.mount("identity/"+place, "/run/identity"),
	}
	if unit.Keeper != "" {
		described.Volumes = append(described.Volumes, s.input("database/"+unit.Keeper, "/run/database"))
	}
	if unit.Configuration != "" {
		described.Volumes = append(described.Volumes, s.input("configuration/"+unit.Workload, "/run/configuration"))
	}
	if unit.Door != "" {
		described.Volumes = append(described.Volumes, s.input("outside/"+outside.DoorFiles+"/"+unit.Door, doorPlace))
	}
	for _, each := range unit.Volumes {
		described.Volumes = append(described.Volumes, s.mount(kept(place, each), inside(each)))
	}
	return described
}

// setting returns the full name of a setting of a unit.
func setting(unit installation.Unit, name string) string {
	return "MYCELVION_" + strings.ToUpper(unit.Component()) + "_" + name
}

// kept returns where the stand keeps a directory of a unit that outlives its container, and inside
// where the unit finds it.
func kept(place string, volume installation.Volume) string {
	return "data/" + place + "/" + strings.ToLower(volume.Setting)
}

func inside(volume installation.Volume) string {
	return "/data/" + strings.ToLower(volume.Setting)
}

// chosen has, by workload, what whoever runs an installation decides: K04 also registers workflows, because
// K07 runs here, and after a halt K14 watches as shortly as it can (K14 LLD 3.4), because the checks wait.
var chosen = map[string]map[string]string{
	"k04": {"KINDS": "agent,model,workflow"},
	"k14": {"OBSERVATION_MINUTES": "1", "OBSERVATION_INSTALLATION_MINUTES": "1"},
}

// settings returns the settings of an instance of a unit without the prefix of its component. Except
// for the chosen ones, all follow from its description.
func (s *Stand) settings(unit installation.Unit, index int) map[string]string {
	settings := map[string]string{"INSTALLATION": Name, "PROFILE": "development"}
	maps.Copy(settings, chosen[unit.Workload])
	for _, program := range s.installation.Programs(unit) {
		settings[addressSetting(program)] = addressOf(program)
	}
	if unit.Workload == Authority {
		settings["AUTHORITY_DIR"], settings["CREDENTIAL_DIR"] = "/data/authority", "/data/enrolment"
		settings["COMPONENTS"] = s.components()
		return settings
	}
	settings["K22_ADDRESS"] = addressOf(Authority)
	settings["K22_CREDENTIAL_FILE"] = "/run/enrolment/credential"
	settings["K22_BUNDLE_KEY_FILE"] = "/run/enrolment/bundle-key.pem"
	settings["STATE_DIR"] = "/run/identity"
	if unit.Part != "" {
		settings["UNIT"] = unit.Part
	}
	for _, name := range unit.Calls {
		for _, provider := range s.installation.Providers(name) {
			settings[addressSetting(provider)] = addressOf(provider)
		}
	}
	issues := strings.HasPrefix(identityContract, unit.Component()+".")
	if issues || slices.Contains(unit.Calls, identityContract) {
		settings["ISSUER"] = "https://" + outside.PlatformHost
	}
	if unit.Configuration != "" {
		settings["CONFIGURATION_FILE"] = "/run/configuration/configuration.json"
	}
	if unit.Door != "" {
		settings["OUTSIDE_LISTEN"], settings["OUTSIDE_CERTIFICATE_FILE"] = ":443", doorPlace+"/identity.pem"
	}
	for _, each := range unit.Volumes {
		settings[each.Setting] = inside(each)
	}
	if unit.Instances > 0 {
		settings["INSTANCE"] = strconv.Itoa(index + 1)
		settings["INSTANCES"] = strings.Join(unit.Places(), ":"+port+",") + ":" + port
	}
	if unit.UsesEvents() {
		settings["EVENTS_ADDRESS"] = eventsName + ":4222"
	}
	if unit.Keeper != "" {
		name := databaseOf(unit)
		settings["DATABASE_ADDRESS"], settings["DATABASE_NAME"] = databaseName+":5432", name
		settings["DATABASE_USER"], settings["DATABASE_PASSWORD_FILE"] = name, "/run/database/password"
	}
	return settings
}

// addressOf returns the address at which units reach a workload, and addressSetting the setting that
// holds it.
func addressOf(workload string) string {
	return "https://" + workload + ":" + port
}

func addressSetting(workload string) string {
	return strings.ToUpper(strings.ReplaceAll(workload, "-", "_")) + "_ADDRESS"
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

// host returns the address of a container in the network of the platform, openHost the one in the open
// network.
func (s *Stand) host(name string) string {
	return s.hostIn(subnet, name)
}

func (s *Stand) openHost(name string) string {
	return s.hostIn(openSubnet, name)
}

func (s *Stand) hostIn(subnet, name string) string {
	return fmt.Sprintf("%s%d", strings.TrimSuffix(subnet, "0/24"), firstHost+slices.Index(s.names(), name))
}
