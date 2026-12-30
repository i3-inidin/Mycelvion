// Package config reads the settings of the kill switch that not every unit has. The README explains
// them.
package config

import (
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/adapters/replica"
)

const (
	development = "development"
	firstStart  = "first-start"
	afterLoss   = "after-loss"
	// longest is how far ahead the end of a permission may be.
	longest = 24 * time.Hour
	// longestMinutes is the longest observation that k14.halt.v1 knows.
	longestMinutes = 1440
	// The times without a sign of life are those of the design at most (LLD 3.5). A shorter one than
	// this would leave no time to ask more than once.
	shortestSilence = 15 * time.Second
	evidenceSilence = 30 * time.Second
	keysSilence     = time.Minute
)

// always is the end of the permission in development, where nodes without data come together by
// themselves. It is the same on every node.
var always = time.Date(2100, time.January, 1, 0, 0, 0, 0, time.UTC)

// Settings of the kill switch.
type Settings struct {
	// Cluster describes this node and the others.
	Cluster replica.Settings
	// Minutes is how long a released halt is observed if nobody says it, and InstallationMinutes the
	// same for a halt of the installation.
	Minutes, InstallationMinutes int
	// EvidenceSilence and KeysSilence are how long K13 and K18 may give no sign of life.
	EvidenceSilence, KeysSilence time.Duration
	// ActionTokens is the address of K19, or nothing in an installation without it.
	ActionTokens string
}

// Read returns the settings of a unit in a profile. The error has what only this component checks; the
// reader reports the rest.
func Read(reader *config.Reader, profile string) (Settings, error) {
	cluster := replica.Settings{Listen: reader.Optional("RAFT_LISTEN", ":8444"), Directory: reader.Text("DATA_DIR")}
	instances := list(reader.Optional("INSTANCES", ""))
	if len(instances) == 0 && profile == development {
		instances = []string{"localhost:8443"}
	}
	var small error
	if number := len(instances); number != 3 && number != 5 && (number != 1 || profile != development) {
		small = fault("INSTANCES", "must name 3 or 5 instances; a single one is only for development")
	}
	cluster.Node = readNode(reader, len(instances))
	addresses, mixed := readAddresses(reader, instances, cluster.Listen)
	cluster.Nodes = map[string]string{}
	for index, address := range addresses {
		cluster.Nodes[strconv.Itoa(index+1)] = address
	}
	form, unclear := readForm(reader, profile)
	cluster.Form = form
	actionTokens := ""
	if reader.Optional("K19_ADDRESS", "") != "" {
		actionTokens, cluster.Revoke = reader.Address("K19_ADDRESS"), true
	}
	return Settings{
		Cluster:             cluster,
		Minutes:             reader.Number("OBSERVATION_MINUTES", 15, 1, longestMinutes),
		InstallationMinutes: reader.Number("OBSERVATION_INSTALLATION_MINUTES", 60, 1, longestMinutes),
		EvidenceSilence:     reader.Duration("EVIDENCE_SILENCE", evidenceSilence, shortestSilence, evidenceSilence),
		KeysSilence:         reader.Duration("KEYS_SILENCE", keysSilence, shortestSilence, keysSilence),
		ActionTokens:        actionTokens,
	}, errors.Join(small, mixed, unclear)
}

// fault says what is wrong with a setting, by its full name and without its value.
func fault(name, text string) error {
	return fmt.Errorf("MYCELVION_K14_%s %s", name, text)
}

// list splits a setting with several values.
func list(text string) []string {
	var values []string
	for value := range strings.SplitSeq(text, ",") {
		if value = strings.TrimSpace(value); value != "" {
			values = append(values, value)
		}
	}
	return values
}

// readNode returns the name of this node: the number of the instance.
func readNode(reader *config.Reader, instances int) string {
	if instances < 2 {
		return "1"
	}
	numbers := make([]string, instances)
	for index := range numbers {
		numbers[index] = strconv.Itoa(index + 1)
	}
	return reader.Choice("INSTANCE", numbers...)
}

// readAddresses returns where the nodes talk to each other. That is at the hosts of the instances, on
// the port on which this one listens, unless the operator names other addresses.
func readAddresses(reader *config.Reader, instances []string, listen string) ([]string, error) {
	name, addresses := "RAFT_INSTANCES", list(reader.Optional("RAFT_INSTANCES", ""))
	if len(addresses) == 0 {
		_, port, err := net.SplitHostPort(listen)
		if err != nil {
			return nil, fault("RAFT_LISTEN", "is not of the form host:port")
		}
		name = "INSTANCES"
		for _, instance := range instances {
			host, _, _ := net.SplitHostPort(instance) // a fault leaves no host, which is found below
			addresses = append(addresses, net.JoinHostPort(host, port))
		}
	}
	for _, address := range addresses {
		if host, port, err := net.SplitHostPort(address); err != nil || host == "" || port == "" {
			return nil, fault(name, "must be a list of host:port")
		}
	}
	distinct := slices.Compact(slices.Sorted(slices.Values(addresses)))
	if len(addresses) != len(instances) || len(distinct) < len(addresses) {
		return nil, fault(name, "must have one address for every instance, and none of them twice")
	}
	return addresses, nil
}

// readForm returns the permission to form a cluster.
func readForm(reader *config.Reader, profile string) (replica.Form, error) {
	reason, until := reader.Optional("FORM", ""), reader.Optional("FORM_UNTIL", "")
	switch {
	case reason == "" && until == "" && profile == development:
		return replica.Form{Until: always}, nil
	case reason == "" && until == "":
		return replica.Form{}, nil
	case reason != firstStart && reason != afterLoss:
		return replica.Form{}, fault("FORM", "must be "+firstStart+" or "+afterLoss)
	}
	end, err := time.Parse(time.RFC3339, until)
	if err != nil || time.Until(end) > longest {
		return replica.Form{}, fault("FORM_UNTIL",
			"must be a time such as 2027-01-04T10:00:00Z, at most 24 hours ahead")
	}
	return replica.Form{AfterLoss: reason == afterLoss, Until: end}, nil
}
