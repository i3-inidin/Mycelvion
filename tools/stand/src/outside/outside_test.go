package outside

import (
	"encoding/json/v2"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp"
	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp/timestamptest"
)

// created returns the directory of a new outside world.
func created(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	if err := Create(directory, []string{"auditors"}); err != nil {
		t.Fatal(err)
	}
	return directory
}

// read returns a file of an outside world.
func read(t *testing.T, directory, name string) []byte {
	t.Helper()
	text, err := fs.ReadFile(os.DirFS(directory), name)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

func TestTheIdentityProviderKnowsPeopleAndPlatform(t *testing.T) {
	directory := created(t)
	var realm struct {
		Groups []struct {
			Attributes map[string][]string `json:"attributes"`
		} `json:"groups"`
		Users []struct {
			Name   string   `json:"username"`
			Groups []string `json:"groups"`
		} `json:"users"`
		Clients []struct {
			Redirects  []string          `json:"redirectUris"`
			Attributes map[string]string `json:"attributes"`
		} `json:"clients"`
	}
	if err := json.Unmarshal(read(t, directory, "realm/customer-realm.json"), &realm); err != nil {
		t.Fatal(err)
	}
	if len(realm.Groups) != 2 || !slices.Equal(realm.Groups[0].Attributes["group-id"], []string{"auditors"}) {
		t.Errorf("groups %+v", realm.Groups)
	}
	if len(realm.Clients) != 1 || realm.Clients[0].Redirects[0] != "https://mycelvion.example.org/v1/callback/staff" {
		t.Errorf("clients %+v", realm.Clients)
	}
	if keys := realm.Clients[0].Attributes["jwks.url"]; keys != "http://customer:8080/v1/client-keys" {
		t.Errorf("the keys of the platform are at %q", keys)
	}
	passwords, err := People(directory)
	if err != nil {
		t.Fatal(err)
	}
	for _, each := range realm.Users {
		expected := []string{"/staff"}
		if strings.HasPrefix(each.Name, "auditors-") {
			expected = append(expected, "/auditors")
		}
		if !slices.Equal(each.Groups, expected) || passwords[each.Name] == "" {
			t.Errorf("%s is in %q", each.Name, each.Groups)
		}
	}
	if len(realm.Users) != 4 || len(passwords) != 4 || passwords["auditors-1"] == passwords["auditors-2"] {
		t.Errorf("there are %d people with %d passwords", len(realm.Users), len(passwords))
	}
}

func TestAConfigurationGetsTheAuthorityOfThisWorld(t *testing.T) {
	directory := created(t)
	document, err := json.Marshal(map[string]string{"trust_anchor": unknown, "other": "stays"})
	if err != nil {
		t.Fatal(err)
	}
	filled, err := Fill(directory, document)
	if err != nil {
		t.Fatal(err)
	}
	var found map[string]string
	if err := json.Unmarshal(filled, &found); err != nil {
		t.Fatal(err)
	}
	if found["trust_anchor"] != string(read(t, directory, anchorFile)) || found["other"] != "stays" {
		t.Errorf("the unit reads %q", found)
	}
}

func TestTheTimeStampsOfTheSupplierCount(t *testing.T) {
	directory := created(t)
	signer, err := issued(filepath.Join(directory, SupplierFiles), stampsFile)
	if err != nil {
		t.Fatal(err)
	}
	stamps, err := timestamptest.With(signer)
	if err != nil {
		t.Fatal(err)
	}
	trusted, err := timestamp.ParseAuthorities(read(t, directory, anchorFile))
	if err != nil {
		t.Fatal(err)
	}
	query, err := timestamp.NewQuery([]byte("a checkpoint"))
	if err != nil {
		t.Fatal(err)
	}
	question, err := query.Question()
	if err != nil {
		t.Fatal(err)
	}
	answer, err := stamps.Answer(question)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := query.Read(answer, trusted); err != nil {
		t.Errorf("the platform does not take the time stamp: %v", err)
	}
}

// site serves pages of the platform's host with the certificate of an outside world.
func site(t *testing.T, directory string, pages http.Handler) (address, port string) {
	t.Helper()
	own, err := shown(filepath.Join(directory, EdgeFiles))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(pages)
	server.TLS = own
	server.StartTLS()
	t.Cleanup(server.Close)
	at, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	return "https://" + PlatformHost + ":" + at.Port(), at.Port()
}

// visitor returns a browser that knows an outside world.
func visitor(t *testing.T, directory string) *Browser {
	t.Helper()
	way, err := Way(directory, map[string]string{PlatformHost: "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(way.CloseIdleConnections)
	browser, err := NewBrowser(way)
	if err != nil {
		t.Fatal(err)
	}
	return browser
}

func TestABrowserSignsSomebodyIn(t *testing.T) {
	directory, pages := created(t), http.NewServeMux()
	address, _ := site(t, directory, pages)
	pages.HandleFunc("GET /start", func(writer http.ResponseWriter, request *http.Request) {
		http.SetCookie(writer, &http.Cookie{
			Name: "seen", Value: "1", Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode,
		})
		http.Redirect(writer, request, "/login", http.StatusFound)
	})
	pages.HandleFunc("GET /login", func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(writer, `<form id="f" action="`+address+`/check?a=1&amp;b=2" method="post">`)
	})
	pages.HandleFunc("POST /check", func(writer http.ResponseWriter, request *http.Request) {
		if _, err := request.Cookie("seen"); err != nil || request.URL.Query().Get("b") != "2" ||
			request.PostFormValue("username") != "ada" || request.PostFormValue("password") != "right" {
			writer.WriteHeader(http.StatusForbidden)
			return
		}
		http.Redirect(writer, request, Home+"?code=42", http.StatusSeeOther)
	})
	browser := visitor(t, directory)
	if reached, err := browser.Open(t.Context(), address+"/start"); err != nil || reached != nil {
		t.Fatalf("the browser is at %v, %v", reached, err)
	}
	if reached, err := browser.Login(t.Context(), "ada", "wrong"); err != nil || reached != nil {
		t.Errorf("a wrong password leads to %v, %v", reached, err)
	}
	if _, err := browser.Login(t.Context(), "ada", "right"); err == nil {
		t.Error("the browser finds a login form on a page without one")
	}
	if _, err := browser.Open(t.Context(), address+"/start"); err != nil {
		t.Fatal(err)
	}
	reached, err := browser.Login(t.Context(), "ada", "right")
	if err != nil || reached == nil || reached.Query().Get("code") != "42" {
		t.Errorf("the right password leads to %v, %v", reached, err)
	}
}

func TestTheEdgeLeadsOnlyWhereSomebodyHasToGo(t *testing.T) {
	unit := func(name string) string {
		inside := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			_, _ = io.WriteString(writer, name+" "+request.URL.Path) //nolint:gosec // plain text for this test
		}))
		t.Cleanup(inside.Close)
		return inside.URL
	}
	edge, err := waysThrough([]Door{
		{Requests: SigningIn, Address: unit("k02"), Transport: http.DefaultTransport},
		{Requests: Bringing, Address: unit("k02-directory"), Transport: http.DefaultTransport},
	}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	for wish, answer := range map[string]string{
		"GET /v1/authorize":      "k02 /v1/authorize",
		"GET /v1/callback/staff": "k02 /v1/callback/staff",
		"PATCH /scim/v2/Users/1": "k02-directory /scim/v2/Users/1",
		"GET /v1/revocations":    "404 page not found",
		"POST /v1/authorize":     "Method Not Allowed",
	} {
		method, path, _ := strings.Cut(wish, " ")
		recorder := httptest.NewRecorder()
		edge.ServeHTTP(recorder, httptest.NewRequestWithContext(t.Context(), method, path, nil))
		if got := strings.TrimSpace(recorder.Body.String()); got != answer {
			t.Errorf("%s: %q, not %q", wish, got, answer)
		}
	}
}

func TestABrowserKnowsOnlyItsWorld(t *testing.T) {
	address, port := site(t, created(t), http.NotFoundHandler())
	stranger := visitor(t, created(t))
	if _, err := stranger.Open(t.Context(), address); err == nil {
		t.Error("a browser believes the authority of another world")
	}
	if _, err := stranger.Open(t.Context(), "https://elsewhere.example.org:"+port); err == nil {
		t.Error("a browser finds a host that is not there")
	}
}
