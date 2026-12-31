// The way of the customer's IDM through K01 to the directory of K02.

package main

import (
	"context"
	"encoding/json/v2"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-contract/sample"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/api"
)

const (
	// scim is the media type in which an IDM talks, and known what it shows K02.
	scim  = "application/scim+json"
	known = "Bearer of-the-staff"
	// somebody is a person at the IDM, and suspended says that they may not use the platform any more.
	somebody  = "/scim/v2/Users/" + person
	suspended = `{"Operations":[{"op":"replace","value":{"active":false}}]}`
)

// asIDM sends a request as an IDM does, together with what K02 must not get.
func (e *entrance) asIDM(method, path, body string) (*http.Response, string) {
	e.t.Helper()
	return e.send(method, path, body, "Authorization", known, "Content-Type", scim,
		"Cookie", "of=somebody", "X-Forwarded-For", "192.0.2.7", callctx.HeaderPurpose, "audit")
}

// success returns the status with which an operation says that it has worked.
func success(operation *contract.Operation) int {
	for _, status := range []int{http.StatusOK, http.StatusCreated, http.StatusAccepted, http.StatusNoContent} {
		if _, declared := operation.Responses[strconv.Itoa(status)]; declared {
			return status
		}
	}
	return 0
}

func TestAnIDMReachesTheDirectoryOfK02(t *testing.T) {
	entrance := enter(t, nil)
	for _, operation := range api.Directory.Operations() {
		request, err := sample.NewRequest(operation)
		if err != nil {
			t.Fatal(err)
		}
		target, err := operation.URL(request.Path, url.Values{"other": {"7"}})
		if err != nil {
			t.Fatal(err)
		}
		expected := entrance.directory.answers(operation.ID, success(operation))
		response, text := entrance.asIDM(operation.Method, target, string(request.Body))
		if response.StatusCode != success(operation) || text != expected {
			t.Errorf("%s: status %d, %s", operation.ID, response.StatusCode, text)
			continue
		}
		asked := entrance.directory.last()
		if asked.Operation.ID != operation.ID || !maps.Equal(asked.Path, request.Path) ||
			string(asked.Body) != string(request.Body) || len(asked.Query) > 0 {
			t.Errorf("K02 gets %s %v %v with %s", asked.Operation.ID, asked.Path, asked.Query, asked.Body)
		}
		for name, expected := range map[string]string{
			"Authorization": known, "Cookie": "", "X-Forwarded-For": "",
			callctx.HeaderPurpose: "system.provisioning",
			callctx.HeaderRun:     response.Header.Get(callctx.HeaderRun),
		} {
			if value := asked.Header.Get(name); value != expected {
				t.Errorf("%s: K02 gets %s with %q", operation.ID, name, value)
			}
		}
	}
}

func TestAnIDMLearnsWhereSomebodyNewIs(t *testing.T) {
	entrance := enter(t, nil)
	made, place := entrance.directory.sample("createUser", http.StatusCreated), entrance.home+somebody
	entrance.directory.on("createUser", func(context.Context, *server.Request) (*server.Answer, error) {
		answer := &server.Answer{Status: http.StatusCreated, Raw: made.Body, MediaType: made.MediaType}
		return answer.WithHeader("Location", place), nil
	})
	response, text := entrance.asIDM(http.MethodPost, "/scim/v2/Users", `{"externalId":"7f1c"}`)
	if response.StatusCode != http.StatusCreated || response.Header.Get("Location") != place {
		t.Errorf("status %d with %v, %s", response.StatusCode, response.Header, text)
	}
}

func TestAnIDMLooksForSomebodyByTheParametersOfTheContract(t *testing.T) {
	entrance := enter(t, nil)
	entrance.directory.answers("listUsers", http.StatusOK)
	asked := url.Values{"filter": {`externalId eq "7f1c"`}, "count": {"1"}}
	response, text := entrance.asIDM(http.MethodGet, "/scim/v2/Users?other=7&"+asked.Encode(), "")
	if response.StatusCode != http.StatusOK {
		t.Errorf("status %d, %s", response.StatusCode, text)
	}
	if got := entrance.directory.last().Query.Encode(); got != asked.Encode() {
		t.Errorf("K02 is asked for %q", got)
	}
}

func TestARefusalOfTheDirectoryStaysAsItIs(t *testing.T) {
	entrance := enter(t, nil)
	for _, status := range []int{
		http.StatusBadRequest, http.StatusUnauthorized, http.StatusNotFound, http.StatusConflict,
		http.StatusServiceUnavailable,
	} {
		expected := entrance.directory.answers("changeUser", status)
		response, text := entrance.asIDM(http.MethodPatch, somebody, suspended)
		if response.StatusCode != status || text != expected || response.Header.Get("Content-Type") != scim {
			t.Errorf("instead of %d: status %d, %s", status, response.StatusCode, text)
		}
		asks := response.Header.Get("WWW-Authenticate") == "Bearer"
		if asks != (status == http.StatusUnauthorized) {
			t.Errorf("status %d comes with %v", status, response.Header)
		}
	}
}

func TestK01TellsAnIDMInSCIMWhatIsWrong(t *testing.T) {
	entrance := enter(t, map[string]string{"K02_DIRECTORY_ADDRESS": "https://127.0.0.1:1"})
	for name, each := range map[string]struct {
		shown, body string
		status      int
		kind        string
	}{
		"it shows nothing":     {"", suspended, http.StatusUnauthorized, ""},
		"it shows a password":  {"Basic of-the-staff", suspended, http.StatusUnauthorized, ""},
		"it does not say what": {known, `{"Operations":[]}`, http.StatusBadRequest, "invalidSyntax"},
		"K02 is not there":     {known, suspended, http.StatusServiceUnavailable, ""},
	} {
		response, text := entrance.send(http.MethodPatch, somebody, each.body,
			"Authorization", each.shown, "Content-Type", scim)
		var said struct {
			Schemas []string `json:"schemas"`
			Status  string   `json:"status"`
			Kind    string   `json:"scimType"`
			Detail  string   `json:"detail"`
		}
		if err := json.Unmarshal([]byte(text), &said); err != nil {
			t.Fatalf("%s: %v in %q", name, err, text)
		}
		if response.StatusCode != each.status || said.Status != strconv.Itoa(each.status) ||
			said.Kind != each.kind || len(said.Schemas) != 1 || said.Detail == "" {
			t.Errorf("%s: status %d, %s", name, response.StatusCode, text)
		}
	}
	if written := entrance.kernel.Chain.Entries(""); len(written) != 0 {
		t.Errorf("strangers have filled the evidence chain with %d entries", len(written))
	}
}

func TestWhatSCIMHasNoWordsForIsAShortProblem(t *testing.T) {
	entrance := enter(t, nil)
	for operation, each := range map[string]struct {
		path, reason, code string
		status             int
	}{
		"listGroups": {
			"/scim/v2/Groups", "unavailable.not_built", "k01.unavailable.not_built", http.StatusNotImplemented},
		"listSchemas": {
			"/scim/v2/Schemas", "unavailable.overloaded", "k01.unavailable.provider", http.StatusServiceUnavailable},
	} {
		entrance.directory.refuses(operation, each.reason)
		response, text := entrance.asIDM(http.MethodGet, each.path, "")
		failure := failureIn(t, text)
		if response.StatusCode != each.status || failure["code"] != each.code {
			t.Errorf("%s: status %d, %s", operation, response.StatusCode, text)
		}
		if failure["origin"] != nil || failure["hops"] != nil || failure["evidence"] != nil {
			t.Errorf("%s: the IDM learns too much: %s", operation, text)
		}
	}
}

func TestSomebodyCanBeSuspendedDuringAHalt(t *testing.T) {
	entrance, _ := signedIn(t, nil)
	entrance.halt()
	expected := entrance.directory.answers("changeUser", http.StatusOK)
	response, text := entrance.asIDM(http.MethodPatch, somebody, suspended)
	if response.StatusCode != http.StatusOK || text != expected {
		t.Errorf("status %d, %s", response.StatusCode, text)
	}
}
