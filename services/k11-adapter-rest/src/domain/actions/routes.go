// How an action becomes a request. The guardian before the tool says which requests it takes, and the unit has
// no routes of its own (K20 LLD 2.3): so there is one place where an operator can be wrong.

package actions

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

const (
	// maxBody is the largest body that a guardian takes.
	maxBody = 1 << 20
	// targetSegment stands in a path for what the tool calls the target.
	targetSegment = "{$target}"
	// largestNumber is the largest whole number that every reader of JSON keeps (RFC 7493, 2.2).
	largestNumber = 1<<53 - 1
)

// wholeNumber is a whole number in its only spelling.
var wholeNumber = regexp.MustCompile(`^(0|-?[1-9][0-9]*)$`)

// Routes are the requests that a guardian takes for its tool (k20.routes.v1).
type Routes struct {
	Tool struct {
		ID       string   `json:"id"`
		Versions []string `json:"versions"`
	} `json:"tool"`
	CredentialHeader  string  `json:"credential_header"`
	IdempotencyHeader string  `json:"idempotency_header"`
	CorrelationHeader string  `json:"correlation_header"`
	Routes            []Route `json:"routes"`
}

// Route is one form of a request.
type Route struct {
	Action string `json:"action"`
	Method string `json:"method"`
	Path   string `json:"path"`
	// Target is there when the path does not name one.
	Target string `json:"target"`
	// Place is the parameter with which the action says by itself where it goes, e.g. location. An operator can
	// say instead that it names something inside the target (place_inside); then there is nothing to compare.
	Place string `json:"place"`
}

// mismatch is a difference between the configurations of K11 and of a guardian. A person has to correct it.
type mismatch string

func (m mismatch) Error() string { return string(m) }

// What this unit cannot carry yet. It says so before it asks anybody.
const (
	noGuardian = mismatch("there is no guardian before the tool")
	noPerson   = mismatch("the unit does not learn whose target this is")
	noContents = mismatch("a request to a REST tool has no contents beside its parameters")
)

// isBuilt returns an error for an action that the unit cannot carry yet. Without a guardian the tool itself would
// say which requests it takes. A target of the principal's own needs the person, whom k11.tool.v1 does not name.
func (p Planned) isBuilt() error {
	switch contents := p.Parameters["attachments"]; {
	case p.Connection.Guardian == "":
		return noGuardian
	case strings.HasSuffix(p.Target, "/self"):
		return noPerson
	case contents != nil && !isEmpty(contents):
		return noContents
	}
	return nil
}

// isEmpty reports whether a JSON value is a list without entries.
func isEmpty(value jsontext.Value) bool {
	var entries []jsontext.Value
	return value.Kind() == '[' && json.Unmarshal(value, &entries) == nil && len(entries) == 0
}

// unfit is a parameter that no request to this tool can hold. The text never has its value.
type unfit struct{ name, reason string }

func (u unfit) Error() string { return u.name + " " + u.reason }

// request writes the request for an action, without credential and proofs.
func (r Routes) request(planned Planned) (Request, error) {
	if err := r.fits(planned.Connection); err != nil {
		return Request{}, err
	}
	route, err := r.choose(planned)
	if err != nil {
		return Request{}, err
	}
	if err := route.goesToTarget(planned); err != nil {
		return Request{}, err
	}
	path, rest, err := route.write(planned)
	if err != nil {
		return Request{}, err
	}
	request := Request{Method: route.Method, Path: path, Header: http.Header{}}
	if route.Method == http.MethodDelete {
		if len(rest) > 0 {
			return Request{}, unfit{slices.Sorted(maps.Keys(rest))[0], "has no place in a request without a body"}
		}
		return request, nil
	}
	if request.Body, err = json.Marshal(rest, json.Deterministic(true)); err != nil {
		return Request{}, fmt.Errorf("write the body: %w", err)
	}
	if len(request.Body) > maxBody {
		return Request{}, unfit{"the body of the request", fmt.Sprintf("is larger than %d bytes", maxBody)}
	}
	return request, nil
}

// fits compares what K11 knows about the tool with what its guardian knows.
func (r Routes) fits(connection Connection) error {
	switch {
	case r.Tool.ID != connection.Tool:
		return mismatch("the guardian is that of the tool " + r.Tool.ID)
	case !slices.Contains(r.Tool.Versions, connection.Version):
		return mismatch("the guardian does not know version " + connection.Version)
	case !strings.EqualFold(r.IdempotencyHeader, connection.IdempotencyHeader):
		return mismatch("the header for the idempotency key is not that of the guardian")
	case !strings.EqualFold(r.CorrelationHeader, connection.CorrelationField):
		return mismatch("the header for the correlation is not that of the guardian")
	}
	return nil
}

// choose returns the route for an action and its target. With two of them the unit would have to guess.
func (r Routes) choose(planned Planned) (Route, error) {
	var found []Route
	for _, route := range r.Routes {
		if route.Action == planned.Action && (route.Target == "" || route.Target == planned.Target) {
			found = append(found, route)
		}
	}
	if len(found) != 1 {
		return Route{}, mismatch(fmt.Sprintf("the guardian has %d routes for this action and target", len(found)))
	}
	return found[0], nil
}

// goesToTarget compares the place that an action names with its target, letter by letter. K03, the rules and
// perhaps a person have decided about the target, so nobody has decided about an action that goes elsewhere.
func (r Route) goesToTarget(planned Planned) error {
	if r.Place == "" {
		return nil
	}
	if planned.Resource == "" {
		return mismatch("the gateway does not say what the tool calls the target")
	}
	if text, isText := textOf(planned.Parameters[r.Place]); !isText || text != planned.Resource {
		return unfit{r.Place, "is not the target of the action"}
	}
	return nil
}

// write returns the path and the parameters that it does not hold.
func (r Route) write(planned Planned) (string, Parameters, error) {
	rest, segments := maps.Clone(planned.Parameters), strings.Split(r.Path, "/")
	if rest == nil {
		rest = Parameters{}
	}
	for i, segment := range segments {
		name, isParameter := strings.CutPrefix(segment, "{")
		if !isParameter {
			continue
		}
		if segment == targetSegment {
			if !isPlain(planned.Resource) {
				return "", nil, mismatch("what the tool calls the target cannot be in a path")
			}
			segments[i] = escape(planned.Resource)
			continue
		}
		name = strings.TrimSuffix(name, "}")
		text, err := segmentOf(name, planned.Parameters[name])
		if err != nil {
			return "", nil, err
		}
		segments[i] = text
		delete(rest, name)
	}
	return strings.Join(segments, "/"), rest, nil
}

// segmentOf writes a parameter as a segment of a path, in the only spelling that a guardian reads.
func segmentOf(name string, value jsontext.Value) (string, error) {
	switch value.Kind() {
	case '"':
		if text, _ := textOf(value); isPlain(text) {
			return escape(text), nil
		}
	case '0':
		text := string(value)
		number, err := strconv.ParseInt(text, 10, 64)
		if err == nil && wholeNumber.MatchString(text) && -largestNumber <= number && number <= largestNumber {
			return text, nil
		}
	}
	return "", unfit{name, "is missing or cannot be in a path"}
}

// textOf returns the text of a JSON value.
func textOf(value jsontext.Value) (text string, isText bool) {
	if value.Kind() != '"' {
		return "", false
	}
	return text, json.Unmarshal(value, &text) == nil
}

// isPlain reports whether a text in a path leads every reader to the same place, also one that decodes it twice
// or cuts off what follows a semicolon, a question mark or a number sign. The guardian has the same list.
func isPlain(text string) bool {
	leadsAway := func(letter rune) bool { return strings.ContainsRune(`/\%;?#`, letter) || unicode.IsControl(letter) }
	return text != "" && text != "." && text != ".." && !strings.ContainsFunc(text, leadsAway)
}

// escape writes everything but letters, digits and "-._~" in percent form (RFC 3986, 2.3). The functions of
// net/url leave more as it is, and a guardian takes one spelling only.
func escape(text string) string {
	var escaped strings.Builder
	for _, octet := range []byte(text) {
		if octet < 0x80 && (unicode.IsLetter(rune(octet)) || unicode.IsDigit(rune(octet)) ||
			strings.IndexByte("-._~", octet) >= 0) {
			escaped.WriteByte(octet)
			continue
		}
		fmt.Fprintf(&escaped, "%%%02X", octet)
	}
	return escaped.String()
}
