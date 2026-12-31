package checks

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
)

const doorContract = `{"contract": "k01.test.v1", "version": "0.1.0", "consumers": ["all"], "operations": [
 {"id": "ask", "method": "POST", "path": "/v1/questions", "security": [["session"]], "parameters": [],
  "request": {"required": true, "content": {"application/json": "question"}},
  "responses": {"200": {"application/json": "question"}}}],
 "schemas": {"$schema": "https://json-schema.org/draft/2020-12/schema",
  "$defs": {"question": {"type": "object", "required": ["text"], "properties": {"text": {"const": "why"}}}}}}`

// answering is a door that answers everybody with one status.
type answering struct {
	t      *testing.T
	status int
}

// RoundTrip implements http.RoundTripper.
func (a answering) RoundTrip(request *http.Request) (*http.Response, error) {
	if request.URL.String() != "https://people.example.org/v1/questions" || request.ContentLength == 0 {
		a.t.Errorf("%s with %d bytes", request.URL, request.ContentLength)
	}
	answer := httptest.NewRecorder()
	answer.WriteHeader(a.status)
	return answer.Result(), nil
}

func TestAStrangerMustNotGetIn(t *testing.T) {
	operation, _ := contract.MustLoad([]byte(doorContract)).Operation("ask")
	if !fromOutside(operation) {
		t.Fatal("nobody calls the operation from outside")
	}
	for status, fine := range map[int]bool{
		http.StatusUnauthorized: true, http.StatusServiceUnavailable: true, http.StatusSeeOther: true,
		http.StatusOK: false, http.StatusAccepted: false,
		http.StatusInternalServerError: false, http.StatusBadGateway: false,
	} {
		err := stranger(t.Context(), answering{t, status}, "people.example.org", operation)
		if (err == nil) != fine {
			t.Errorf("status %d: %v", status, err)
		}
	}
	public := strings.Replace(doorContract, `"security": [["session"]]`, `"security": [], "public": true`, 1)
	operation, _ = contract.MustLoad([]byte(public)).Operation("ask")
	if err := stranger(t.Context(), answering{t, http.StatusOK}, "people.example.org", operation); err != nil {
		t.Errorf("what is for everybody: %v", err)
	}
}
