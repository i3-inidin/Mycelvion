// The browser of a person in a test.

package idmtest

import (
	"errors"
	"fmt"
	"html"
	"io"
	"maps"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

// maxRedirects is where a browser stops following.
const maxRedirects = 10

// loginForm finds where the login form of a page leads.
var loginForm = regexp.MustCompile(`<form[^>]*\saction="([^"]+)"`)

// Browser is the browser of one person. It keeps cookies and follows redirects.
type Browser struct {
	t      *testing.T
	client *http.Client
	page   string
}

// NewBrowser returns a browser that reaches the given sites. Its way ends where an address begins with
// home, which nobody has to answer.
func NewBrowser(t *testing.T, home string, ways ...map[string]http.RoundTripper) *Browser {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	reachable := sites{}
	for _, each := range ways {
		maps.Copy(reachable, each)
	}
	return &Browser{t: t, client: &http.Client{
		Jar: jar, Transport: reachable, Timeout: time.Minute,
		CheckRedirect: func(next *http.Request, before []*http.Request) error {
			if strings.HasPrefix(next.URL.String(), home) {
				return http.ErrUseLastResponse
			}
			if len(before) >= maxRedirects {
				return errors.New("the redirects have no end")
			}
			return nil
		},
	}}
}

// Open goes to an address. It returns the address at home at which the way ends, or nil when a page
// wants something from the person first.
func (b *Browser) Open(address string) *url.URL {
	b.t.Helper()
	response, err := b.client.Get(address)
	return b.arrive(response, err)
}

// Login fills in the login form on the page and sends it.
func (b *Browser) Login(user, password string) *url.URL {
	b.t.Helper()
	found := loginForm.FindStringSubmatch(b.page)
	if found == nil {
		b.t.Fatalf("no login form on the page:\n%s", b.page)
	}
	response, err := b.client.PostForm(html.UnescapeString(found[1]),
		url.Values{"username": {user}, "password": {password}})
	return b.arrive(response, err)
}

// Page returns what the person sees.
func (b *Browser) Page() string { return b.page }

// arrive keeps the page that the browser has got to.
func (b *Browser) arrive(response *http.Response, err error) *url.URL {
	b.t.Helper()
	if err != nil {
		b.t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	text, err := io.ReadAll(response.Body)
	if err != nil {
		b.t.Fatal(err)
	}
	b.page = string(text)
	if response.StatusCode != http.StatusFound && response.StatusCode != http.StatusSeeOther {
		return nil
	}
	target, err := response.Location()
	if err != nil {
		b.t.Fatal(err)
	}
	return target
}

// sites sends every request over the way to its host.
type sites map[string]http.RoundTripper

// RoundTrip implements http.RoundTripper.
func (s sites) RoundTrip(request *http.Request) (*http.Response, error) {
	way, known := s[request.URL.Host]
	if !known {
		return nil, fmt.Errorf("the browser knows no way to %s", request.URL.Host)
	}
	return way.RoundTrip(request)
}
