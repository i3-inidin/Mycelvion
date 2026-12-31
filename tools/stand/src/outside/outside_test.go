package outside

import (
	"encoding/json/v2"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp"
	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp/timestamptest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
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
	// The first one is the account of the platform, which is nobody.
	for _, each := range realm.Users[1:] {
		expected := []string{"/staff"}
		if strings.HasPrefix(each.Name, "auditors-") {
			expected = append(expected, "/auditors")
		}
		if !slices.Equal(each.Groups, expected) || passwords[each.Name] == "" {
			t.Errorf("%s is in %q", each.Name, each.Groups)
		}
	}
	if len(realm.Users) != 5 || len(passwords) != 4 || passwords["auditors-1"] == passwords["auditors-2"] {
		t.Errorf("there are %d people with %d passwords", len(realm.Users), len(passwords))
	}
}

func TestAConfigurationGetsWhatThisWorldHas(t *testing.T) {
	directory := created(t)
	document, err := json.Marshal(map[string]string{
		"trust_anchor": unknown, "hash": unknownToken, "valid_until": unknownDay, "other": "stays",
	})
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
	own, err := secretsOf(directory)
	if err != nil || len(own.Push) < 43 || found["hash"] != string(wire.SHA256([]byte(own.Push))) {
		t.Errorf("the unit knows the token of %d characters by %q, %v", len(own.Push), found["hash"], err)
	}
	day, err := time.Parse(time.DateOnly, found["valid_until"])
	if err != nil || time.Until(day) < 28*24*time.Hour {
		t.Errorf("the token is good until %q, %v", found["valid_until"], err)
	}
}

func TestSomeGroupsHaveMorePeople(t *testing.T) {
	names := map[string]bool{}
	for _, each := range peopleOf([]string{"auditors", "model-admins"}) {
		names[each.Name] = true
	}
	if len(names) != 10 || !names["model-admins-6"] || names["auditors-3"] {
		t.Errorf("the people are %v", names)
	}
}

func TestKeycloakGetsItsAdministrator(t *testing.T) {
	directory := created(t)
	own, err := secretsOf(directory)
	if err != nil || own.Password == "" ||
		!strings.Contains(string(read(t, directory, AdministratorFile)), "ADMIN_PASSWORD="+own.Password+"\n") {
		t.Errorf("Keycloak does not get the password of its administrator, %v", err)
	}
}

func TestTheAdministratorChangesAccounts(t *testing.T) {
	directory := created(t)
	own, err := secretsOf(directory)
	if err != nil {
		t.Fatal(err)
	}
	var said []string
	answers := map[string]string{
		"POST /realms/master/protocol/openid-connect/token": `{"access_token":"of-the-administrator"}`,
		"GET /admin/realms/customer/users":                  `[{"id":"7f1c","enabled":true,"kept":1}]`,
		"PUT /admin/realms/customer/users/7f1c":             "",
		"POST /scim/v2/Users":                               `{"id":"p-1"}`,
		"PATCH /scim/v2/Users/p-1":                          "",
	}
	office, err := NewAdministrator(directory, way(func(r *http.Request) *http.Response {
		content, _ := io.ReadAll(r.Body)
		place := r.Method + " " + r.URL.Path
		said = append(said, place+" "+r.Header.Get("Authorization")+" "+string(content))
		answer, known := answers[place]
		status := http.StatusOK
		if !known {
			status = http.StatusNotFound
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(answer)), Request: r}
	}))
	if err != nil {
		t.Fatal(err)
	}
	if err := office.Disable(t.Context(), "ada"); err != nil {
		t.Fatal(err)
	}
	var sent map[string]any
	put, text, _ := strings.Cut(said[len(said)-1], " Bearer of-the-administrator ")
	if err := json.Unmarshal([]byte(text), &sent); err != nil || put != "PUT /admin/realms/customer/users/7f1c" ||
		sent["enabled"] != false || sent["kept"] != 1.0 {
		t.Errorf("the administrator says %q, %v", said, err)
	}
	id, err := office.Enrol(t.Context(), "ada")
	if err != nil || id != "p-1" || !strings.Contains(said[len(said)-1], "Bearer "+own.Push) {
		t.Errorf("the platform knows %q, %v", id, err)
	}
	if err := office.Suspend(t.Context(), id); err != nil {
		t.Error(err)
	}
	if err := office.Suspend(t.Context(), "p-2"); err == nil {
		t.Error("a push that the platform does not take counts")
	}
}

// way answers requests without a connection.
type way func(*http.Request) *http.Response

// RoundTrip implements http.RoundTripper.
func (w way) RoundTrip(request *http.Request) (*http.Response, error) {
	return w(request), nil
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
	own, err := shown(filepath.Join(directory, DoorFiles, "people"))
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
	browser, err := NewBrowser(way, Home)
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
