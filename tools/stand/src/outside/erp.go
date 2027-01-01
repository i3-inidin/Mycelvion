// The ERP system of the customer, a tool that knows nothing about the platform. It has the interface that
// the configuration of the guardian names (services/k20-guardian/tests/configuration.json).

package outside

import (
	"crypto/subtle"
	"encoding/json/v2"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"slices"
	"sync"
)

const (
	// ToolHost is where the ERP system answers.
	ToolHost = "erp.example.org"

	// payments is the path of the payments of one company.
	payments = "/api/v2/companies/{company}/payments"
	// accessFile has what somebody has to show who wants something from the ERP system.
	accessFile = "erp-access"
	// ReferenceHeader has the reference that the sender gives a request.
	ReferenceHeader = "X-Request-Reference"
	// maxOrder is the most that an order may have, in bytes.
	maxOrder = 1 << 20
)

// companies are the ones whose books the ERP system keeps.
var companies = []string{"company-01", "company-02"}

// order is what somebody wants to have paid.
type order struct {
	Invoice   string `json:"invoice"`
	Amount    int64  `json:"amount_cents"`
	Currency  string `json:"currency"`
	Creditor  string `json:"creditor"`
	Reference string `json:"reference,omitzero"`
	Date      string `json:"execution_date,omitzero"`
}

// payment is an entry in the books. Requests has the references of the requests that have made or changed
// it, so that everybody can see what has arrived here and how often.
type payment struct {
	ID       string   `json:"id"`
	State    string   `json:"state"`
	Order    order    `json:"order"`
	Requests []string `json:"requests"`
}

// erp keeps the books. Like many such systems it does what it is told as often as it is told: the same
// order a second time is a second payment.
type erp struct {
	access string

	mu    sync.Mutex
	books map[string][]payment
}

// newERP returns an ERP system with empty books and an empty folder that serves whoever shows the access.
func newERP(access string) http.Handler {
	system := &erp{access: access, books: map[string][]payment{}}
	paths := http.NewServeMux()
	paths.HandleFunc("GET "+payments, system.list)
	paths.HandleFunc("POST "+payments, system.create)
	paths.HandleFunc("PUT "+payments+"/{payment}/approval", system.approve)
	new(folder).serve(paths)
	return system.known(paths)
}

// Access returns what somebody has to show who wants something from the ERP system, as the value of the
// header Authorization.
func Access(directory string) (string, error) {
	text, err := fs.ReadFile(os.DirFS(directory), accessFile)
	return string(text), err
}

// known lets only those through who show the access.
func (e *erp) known(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		shown := []byte(r.Header.Get("Authorization"))
		if subtle.ConstantTimeCompare(shown, []byte(e.access)) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			refuse(w, http.StatusUnauthorized, "nobody is known by this")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// list answers with all payments of a company.
func (e *erp) list(w http.ResponseWriter, r *http.Request) {
	company := r.PathValue("company")
	if !slices.Contains(companies, company) {
		refuse(w, http.StatusNotFound, "there is no such company")
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	answer(w, http.StatusOK, map[string][]payment{"payments": e.books[company]})
}

// create makes a payment that waits for its approval.
func (e *erp) create(w http.ResponseWriter, r *http.Request) {
	company := r.PathValue("company")
	if !slices.Contains(companies, company) {
		refuse(w, http.StatusNotFound, "there is no such company")
		return
	}
	var wanted order
	if err := take(w, r, &wanted); err != nil {
		refuse(w, http.StatusBadRequest, err.Error())
		return
	}
	if wanted.Invoice == "" || wanted.Creditor == "" || wanted.Currency == "" || wanted.Amount <= 0 {
		refuse(w, http.StatusUnprocessableEntity, "the order is not complete")
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	made := payment{
		ID: fmt.Sprintf("P-%d", len(e.books[company])+1), State: "open", Order: wanted,
		Requests: []string{r.Header.Get(ReferenceHeader)},
	}
	e.books[company] = append(e.books[company], made)
	answer(w, http.StatusCreated, made)
}

// approve lets an open payment go out.
func (e *erp) approve(w http.ResponseWriter, r *http.Request) {
	var nothing struct{}
	if err := take(w, r, &nothing); err != nil {
		refuse(w, http.StatusBadRequest, err.Error())
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	kept := e.books[r.PathValue("company")]
	index := slices.IndexFunc(kept, func(each payment) bool { return each.ID == r.PathValue("payment") })
	if index < 0 {
		refuse(w, http.StatusNotFound, "there is no such payment")
		return
	}
	found := &kept[index]
	found.Requests = append(found.Requests, r.Header.Get(ReferenceHeader))
	if found.State != "open" {
		refuse(w, http.StatusConflict, "the payment was approved before")
		return
	}
	found.State = "approved"
	answer(w, http.StatusOK, found)
}

// take reads the body of a request, which has to be one JSON object of known members.
func take(w http.ResponseWriter, r *http.Request, into any) error {
	return json.UnmarshalRead(http.MaxBytesReader(w, r.Body, maxOrder), into, json.RejectUnknownMembers(true))
}

// refuse says why the ERP system does not do something.
func refuse(w http.ResponseWriter, status int, reason string) {
	answer(w, status, map[string]string{"error": reason})
}

func answer(w http.ResponseWriter, status int, content any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// Whoever does not wait for the answer does not get it.
	_ = json.MarshalWrite(w, content)
}
