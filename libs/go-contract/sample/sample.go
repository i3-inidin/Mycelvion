// Package sample makes messages that match a contract, so that tests can call every operation of a
// component without anybody writing the requests. A sample is a small message that the schemas
// allow; it says nothing about meaning. Only tests use this package.
package sample

import (
	"encoding/json/v2"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
)

const (
	formType  = "application/x-www-form-urlencoded"
	partsType = "multipart/form-data"
)

// Request holds the parts of a request that its provider accepts as well formed.
type Request struct {
	Path   map[string]string
	Query  url.Values
	Header http.Header
	Message
}

// Message is a body with its media type; both are empty when there is none.
type Message struct {
	MediaType string
	Body      []byte
}

// NewRequest makes a request with everything the contract requires and nothing else.
func NewRequest(operation *contract.Operation) (Request, error) {
	request := Request{Path: map[string]string{}, Query: url.Values{}, Header: http.Header{}}
	for _, parameter := range operation.Parameters {
		if !parameter.Required {
			continue
		}
		value, err := named(operation.Contract(), parameter.Schema)
		if err != nil {
			return Request{}, fmt.Errorf("%s, parameter %s: %w", operation.ID, parameter.Name, err)
		}
		for _, text := range texts(value) {
			switch parameter.In {
			case "path":
				request.Path[parameter.Name] = text
			case "query":
				request.Query.Add(parameter.Name, text)
			case "header":
				request.Header.Add(parameter.Name, text)
			}
		}
	}
	if operation.Request == nil || !operation.Request.Required {
		return request, nil
	}
	var err error
	if request.Message, err = message(operation.Contract(), operation.Request.Content); err != nil {
		return Request{}, fmt.Errorf("%s, body: %w", operation.ID, err)
	}
	return request, nil
}

// Answer makes an answer the contract allows for a status, e.g. for a stand-in of a provider.
func Answer(operation *contract.Operation, status int) (Message, error) {
	content, known := operation.Responses[fmt.Sprint(status)]
	if !known {
		return Message{}, fmt.Errorf("%s does not answer with %d", operation.ID, status)
	}
	made, err := message(operation.Contract(), content)
	if err != nil {
		return Message{}, fmt.Errorf("%s, answer %d: %w", operation.ID, status, err)
	}
	return made, nil
}

// Event makes the JSON text of an event.
func Event(source *contract.Contract, name string) ([]byte, error) {
	event, known := source.Event(name)
	if !known {
		return nil, fmt.Errorf("%s has no event %s", source.Name, name)
	}
	value, err := named(source, event.Schema)
	if err != nil {
		return nil, fmt.Errorf("event %s: %w", name, err)
	}
	return json.Marshal(value, json.Deterministic(true))
}

// message makes a body in the first of the given media types, JSON before every other.
func message(source *contract.Contract, content map[string]string) (Message, error) {
	if len(content) == 0 {
		return Message{}, nil
	}
	mediaType := slices.SortedFunc(maps.Keys(content), func(one, other string) int {
		return strings.Compare(rank(one), rank(other))
	})[0]
	if !isJSON(mediaType) && mediaType != formType && mediaType != partsType {
		return Message{mediaType, []byte("sample")}, nil
	}
	value, err := named(source, content[mediaType])
	if err != nil {
		return Message{}, err
	}
	if fields, isObject := value.(map[string]any); isObject && mediaType == formType {
		form := url.Values{}
		for name, field := range fields {
			form[name] = texts(field)
		}
		return Message{mediaType, []byte(form.Encode())}, nil
	} else if isObject && mediaType == partsType {
		return joined(fields)
	}
	body, err := json.Marshal(value, json.Deterministic(true))
	return Message{mediaType, body}, err
}

// joined makes a multipart body: texts are content of any kind, everything else is JSON.
func joined(fields map[string]any) (Message, error) {
	made := map[string]contract.Part{}
	for name, field := range fields {
		if text, isText := field.(string); isText {
			made[name] = contract.Part{MediaType: "application/octet-stream", Content: []byte(text)}
			continue
		}
		text, err := json.Marshal(field, json.Deterministic(true))
		if err != nil {
			return Message{}, err
		}
		made[name] = contract.Part{MediaType: "application/json", Content: text}
	}
	contentType, body, err := contract.Join(made)
	return Message{contentType, body}, err
}

// rank puts JSON before the other media types.
func rank(mediaType string) string {
	if isJSON(mediaType) {
		return "0" + mediaType
	}
	return "1" + mediaType
}

// isJSON reports whether a media type is JSON.
func isJSON(mediaType string) bool {
	return mediaType == "application/json" || strings.HasSuffix(mediaType, "+json")
}

// texts returns a value as it stands in a path, a query, a header or a form.
func texts(value any) []string {
	list, isList := value.([]any)
	if !isList {
		return []string{fmt.Sprint(value)}
	}
	written := make([]string, len(list))
	for index, each := range list {
		written[index] = fmt.Sprint(each)
	}
	return written
}

// named makes a value for a schema of a contract. A schema this package cannot fill is an error, so
// that a test never goes on with a message that does not match.
func named(source *contract.Contract, name string) (any, error) {
	schema, known := source.Schema(name)
	if !known {
		return nil, fmt.Errorf("%s has no schema %s", source.Name, name)
	}
	made := maker{}.build(parts{schema})
	if err := schema.Validate(made); err != nil {
		return nil, fmt.Errorf("no sample for the schema %s: %w", name, err)
	}
	return made, nil
}
