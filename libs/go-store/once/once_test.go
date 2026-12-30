// Tests of repeated requests with a real PostgreSQL server.

package once_test

import (
	"errors"
	"net/http"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/once"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	person  = "p-01h2xcejqtf2nbrexx3vqjhp41"
	another = "p-01h2xcejqtf2nbrexx3vqjhp42"
)

var provided = contract.MustLoad([]byte(`{"contract": "k09.test.v1", "version": "0.1.0", "consumers": ["k05"],
 "operations": [
  {"id": "order", "method": "POST", "path": "/v1/orders", "security": [["mtls"]], "parameters": [],
   "request": null, "responses": {"201": {"application/json": "Order"}}},
  {"id": "cancel", "method": "POST", "path": "/v1/orders/{id}", "security": [["mtls"]], "parameters": [],
   "request": null, "responses": {"201": {"application/json": "Order"}}}],
 "schemas": {"$defs": {"Order": {"type": "object"}}}}`))

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// desk carries out orders and counts how often it did.
type desk struct {
	t         *testing.T
	store     *store.Store
	catalogue *problem.Catalogue
	done      atomic.Int32
}

func newDesk(t *testing.T) *desk {
	t.Helper()
	return &desk{
		t: t, store: storetest.Open(t, servicetest.New(t), nil), catalogue: servicetest.Catalogue(t, "k09"),
	}
}

// request returns an order of a person with a key.
func request(subject, key, body string) *server.Request {
	operation, _ := provided.Operation("order")
	return &server.Request{
		Operation: operation, Header: http.Header{"Idempotency-Key": {key}}, Body: []byte(body),
		Call: callctx.Call{Caller: "k05", Token: &callctx.Token{Subject: wire.Pseudonym(subject)}},
	}
}

// work answers with the number of the order.
func (d *desk) work() (*server.Answer, error) {
	number := d.done.Add(1)
	return server.JSON(http.StatusCreated, map[string]int32{"number": number}).
		WithHeader("Location", "/v1/orders/"+strconv.Itoa(int(number))), nil
}

// ask sends a request and returns what comes back.
func (d *desk) ask(asked *server.Request, work func() (*server.Answer, error)) (*server.Answer, error) {
	var answer *server.Answer
	err := d.store.Write(d.t.Context(), func(tx pgx.Tx) error {
		var err error
		answer, err = once.Do(d.t.Context(), tx, d.catalogue, asked, work)
		return err
	})
	return answer, err
}

func TestARepeatGetsTheFirstAnswer(t *testing.T) {
	orders := newDesk(t)
	if _, err := orders.ask(request(person, "a", "one"), orders.work); err != nil {
		t.Fatal(err)
	}
	answer, err := orders.ask(request(person, "a", "one"), orders.work)
	if err != nil {
		t.Fatal(err)
	}
	if string(answer.Raw) != `{"number":1}` || answer.Status != http.StatusCreated ||
		answer.Header.Get("Location") != "/v1/orders/1" || answer.MediaType != "application/json" {
		t.Errorf("the repeat got %d %v %s", answer.Status, answer.Header, answer.Raw)
	}
	if done := orders.done.Load(); done != 1 {
		t.Errorf("carried out %d times", done)
	}
}

func TestTheOrderInABodyDoesNotMatter(t *testing.T) {
	orders := newDesk(t)
	for _, body := range []string{`{"count": 1, "item": "pen"}`, `{"item":"pen","count":1}`} {
		asked := request(person, "a", body)
		asked.MediaType = "application/json"
		if _, err := orders.ask(asked, orders.work); err != nil {
			t.Error(err)
		}
	}
	if done := orders.done.Load(); done != 1 {
		t.Errorf("carried out %d times", done)
	}
}

func TestAKeyBelongsToItsCallerAndItsRequest(t *testing.T) {
	orders := newDesk(t)
	cancel, _ := provided.Operation("cancel")
	otherOperation, otherComponent := request(person, "a", "one"), request(person, "a", "one")
	otherOperation.Operation, otherComponent.Call.Caller = cancel, "k06"
	for name, asked := range map[string]*server.Request{
		"first": request(person, "a", "one"), "another person": request(another, "a", "one"),
		"another key": request(person, "b", "one"), "another operation": otherOperation,
		"another component": otherComponent, "no key": request(person, "", "one"),
	} {
		if answer, err := orders.ask(asked, orders.work); err != nil || answer.Body == nil {
			t.Errorf("%s: %v %v", name, answer, err)
		}
	}
	if done := orders.done.Load(); done != 6 {
		t.Errorf("carried out %d times", done)
	}
	for name, changed := range map[string]func(*server.Request){
		"body":  func(asked *server.Request) { asked.Body = []byte("two") },
		"path":  func(asked *server.Request) { asked.Path = map[string]string{"id": "2"} },
		"query": func(asked *server.Request) { asked.Query = map[string][]string{"id": {"2"}} },
	} {
		asked := request(person, "a", "one")
		changed(asked)
		_, err := orders.ask(asked, orders.work)
		if refused, known := problem.As(err); !known || refused.Code != "k09.conflict.idempotency" {
			t.Errorf("the key with another %s: %v", name, err)
		}
	}
}

func TestAnErrorIsNotRemembered(t *testing.T) {
	orders := newDesk(t)
	failure := errors.New("no paper")
	if _, err := orders.ask(request(person, "a", "one"), func() (*server.Answer, error) {
		return nil, failure
	}); !errors.Is(err, failure) {
		t.Errorf("the failure comes back as %v", err)
	}
	stream := func() (*server.Answer, error) {
		return server.Stream(func(*server.Events) error { return nil }), nil
	}
	if _, err := orders.ask(request(person, "a", "one"), stream); err == nil {
		t.Error("a stream is remembered")
	}
	if _, err := orders.ask(request(person, "a", "one"), orders.work); err != nil || orders.done.Load() != 1 {
		t.Errorf("after the failures: %v, carried out %d times", err, orders.done.Load())
	}
}

func TestRequestsAtTheSameTimeAreCarriedOutOnce(t *testing.T) {
	orders := newDesk(t)
	var group sync.WaitGroup
	for range 8 {
		group.Go(func() {
			if _, err := orders.ask(request(person, "a", "one"), orders.work); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	if done := orders.done.Load(); done != 1 {
		t.Errorf("carried out %d times", done)
	}
}

func TestNothingIsRememberedOfAnErasedPerson(t *testing.T) {
	orders := newDesk(t)
	for _, somebody := range []string{person, another} {
		if _, err := orders.ask(request(somebody, "a", "one"), orders.work); err != nil {
			t.Fatal(err)
		}
	}
	for _, wanted := range []bool{true, false} {
		err := orders.store.Write(t.Context(), func(tx pgx.Tx) error {
			found, err := once.Erase(t.Context(), tx, person)
			if found != wanted {
				t.Errorf("there was something: %t instead of %t", found, wanted)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, somebody := range []string{person, another} {
		if _, err := orders.ask(request(somebody, "a", "one"), orders.work); err != nil {
			t.Fatal(err)
		}
	}
	if done := orders.done.Load(); done != 3 {
		t.Errorf("carried out %d times", done)
	}
}

func TestAKeyIsFreeAfterADay(t *testing.T) {
	orders := newDesk(t)
	for _, key := range []string{"a", "b"} {
		if _, err := orders.ask(request(person, key, "one"), orders.work); err != nil {
			t.Fatal(err)
		}
	}
	err := orders.store.Write(t.Context(), func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), "UPDATE once SET created = created - interval '25 hours'")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := orders.ask(request(person, "a", "two"), orders.work); err != nil || orders.done.Load() != 3 {
		t.Errorf("a day later: %v, carried out %d times", err, orders.done.Load())
	}
	err = orders.store.Read(t.Context(), func(tx pgx.Tx) error {
		var left int
		if err := tx.QueryRow(t.Context(), "SELECT count(*) FROM once").Scan(&left); err != nil {
			return err
		}
		if left != 1 {
			t.Errorf("%d requests are remembered", left)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
