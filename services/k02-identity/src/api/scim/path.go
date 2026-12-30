// Paths of attributes and filters (RFC 7644, 3.4.2.2 and 3.5.2).

package scim

import (
	"encoding/json/jsontext"
	"regexp"
	"strings"
)

// The schemas K02 knows. In a path they are compared in lower case, like every name.
const (
	userSchema       = "urn:ietf:params:scim:schemas:core:2.0:User"
	enterpriseSchema = "urn:ietf:params:scim:schemas:extension:enterprise:2.0:User"
	ownSchema        = "urn:mycelvion:params:scim:schemas:extension:1.0:User"
)

var (
	attributeForm = regexp.MustCompile(`^([a-z$][a-z0-9$_-]*)(?:\[(.+)\])?(?:\.([a-z$][a-z0-9$_-]*))?$`)
	filterForm    = regexp.MustCompile(`(?i)^\s*([a-z$][a-z0-9$_:.-]*)\s+eq\s+(.+?)\s*$`)
)

// path is the place of an attribute, in lower case.
type path struct {
	// attribute is a name, or the identifier of a schema when the path means all of it.
	attribute string
	// filter chooses among several values; only the attributes that have several read it.
	filter string
	// part is what follows the point, e.g. value.
	part string
}

// parsePath reads a path.
func parsePath(written string) (path, error) {
	rest := strings.ToLower(strings.TrimSpace(written))
	for _, schema := range []string{userSchema, enterpriseSchema, ownSchema} {
		after, found := strings.CutPrefix(rest, strings.ToLower(schema))
		if found && after == "" {
			return path{attribute: rest}, nil
		}
		if found && after[0] == ':' {
			rest = after[1:]
			break
		}
	}
	if strings.HasPrefix(rest, "urn:") {
		return path{attribute: rest}, nil // of a schema that K02 does not know
	}
	parts := attributeForm.FindStringSubmatch(rest)
	if parts == nil {
		return path{}, &Fault{invalidPath, "the name or the path of an attribute cannot be read"}
	}
	return path{attribute: parts[1], filter: parts[2], part: parts[3]}, nil
}

// comparison is a filter with eq, the only operator K02 knows. The name is in lower case.
type comparison struct{ attribute, value string }

// parseFilter reads a comparison with a text or with true or false.
func parseFilter(written string) (comparison, error) {
	fault := &Fault{invalidFilter, "only one comparison with eq is possible"}
	parts := filterForm.FindStringSubmatch(written)
	if parts == nil {
		return comparison{}, fault
	}
	at, err := parsePath(parts[1])
	if err != nil || at.part != "" {
		return comparison{}, fault
	}
	value := parts[2]
	if value[0] == '"' {
		value, err = text("the value of a filter", jsontext.Value(value))
	} else if value = strings.ToLower(value); value != "true" && value != "false" {
		err = fault
	}
	if err != nil {
		return comparison{}, fault
	}
	return comparison{at.attribute, value}, nil
}
