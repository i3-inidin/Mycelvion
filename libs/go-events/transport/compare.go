// How a configuration of the server differs from the one that the units need now.

package transport

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
)

// Compare says how a configuration that Configuration has made before differs from another one, user by user
// and setting by setting. It returns nothing when both mean the same. What it cannot read is an error.
func Compare(found, wanted []byte) ([]string, error) {
	settings, users, err := parts(found)
	if err != nil {
		return nil, err
	}
	otherSettings, otherUsers, err := parts(wanted)
	if err != nil {
		return nil, err
	}
	return append(
		unlike(users, otherUsers, otherRights, "%s is missing", "%s has rights, but nobody needs them"),
		unlike(settings, otherSettings, otherValue, "the setting %s is missing",
			"the setting %s does not belong there")...,
	), nil
}

// parts returns the settings of a configuration without its users, and the users by their names.
func parts(text []byte) (settings, users map[string]any, err error) {
	if err := json.Unmarshal(text, &settings); err != nil {
		return nil, nil, fmt.Errorf("read the configuration: %w", err)
	}
	authorization, _ := settings["authorization"].(map[string]any)
	list, isList := authorization["users"].([]any)
	if !isList {
		return nil, nil, errors.New("the configuration has no list of users")
	}
	// Only the users go: whatever else is said about rights stays among the settings and is compared there.
	delete(authorization, "users")
	users = map[string]any{}
	for _, each := range list {
		described, _ := each.(map[string]any)
		name, _ := described["user"].(string)
		if _, twice := users[name]; twice || name == "" {
			return nil, nil, fmt.Errorf("the configuration has a user without a name of its own: %q", name)
		}
		users[name] = described
	}
	return settings, users, nil
}

// unlike returns a sentence for each name that is missing or too much, and for each value that other finds
// to be another one.
func unlike(
	found, wanted map[string]any, other func(name string, has, must any) string, missing, extra string,
) []string {
	names := slices.Collect(maps.Keys(wanted))
	for name := range found {
		if _, both := wanted[name]; !both {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	var sentences []string
	for _, name := range names {
		has, isThere := found[name]
		must, isNeeded := wanted[name]
		switch {
		case !isThere:
			sentences = append(sentences, fmt.Sprintf(missing, name))
		case !isNeeded:
			sentences = append(sentences, fmt.Sprintf(extra, name))
		default:
			if sentence := other(name, has, must); sentence != "" {
				sentences = append(sentences, sentence)
			}
		}
	}
	return sentences
}

// otherValue says that a setting has another value; nothing if it has not.
func otherValue(name string, has, must any) string {
	if reflect.DeepEqual(has, must) {
		return ""
	}
	return fmt.Sprintf("the setting %s is another one", name)
}

// otherRights says which rights of a user are missing and which are too much; nothing if none are.
func otherRights(name string, has, must any) string {
	found, wanted := rightsOf(has), rightsOf(must)
	sentence := ""
	if missing := without(wanted, found); len(missing) > 0 {
		sentence += "; missing: " + strings.Join(missing, ", ")
	}
	if extra := without(found, wanted); len(extra) > 0 {
		sentence += "; too much: " + strings.Join(extra, ", ")
	}
	if sentence == "" {
		return ""
	}
	return name + " has other rights" + sentence
}

// without returns the texts that are not among the others.
func without(texts, others []string) []string {
	var left []string
	for _, each := range texts {
		if !slices.Contains(others, each) {
			left = append(left, each)
		}
	}
	return left
}

// rightsOf returns the rights of a user, each as a text. What Configuration never writes is a text of its
// own, so that nobody overlooks it. Of a field that somebody has added there is only the name, because its
// value could be a password.
func rightsOf(user any) []string {
	fields, _ := user.(map[string]any)
	var rights []string
	for name := range fields {
		if name != "user" && name != "permissions" {
			rights = append(rights, fmt.Sprintf("the field %q", name))
		}
	}
	permissions, isMap := fields["permissions"].(map[string]any)
	if !isMap && fields["permissions"] != nil {
		rights = append(rights, "permissions in another form")
	}
	for name := range permissions {
		if name != "publish" && name != "subscribe" {
			rights = append(rights, fmt.Sprintf("the permission %q", name))
		}
	}
	for _, direction := range []string{"publish", "subscribe"} {
		rights = append(rights, limits(direction, permissions[direction])...)
	}
	slices.Sort(rights)
	return rights
}

// limits returns what a user may do in one direction. As the server does it, no list and an empty list of
// allowed subjects are no limit.
func limits(direction string, value any) []string {
	other := []string{direction + " in another form"}
	lists, isMap := value.(map[string]any)
	if !isMap && value != nil {
		return other
	}
	words := map[string]string{"allow": direction, "deny": "no " + direction}
	var said []string
	for name, each := range lists {
		subjects, isList := each.([]any)
		if words[name] == "" || !isList {
			return other
		}
		for _, subject := range subjects {
			text, isText := subject.(string)
			if !isText {
				return other
			}
			said = append(said, fmt.Sprintf("%s %q", words[name], text))
		}
	}
	allowed, _ := lists["allow"].([]any)
	refused, _ := lists["deny"].([]any)
	if len(allowed) == 0 && !slices.Contains(refused, any(">")) {
		said = append(said, direction+" everything")
	}
	return said
}
