// The browser of a person. It knows nothing about the platform: it opens pages, keeps cookies, follows
// redirects and fills in the login form of the identity provider.

package outside

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	// Metadata is where the identity provider describes itself.
	Metadata = issuer + "/.well-known/openid-configuration"

	// maxRedirects is where a browser stops following, maxPage how much of a page it reads.
	maxRedirects = 10
	maxPage      = 1 << 20
	pageWait     = 30 * time.Second
)

// loginForm finds where the login form of a page leads.
var loginForm = regexp.MustCompile(`<form[^>]*\saction="([^"]+)"`)

// Way returns the way of a browser to the outside world. Places say for each host where it is, because
// nobody else knows the names of this world.
func Way(directory string, places map[string]string) (*http.Transport, error) {
	trust, err := Trust(directory)
	if err != nil {
		return nil, err
	}
	return &http.Transport{
		TLSClientConfig: trust, ForceAttemptHTTP2: true, TLSHandshakeTimeout: pageWait,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			place, known := places[host]
			if !known {
				return nil, fmt.Errorf("there is no %s in the outside world", host)
			}
			var dialer net.Dialer
			return dialer.DialContext(ctx, network, net.JoinHostPort(place, port))
		},
	}, nil
}

// Browser is the browser of one person.
type Browser struct {
	client *http.Client
	page   string
}

// Fault is the page of a server that cannot do what the person wants.
type Fault struct {
	Status int
	Page   string
}

// Error implements error.
func (f *Fault) Error() string { return fmt.Sprintf("a page with status %d:\n%s", f.Status, f.Page) }

// NewBrowser returns a browser without any cookies. It does not go to addresses that begin with end, such
// as Home, where somebody else reads what it brings; without an end it goes everywhere.
func NewBrowser(way http.RoundTripper, end string) (*Browser, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	return &Browser{client: &http.Client{
		Jar: jar, Transport: way, Timeout: pageWait,
		CheckRedirect: func(next *http.Request, before []*http.Request) error {
			if end != "" && strings.HasPrefix(next.URL.String(), end) {
				return http.ErrUseLastResponse
			}
			if len(before) >= maxRedirects {
				return errors.New("the redirects have no end")
			}
			return nil
		},
	}}, nil
}

// Open goes to an address, as if a page of its own host had a link to it. It returns the address at which the way
// of the browser ends, or nil when it shows a page.
func (b *Browser) Open(ctx context.Context, address string) (*url.URL, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "text/html,*/*;q=0.8")
	request.Header.Set("Sec-Fetch-Site", "same-origin")
	return b.send(request)
}

// Login fills in the login form on the page and sends it.
func (b *Browser) Login(ctx context.Context, name, password string) (*url.URL, error) {
	found := loginForm.FindStringSubmatch(b.page)
	if found == nil {
		return nil, fmt.Errorf("there is no login form on the page:\n%s", b.page)
	}
	form := url.Values{"username": {name}, "password": {password}}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, html.UnescapeString(found[1]),
		strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return b.send(request)
}

// Fetch sends a request as the script of a page does, with the cookies of the browser. Only the context
// bounds its time, because an answer can be a stream. The caller closes the body.
func (b *Browser) Fetch(
	ctx context.Context, method, address string, header http.Header, body []byte,
) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	request.Header = header
	unbounded := *b.client
	unbounded.Timeout = 0
	return unbounded.Do(request)
}

// Page returns what the person sees.
func (b *Browser) Page() string { return b.page }

// send sends a request and keeps the page that the browser gets to.
func (b *Browser) send(request *http.Request) (*url.URL, error) {
	response, err := b.client.Do(request)
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()
	text, err := io.ReadAll(io.LimitReader(response.Body, maxPage))
	if err != nil {
		return nil, err
	}
	b.page = string(text)
	switch status := response.StatusCode; {
	case status >= http.StatusInternalServerError:
		return nil, &Fault{status, b.page}
	case status != http.StatusFound && status != http.StatusSeeOther:
		return nil, nil
	}
	return response.Location()
}
