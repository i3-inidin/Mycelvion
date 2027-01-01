package outside

import (
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const order01 = `{"invoice": "R-1", "amount_cents": 1250, "currency": "EUR", "creditor": "K-7"}`

// asked sends a request to an ERP system and returns its answer.
func asked(t *testing.T, system http.Handler, access, line, body string) *httptest.ResponseRecorder {
	t.Helper()
	method, path, _ := strings.Cut(line, " ")
	request := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	request.Header.Set("Authorization", access)
	request.Header.Set(referenceHeader, "request of "+method)
	recorder := httptest.NewRecorder()
	system.ServeHTTP(recorder, request)
	return recorder
}

// booked returns the payments of a company.
func booked(t *testing.T, system http.Handler, company string) []payment {
	t.Helper()
	recorder := asked(t, system, "right", "GET /api/v2/companies/"+company+"/payments", "")
	var found struct {
		Payments []payment `json:"payments"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &found); err != nil || recorder.Code != http.StatusOK {
		t.Fatalf("status %d, %v", recorder.Code, err)
	}
	return found.Payments
}

func TestTheERPSystemKeepsWhatArrives(t *testing.T) {
	system := newERP("right")
	const all = "/api/v2/companies/company-01/payments"
	for _, step := range []struct {
		line, body string
		status     int
	}{
		{"POST " + all, order01, http.StatusCreated},
		{"POST " + all, order01, http.StatusCreated},
		{"PUT " + all + "/P-2/approval", "{}", http.StatusOK},
		{"PUT " + all + "/P-2/approval", "{}", http.StatusConflict},
	} {
		if got := asked(t, system, "right", step.line, step.body); got.Code != step.status {
			t.Errorf("%s: status %d, %s", step.line, got.Code, got.Body)
		}
	}
	found := booked(t, system, "company-01")
	if len(found) != 2 || found[0].State != "open" || found[1].State != "approved" {
		t.Fatalf("the books have %+v", found)
	}
	if found[0].Order != (order{Invoice: "R-1", Amount: 1250, Currency: "EUR", Creditor: "K-7"}) {
		t.Errorf("the order is %+v", found[0].Order)
	}
	arrived := []string{"request of POST", "request of PUT", "request of PUT"}
	if !slices.Equal(found[1].Requests, arrived) {
		t.Errorf("the requests are %q", found[1].Requests)
	}
	if other := booked(t, system, "company-02"); len(other) != 0 {
		t.Errorf("the other company has %+v", other)
	}
}

func TestTheERPSystemRefusesWhatItCannotDo(t *testing.T) {
	system := newERP("right")
	const all = "/api/v2/companies/company-01/payments"
	for _, step := range []struct {
		access, line, body string
		status             int
	}{
		{"wrong", "POST " + all, order01, http.StatusUnauthorized},
		{"", "GET " + all, "", http.StatusUnauthorized},
		{"right", "POST /api/v2/companies/company-03/payments", order01, http.StatusNotFound},
		{"right", "GET /api/v2/companies/company-03/payments", "", http.StatusNotFound},
		{"right", "PUT " + all + "/P-1/approval", "{}", http.StatusNotFound},
		{"right", "POST " + all, `{"invoice": "R-1"}`, http.StatusUnprocessableEntity},
		{"right", "POST " + all, `{"invoice": "R-1", "iban": "unknown"}`, http.StatusBadRequest},
		{"right", "DELETE " + all, "", http.StatusMethodNotAllowed},
	} {
		if got := asked(t, system, step.access, step.line, step.body); got.Code != step.status {
			t.Errorf("%s: status %d, %s", step.line, got.Code, got.Body)
		}
	}
	if found := booked(t, system, "company-01"); len(found) != 0 {
		t.Errorf("the books have %+v", found)
	}
}

func TestTheERPSystemHasAHostAndAnAccessOfItsOwn(t *testing.T) {
	directory := created(t)
	access, err := Access(directory)
	if err != nil || !strings.HasPrefix(access, "Bearer ") {
		t.Fatalf("the access is not there: %v", err)
	}
	if kept, err := Access(filepath.Join(directory, SupplierFiles)); err != nil || kept != access {
		t.Errorf("the ERP system knows another one: %v", err)
	}
	if other, err := Access(created(t)); err != nil || other == access {
		t.Errorf("another world has the same access: %v", err)
	}
	own, err := issued(filepath.Join(directory, SupplierFiles), identityFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{StampHost, ToolHost} {
		if err := own.Leaf.VerifyHostname(host); err != nil {
			t.Error(err)
		}
	}
}

// The configuration of the guardian and the ERP system have to fit together, and nothing else checks that.
func TestTheGuardianFindsTheERPSystem(t *testing.T) {
	text, err := os.ReadFile("../../../../services/k20-guardian/tests/configuration.json")
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		Targets []struct {
			Name     string `json:"name"`
			Resource string `json:"resource"`
		} `json:"targets"`
		Rest struct {
			Address   string `json:"address"`
			Reference string `json:"correlation_header"`
			Routes    []struct {
				Action string `json:"action"`
				Method string `json:"method"`
				Path   string `json:"path"`
			} `json:"routes"`
		} `json:"rest"`
	}
	if err := json.Unmarshal(text, &document); err != nil {
		t.Fatal(err)
	}
	if document.Rest.Address != "https://"+ToolHost+"/api/v2" || document.Rest.Reference != referenceHeader {
		t.Errorf("the guardian goes to %s with %s", document.Rest.Address, document.Rest.Reference)
	}
	// What a request of each action says, and the kind of target it is for.
	bodies := map[string][2]string{
		"payment.create": {order01, "erp:"}, "payment.approve": {"{}", "erp:"}, "file.write": {note01, "files:"},
	}
	system := newERP("right")
	for _, target := range document.Targets {
		for _, route := range document.Rest.Routes {
			path := strings.NewReplacer("{$target}", target.Resource, "{payment}", "P-1").Replace(route.Path)
			body, kind := bodies[route.Action][0], bodies[route.Action][1]
			got := asked(t, system, "right", route.Method+" /api/v2"+path, body)
			done := got.Code == http.StatusCreated || got.Code == http.StatusOK
			// The guardian also lets a payment for a folder through if K11 permits it.
			if fits := strings.HasPrefix(target.Name, kind); done != fits || !fits && got.Code != http.StatusNotFound {
				t.Errorf("%s %s: status %d, %s", route.Method, path, got.Code, got.Body)
			}
		}
	}
}
