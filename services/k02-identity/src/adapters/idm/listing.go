// The directory of an IDM over SCIM 2.0 (RFC 7643 and RFC 7644), where K02 reads who is still there (K02
// LLD 6.3). The IDM is the server here; when it pushes, K02 is.

package idm

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/reconcile"
)

const (
	// perPage is how many accounts K02 asks for at once; an IDM may give fewer. maxAccounts bounds all of
	// them together, because K02 reads everything before it changes anything.
	perPage     = 100
	maxAccounts = 100_000
	// pagePatience bounds the request for one page, maxPage the page. An account has all its groups.
	pagePatience = 30 * time.Second
	maxPage      = 16 << 20
	// wanted are the attributes that K02 reads.
	wanted = "externalId,userName,active,displayName,name,emails,groups"
	// externalID is the attribute with the identifier from the directory behind an IDM, such as objectGUID.
	externalID = "externalId"
)

// ListingSettings is what the operator decides for the directory of an IDM (contract
// k02.configuration.v1).
type ListingSettings struct {
	// Address is the one below which Users and Groups are.
	Address string
	// Scopes are what K02 asks for with its token; without them it gets what the IDM gives by itself.
	Scopes []string
	// SubjectAttribute has the identifier that a sign-in brings: id or externalId.
	SubjectAttribute string
}

// Listing reads the directory of an IDM, one comparison at a time. It implements reconcile.IDM.
type Listing struct {
	connection *Connection
	settings   ListingSettings
	http       *http.Client
	// token lets K02 read until ends. It is nowhere else.
	token string
	ends  time.Time
}

// Listing returns the directory of the IDM behind a connection, over the same pinned channel.
func (c *Connection) Listing(settings ListingSettings) *Listing {
	channel := *c.http
	channel.Timeout = pagePatience
	return &Listing{connection: c, settings: settings, http: &channel}
}

// account is a person as an IDM lists them.
type account struct {
	ID         string `json:"id"`
	ExternalID string `json:"externalId"`
	Active     *bool  `json:"active"`
	User       string `json:"userName"`
	Display    string `json:"displayName"`
	Name       struct {
		Formatted string `json:"formatted"`
		Given     string `json:"givenName"`
		Family    string `json:"familyName"`
	} `json:"name"`
	Emails []struct {
		Value   string `json:"value"`
		Primary bool   `json:"primary"`
	} `json:"emails"`
	Groups []struct {
		Value string `json:"value"`
	} `json:"groups"`
}

// page is a part of a list of accounts.
type page struct {
	Total     int       `json:"totalResults"`
	Resources []account `json:"Resources"`
}

// People implements reconcile.IDM.
func (l *Listing) People(ctx context.Context) ([]reconcile.Entry, error) {
	var entries []reconcile.Entry
	for start := 1; ; start = len(entries) + 1 {
		part, err := l.list(ctx, url.Values{
			"attributes": {wanted}, "startIndex": {strconv.Itoa(start)}, "count": {strconv.Itoa(perPage)},
		})
		if err != nil {
			return nil, fmt.Errorf("list of people from %d: %w", start, err)
		}
		for _, found := range part.Resources {
			entries = append(entries, l.entry(found))
		}
		switch {
		case len(entries) > maxAccounts:
			return nil, fmt.Errorf("it has more than %d people", maxAccounts)
		case len(part.Resources) == 0 || len(entries) >= part.Total:
			// Whoever a list leaves out is asked for by their identifier, so an end that comes too early
			// takes nothing from anybody.
			return entries, nil
		}
	}
}

// entry returns what an account says about a person.
func (l *Listing) entry(found account) reconcile.Entry {
	made := reconcile.Entry{Subject: found.ID, Active: found.Active, Names: directory.Names{
		User:    found.User,
		Display: cmp.Or(found.Display, found.Name.Formatted, strings.TrimSpace(found.Name.Given+" "+found.Name.Family)),
	}}
	if l.settings.SubjectAttribute == externalID {
		made.Subject = found.ExternalID
	}
	for index, email := range found.Emails {
		if index == 0 || email.Primary {
			made.Names.Email = email.Value
		}
	}
	for _, group := range found.Groups {
		made.Groups = append(made.Groups, group.Value)
	}
	return made
}

// HasPerson implements reconcile.IDM.
func (l *Listing) HasPerson(ctx context.Context, subject string) (bool, error) {
	if l.settings.SubjectAttribute != externalID {
		return l.has(ctx, "/Users/", subject)
	}
	quoted, err := jsontext.AppendQuote(nil, subject)
	if err != nil {
		return false, err
	}
	found, err := l.list(ctx, url.Values{
		"filter": {externalID + " eq " + string(quoted)}, "attributes": {externalID}, "count": {"1"},
	})
	return len(found.Resources) > 0, err
}

// HasGroup implements reconcile.IDM.
func (l *Listing) HasGroup(ctx context.Context, group string) (bool, error) {
	found, err := l.has(ctx, "/Groups/", group)
	if err != nil {
		return false, fmt.Errorf("group %q: %w", group, err)
	}
	return found, nil
}

// has reports whether the directory has something with an identifier. Only a clear answer is a no.
func (l *Listing) has(ctx context.Context, kind, id string) (bool, error) {
	status, _, err := l.read(ctx, kind+url.PathEscape(id))
	switch {
	case err != nil:
		return false, err
	case status == http.StatusOK:
		return true, nil
	case status == http.StatusNotFound:
		return false, nil
	}
	return false, fmt.Errorf("it answers with status %d", status)
}

// list returns the accounts that a query finds.
func (l *Listing) list(ctx context.Context, query url.Values) (found page, err error) {
	status, text, err := l.read(ctx, "/Users?"+query.Encode())
	switch {
	case err != nil:
		return page{}, err
	case status != http.StatusOK:
		return page{}, fmt.Errorf("it answers with status %d", status)
	}
	// The names of attributes are the same in any case (RFC 7643, 2.1).
	err = json.Unmarshal(text, &found, json.MatchCaseInsensitiveNames(true))
	return found, err
}

// read asks the directory for what is at a place below its address.
func (l *Listing) read(ctx context.Context, place string) (int, []byte, error) {
	if err := l.allow(ctx); err != nil {
		return 0, nil, fmt.Errorf("token for its directory: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, l.settings.Address+place, nil)
	if err != nil {
		return 0, nil, err
	}
	request.Header.Set("Accept", "application/scim+json, application/json")
	request.Header.Set("Authorization", "Bearer "+l.token)
	status, text, err := send(l.http, request, maxPage)
	if status == http.StatusUnauthorized {
		l.token = "" // The next comparison gets a new one.
	}
	return status, text, err
}

// allow gets a token with which K02 may read the directory (client credentials, RFC 6749, 4.4), unless
// there is one that is good for a while.
func (l *Listing) allow(ctx context.Context) error {
	if l.token != "" && time.Until(l.ends) > skew {
		return nil
	}
	from, err := l.connection.fetch(ctx)
	if err != nil {
		return err
	}
	form := url.Values{"grant_type": {"client_credentials"}}
	if len(l.settings.Scopes) > 0 {
		form.Set("scope", strings.Join(l.settings.Scopes, " "))
	}
	status, text, err := l.connection.exchange(ctx, from, form)
	if err != nil {
		return err
	}
	var read struct {
		Token string `json:"access_token"`
		Type  string `json:"token_type"`
		Life  int    `json:"expires_in"`
		Error string `json:"error"`
	}
	err = json.Unmarshal(text, &read)
	switch {
	case status != http.StatusOK:
		return fmt.Errorf("it gives none, status %d, error %.80q", status, read.Error)
	case err != nil:
		return err
	case read.Token == "" || !strings.EqualFold(read.Type, "Bearer"):
		return errors.New("it gives none that K02 can use")
	}
	l.token, l.ends = read.Token, time.Now().Add(time.Duration(read.Life)*time.Second)
	return nil
}
