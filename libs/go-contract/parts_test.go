// Tests of multipart bodies: what goes in comes out, and every part has to match the contract.

package contract_test

import (
	"bytes"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-contract/sample"
)

// keeping is a contract with an operation that takes a described content.
var keeping = contract.MustLoad([]byte(`{"contract": "k09.test.v1", "version": "0.1.0", "consumers": ["k05"],
 "operations": [{"id": "keep", "method": "POST", "path": "/v1/keep", "security": [["mtls"]], "parameters": [],
  "request": {"required": true, "content": {"multipart/form-data": "Kept"}}, "responses": {"204": {}}}],
 "schemas": {"$defs": {
  "About": {"type": "object", "required": ["name"], "properties": {"name": {"type": "string", "minLength": 3}}},
  "Kept": {"type": "object", "required": ["about", "content"], "properties":
   {"about": {"$ref": "#/$defs/About"}, "content": {"type": "string"}}}}}}`))

var (
	about   = contract.Part{MediaType: "application/json; charset=utf-8", Content: []byte(`{"name": "travel"}`)}
	content = contract.Part{MediaType: "application/octet-stream", Content: []byte("--x\r\n\x00{\r\n--")}
)

// join returns a body of parts and its content type.
func join(t *testing.T, parts map[string]contract.Part) (string, []byte) {
	t.Helper()
	contentType, body, err := contract.Join(parts)
	if err != nil {
		t.Fatal(err)
	}
	return contentType, body
}

func TestPartsComeBack(t *testing.T) {
	keep, _ := keeping.Operation("keep")
	contentType, body := join(t, map[string]contract.Part{"about": about, "content": content})
	if mediaType, err := keep.CheckRequest(contentType, body); err != nil || mediaType != "multipart/form-data" {
		t.Errorf("%s: %v", mediaType, err)
	}
	parts, err := contract.Parts(contentType, body)
	if err != nil || len(parts) != 2 || parts["about"].MediaType != about.MediaType {
		t.Fatalf("parts %v, %v", parts, err)
	}
	if !bytes.Equal(parts["content"].Content, content.Content) {
		t.Errorf("content %q", parts["content"].Content)
	}
}

func TestFaultyPartsAreRefused(t *testing.T) {
	keep, _ := keeping.Operation("keep")
	twoNames := []byte(`{"name": "abc", "name": "abd"}`)
	for name, parts := range map[string]map[string]contract.Part{
		"a part is missing":    {"about": about},
		"JSON in a wrong form": {"about": {"application/json", []byte(`{"name": 1}`)}, "content": content},
		"a member comes twice": {"about": {"application/json", twoNames}, "content": content},
		"a part is not JSON":   {"about": {"text/plain", about.Content}, "content": content},
	} {
		if _, err := keep.CheckRequest(join(t, parts)); err == nil {
			t.Errorf("accepted although %s", name)
		}
	}
	contentType, body := join(t, map[string]contract.Part{"about": about, "content": content})
	if _, err := keep.CheckRequest(contentType, body[:len(body)-20]); err == nil {
		t.Error("a body that breaks off is accepted")
	}
	if _, err := keep.CheckRequest("multipart/form-data", body); err == nil {
		t.Error("a body without its boundary is accepted")
	}
	twice := bytes.Replace(body, []byte(`name=content`), []byte(`name=about`), 1)
	if _, err := contract.Parts(contentType, twice); err == nil {
		t.Error("two parts with the same name are accepted")
	}
}

func TestASampleOfAMultipartBody(t *testing.T) {
	keep, _ := keeping.Operation("keep")
	request, err := sample.NewRequest(keep)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := keep.CheckRequest(request.MediaType, request.Body); err != nil {
		t.Errorf("%v: %s", err, request.Body)
	}
}
