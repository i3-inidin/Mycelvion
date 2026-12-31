// Operations of a contract and the checks of their requests and answers.

package contract

import (
	"encoding/json"
	"fmt"
	"maps"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// Callers says who may call an operation (ADR-0038).
type Callers string

// The caller classes. External is every other declaration: callers without a certificate of K22.
const (
	Anonymous         Callers = "anonymous"
	Component         Callers = "component"
	PersonOrAgent     Callers = "person or agent"
	ComponentOrPerson Callers = "either"
	External          Callers = "external"
)

// The media types with a special meaning.
const (
	jsonType    = "application/json"
	problemType = "application/problem+json"
	formType    = "application/x-www-form-urlencoded"
	partsType   = "multipart/form-data"
	streamType  = "text/event-stream"
	fileType    = "application/octet-stream" // the only content that can be empty
)

// Operation is one operation of an OpenAPI contract.
type Operation struct {
	ID         string                       `json:"id"`
	Method     string                       `json:"method"`
	Path       string                       `json:"path"`
	Summary    string                       `json:"summary"`
	Security   [][]string                   `json:"security"`
	Consumers  []string                     `json:"consumers"`
	Parameters []Parameter                  `json:"parameters"`
	Request    *Body                        `json:"request"`
	Responses  map[string]map[string]string `json:"responses"`
	// Public says that a stranger gets the answer as well, because it is the same for everybody
	// (x-mycelvion-public).
	Public bool `json:"public"`
	// Events lists the schema name for each event of a stream (x-mycelvion-events).
	Events map[string]string `json:"events"`

	contract *Contract
	segments []string
}

// Parameter is a path, query or header parameter with the name of its schema.
type Parameter struct {
	Name     string `json:"name"`
	In       string `json:"in"`
	Required bool   `json:"required"`
	Schema   string `json:"schema"`
}

// Body lists the schema name for each media type of a request.
type Body struct {
	Required bool              `json:"required"`
	Content  map[string]string `json:"content"`
}

// Callers returns the caller class the contract declares.
func (o *Operation) Callers() Callers {
	requirements := make([]string, 0, len(o.Security))
	for _, requirement := range o.Security {
		requirements = append(requirements, strings.Join(requirement, "+"))
	}
	switch strings.Join(requirements, " ") {
	case "":
		if len(o.Security) == 0 {
			return Anonymous
		}
	case "mtls":
		return Component
	case "accessToken+mtls":
		return PersonOrAgent
	case "mtls accessToken+mtls", "accessToken+mtls mtls":
		return ComponentOrPerson
	}
	return External
}

// AllowsCaller reports whether a component may call the operation: it is a consumer of the
// operation or, when the operation names none of its own, of the contract.
func (o *Operation) AllowsCaller(workload string) bool {
	if len(o.Consumers) > 0 {
		return includes(o.Consumers, workload)
	}
	return includes(o.contract.consumers, workload)
}

// Contract returns the contract the operation belongs to.
func (o *Operation) Contract() *Contract {
	return o.contract
}

// schemaNames returns the schemas the operation refers to.
func (o *Operation) schemaNames() []string {
	var names []string
	for _, parameter := range o.Parameters {
		names = append(names, parameter.Schema)
	}
	if o.Request != nil {
		for _, name := range o.Request.Content {
			names = append(names, name)
		}
	}
	for _, content := range o.Responses {
		for _, name := range content {
			names = append(names, name)
		}
	}
	return slices.AppendSeq(names, maps.Values(o.Events))
}

// match compares the segments of a path with the path template.
func (o *Operation) match(segments []string) (map[string]string, bool) {
	if len(segments) != len(o.segments) {
		return nil, false
	}
	values := map[string]string{}
	for index, expected := range o.segments {
		name, isParameter := strings.CutPrefix(expected, "{")
		if !isParameter {
			if expected != segments[index] {
				return nil, false
			}
			continue
		}
		value, err := url.PathUnescape(segments[index])
		if err != nil || value == "" {
			return nil, false
		}
		values[strings.TrimSuffix(name, "}")] = value
	}
	return values, true
}

// URL returns the path and query for a call. A missing path parameter is an error.
func (o *Operation) URL(path map[string]string, query url.Values) (string, error) {
	segments := make([]string, len(o.segments))
	for index, segment := range o.segments {
		segments[index] = segment
		if name, isParameter := strings.CutPrefix(segment, "{"); isParameter {
			value := path[strings.TrimSuffix(name, "}")]
			if value == "" {
				return "", fmt.Errorf("%s: %w", o.ID, &Fault{"path", []string{segment + " is missing"}})
			}
			segments[index] = url.PathEscape(value)
		}
	}
	address := strings.Join(segments, "/")
	if len(query) > 0 {
		address += "?" + query.Encode()
	}
	return address, nil
}

// CheckParameters checks path, query and header parameters. Parameters the contract does not know
// are ignored (interface catalogue 2).
func (o *Operation) CheckParameters(path map[string]string, query url.Values, header http.Header) error {
	for _, parameter := range o.Parameters {
		var values []string
		switch parameter.In {
		case "path":
			if value, present := path[parameter.Name]; present {
				values = []string{value}
			}
		case "query":
			values = query[parameter.Name]
		case "header":
			values = header.Values(parameter.Name)
		default:
			continue
		}
		if len(values) == 0 {
			if parameter.Required {
				return &Fault{parameter.In, []string{parameter.Name + " is missing"}}
			}
			continue
		}
		if !o.acceptsParameter(parameter, values) {
			return &Fault{parameter.In, []string{parameter.Name}}
		}
	}
	return nil
}

// acceptsParameter tries the readings a text can have: the text, a number or boolean, or a list.
func (o *Operation) acceptsParameter(parameter Parameter, values []string) bool {
	schema := o.contract.schemas[parameter.Schema]
	list := make([]any, len(values))
	for index, value := range values {
		list[index] = value
	}
	if schema.Validate(list) == nil {
		return true
	}
	if len(values) != 1 {
		return false
	}
	if schema.Validate(values[0]) == nil {
		return true
	}
	if number, err := strconv.ParseInt(values[0], 10, 64); err == nil {
		return schema.Validate(json.Number(strconv.FormatInt(number, 10))) == nil
	}
	if flag, err := strconv.ParseBool(values[0]); err == nil {
		return schema.Validate(flag) == nil
	}
	return false
}

// CheckRequest checks a request body and returns its media type without parameters.
func (o *Operation) CheckRequest(contentType string, body []byte) (string, error) {
	if len(body) == 0 {
		if o.Request != nil && o.Request.Required {
			return "", &Fault{"body", []string{"is missing"}}
		}
		return "", nil
	}
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil || o.Request == nil {
		return "", &Fault{"body", []string{"is not expected with this content type"}}
	}
	name, known := o.Request.Content[mediaType]
	if !known {
		return "", &Fault{"body", []string{"has a content type the operation does not take"}}
	}
	switch {
	case isJSON(mediaType):
		return mediaType, o.contract.checkJSON("body", name, body)
	case mediaType == formType:
		return mediaType, o.contract.checkForm(name, string(body))
	case mediaType == partsType:
		return mediaType, o.contract.checkParts(name, contentType, body)
	}
	return mediaType, nil
}

// CheckResponse checks an answer. Errors are problems and allowed for every operation (ADR-0042).
func (o *Operation) CheckResponse(status int, contentType string, body []byte) error {
	mediaType := ""
	if len(body) > 0 {
		parsed, _, err := mime.ParseMediaType(contentType)
		if err != nil {
			return &Fault{"answer", []string{"has no content type"}}
		}
		mediaType = parsed
	}
	if mediaType == problemType && status >= http.StatusBadRequest {
		return nil
	}
	content, known := o.Responses[strconv.Itoa(status)]
	if !known {
		return &Fault{"answer", []string{fmt.Sprintf("status %d is not in the contract", status)}}
	}
	if len(content) == 0 || len(body) == 0 {
		if _, file := content[fileType]; len(body) == 0 && (file || len(content) == 0) {
			return nil
		}
		return &Fault{"answer", []string{"has a body where none is expected, or none where one is"}}
	}
	name, known := content[mediaType]
	if !known {
		return &Fault{"answer", []string{"has a content type that is not in the contract"}}
	}
	if isJSON(mediaType) {
		return o.contract.checkJSON("answer", name, body)
	}
	return nil
}

// CheckStream checks that an answer is the stream of events the contract describes.
func (o *Operation) CheckStream(status int, contentType string) error {
	mediaType, _, err := mime.ParseMediaType(contentType)
	_, declared := o.Responses[strconv.Itoa(status)][streamType]
	if err != nil || mediaType != streamType || !declared {
		return &Fault{"answer", []string{"is not the stream of the contract"}}
	}
	return nil
}

// CheckEvent checks the data of one event of a stream.
func (o *Operation) CheckEvent(name string, data []byte) error {
	schema, known := o.Events[name]
	if !known {
		return &Fault{"stream", []string{fmt.Sprintf("event %.64s is not in the contract", name)}}
	}
	return o.contract.checkJSON("event", schema, data)
}
