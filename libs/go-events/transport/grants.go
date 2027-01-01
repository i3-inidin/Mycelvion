// What a unit may do on the transport, and the configuration of the server that enforces it.

package transport

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-identity"
)

// Follow is one subject of another component.
type Follow struct {
	Provider *contract.Contract
	Subject  string
}

// Unit says what one unit does on the transport.
type Unit struct {
	// Workload is the name in the unit's certificate, e.g. k14-halt.
	Workload string
	// Publishes is the unit's own event contract; nil if it publishes nothing.
	Publishes *contract.Contract
	// Follows are subjects of which the unit handles every event.
	Follows []Follow
	// Watches are subjects of which the unit only sees the events of the moment.
	Watches []Follow
}

// Server is what the configuration needs to know about the installation.
type Server struct {
	Installation string
	// Administrator is the workload that creates streams and consumers.
	Administrator string
	// Certificate, Key and Anchor are paths of PEM files; Store is a directory for the events.
	Certificate, Key, Anchor, Store string
}

// Check reports whether a workload may follow the subject: it is in the contract, and the workload
// is one of its consumers.
func (f Follow) Check(workload string) error {
	for _, name := range f.Provider.Events() {
		event, _ := f.Provider.Event(name)
		if event.Subject != f.Subject {
			continue
		}
		if !event.AllowsConsumer(workload) {
			return fmt.Errorf("%s is not a consumer of %s", workload, f.Provider.Name)
		}
		return nil
	}
	return fmt.Errorf("%s has no subject %.80q", f.Provider.Name, f.Subject)
}

// Durable is the name of the consumer that keeps a unit's place in the events of a subject.
func Durable(workload, subject string) string {
	return workload + "_" + subject[strings.LastIndexByte(subject, '.')+1:]
}

// rights say which subjects one user may use in one direction. The server refuses what is not in Allow
// only if there is something in it: it takes an empty list for no limit at all.
type rights struct {
	Allow []string `json:"allow,omitempty"`
	Deny  []string `json:"deny,omitempty"`
}

// only returns the rights to the given subjects and to nothing else. Without a subject it refuses
// every subject.
func only(subjects []string) rights {
	if len(subjects) == 0 {
		return rights{Deny: []string{">"}}
	}
	return rights{Allow: subjects}
}

// permissions are the rights of one user. The server puts no limit on a direction that is missing, so
// both are always there and come from only.
type permissions struct {
	Publish   rights `json:"publish"`
	Subscribe rights `json:"subscribe"`
}

// user is one workload; the server finds it by the name in the certificate.
type user struct {
	User        string      `json:"user"`
	Permissions permissions `json:"permissions"`
}

// Configuration returns the configuration of the server in JSON, which it reads as its own form.
func Configuration(server Server, units []Unit) ([]byte, error) {
	users, err := grants(server.Installation, units)
	if err != nil {
		return nil, err
	}
	known, err := mark(server, users)
	if err != nil {
		return nil, err
	}
	administrator, err := administratorOf(server, known)
	if err != nil {
		return nil, err
	}
	content := settings(server)
	content["authorization"] = map[string]any{"users": append([]user{administrator}, users...)}
	return json.Marshal(content, json.Deterministic(true), jsontext.Multiline(true))
}

// settings returns what the configuration says besides the users.
func settings(server Server) map[string]any {
	return map[string]any{
		"listen":    "0.0.0.0:4222",
		"jetstream": map[string]any{"store_dir": server.Store},
		"tls": map[string]any{
			"cert_file": server.Certificate, "key_file": server.Key, "ca_file": server.Anchor,
			"verify_and_map": true, "handshake_first": true, "min_version": "1.3",
			"curve_preferences": []string{"X25519MLKEM768"}, "timeout": 5,
		},
	}
}

// administratorOf returns the user who creates streams and consumers, with the given subjects besides.
func administratorOf(server Server, others ...string) (user, error) {
	return newUser(server.Installation, server.Administrator, append([]string{"$JS.API.>"}, others...), nil)
}

// grants returns the users of the units.
func grants(installation string, units []Unit) ([]user, error) {
	users := make([]user, len(units))
	for index, each := range units {
		granted, err := grant(installation, each)
		if err != nil {
			return nil, err
		}
		users[index] = granted
	}
	return users, nil
}

// grant returns the user of a unit with exactly the rights its contracts give it.
func grant(installation string, each Unit) (user, error) {
	var publish, subscribe []string
	if each.Publishes != nil {
		if own, _, _ := strings.Cut(each.Workload, "-"); own != each.Publishes.Component() {
			return user{}, fmt.Errorf("%s cannot publish the events of %s", each.Workload, each.Publishes.Name)
		}
		for _, name := range each.Publishes.Events() {
			event, _ := each.Publishes.Event(name)
			publish = append(publish, event.Subject)
		}
	}
	for _, one := range each.Follows {
		if err := one.Check(each.Workload); err != nil {
			return user{}, err
		}
		consumer := one.Provider.Component() + "." + Durable(each.Workload, one.Subject)
		publish = append(publish,
			"$JS.API.CONSUMER.INFO."+consumer, "$JS.API.CONSUMER.MSG.NEXT."+consumer, "$JS.ACK."+consumer+".>")
	}
	for _, one := range each.Watches {
		if err := one.Check(each.Workload); err != nil {
			return user{}, err
		}
		subscribe = append(subscribe, one.Subject)
	}
	return newUser(installation, each.Workload, publish, subscribe)
}

// newUser returns a user who may publish and subscribe to the given subjects and get answers. Their order makes
// no difference.
func newUser(installation, workload string, publish, subscribe []string) (user, error) {
	name, err := identity.NewName(installation, workload)
	if err != nil {
		return user{}, err
	}
	subscribe = append([]string{inbox(workload) + ".>"}, subscribe...)
	slices.Sort(publish)
	slices.Sort(subscribe)
	return user{User: name.URI().String(), Permissions: permissions{
		Publish:   only(slices.Compact(publish)),
		Subscribe: only(slices.Compact(subscribe)),
	}}, nil
}
