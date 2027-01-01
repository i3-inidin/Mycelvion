// The id_token of an IDM: whether it is genuine, and what it says about the person (OpenID Connect
// Core 1.0, 2 and 3.1.3.7).

package idm

import (
	"context"
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/signin"
)

// claims are the claims of an id_token with a fixed name.
type claims struct {
	Issuer    string         `json:"iss"`
	Audience  jsontext.Value `json:"aud"`
	Party     string         `json:"azp"`
	Nonce     string         `json:"nonce"`
	Expires   int64          `json:"exp"`
	NotBefore int64          `json:"nbf"`
	IssuedAt  int64          `json:"iat"`
	SignedIn  int64          `json:"auth_time"`
	Class     string         `json:"acr"`
	Methods   []string       `json:"amr"`
	Display   string         `json:"name"`
	User      string         `json:"preferred_username"`
	Email     string         `json:"email"`
	// Elsewhere names claims that are too long for the token and can be asked for (section 5.6.2).
	Elsewhere map[string]string `json:"_claim_names"`
}

// open checks form and signature of an id_token and returns its content and its algorithm.
func (c *Connection) open(ctx context.Context, from *provider, text string) ([]byte, string, error) {
	parts := strings.Split(text, ".")
	if len(parts) != 3 {
		return nil, "", bad("it has %d parts", len(parts))
	}
	var header struct {
		Algorithm string   `json:"alg"`
		KeyID     string   `json:"kid"`
		Type      string   `json:"typ"`
		Critical  []string `json:"crit"`
	}
	raw, errHeader := base64.RawURLEncoding.DecodeString(parts[0])
	payload, errPayload := base64.RawURLEncoding.DecodeString(parts[1])
	signature, errSignature := base64.RawURLEncoding.DecodeString(parts[2])
	if err := errors.Join(errHeader, errPayload, errSignature); err != nil {
		return nil, "", bad("%w", err)
	}
	if err := json.Unmarshal(raw, &header); err != nil {
		return nil, "", bad("%w", err)
	}
	if (header.Type != "" && !strings.EqualFold(header.Type, "JWT")) || len(header.Critical) > 0 {
		return nil, "", bad("it is of the type %.40q with the extensions %.80q", header.Type, header.Critical)
	}
	used, err := c.keyFor(ctx, from, header.KeyID)
	if err != nil {
		return nil, "", err
	}
	if header.Algorithm != used.algorithm {
		return nil, "", bad("its algorithm %.20q is not that of the key", header.Algorithm)
	}
	if err := used.verify([]byte(parts[0]+"."+parts[1]), signature); err != nil {
		return nil, "", bad("%w", err)
	}
	return payload, used.algorithm, nil
}

// bad says that an id_token is not one of this IDM for this attempt, and why.
func bad(format string, arguments ...any) error {
	return signin.Refuse(signin.BadToken, fmt.Errorf(format, arguments...))
}

// keyFor returns the key with which an id_token is signed. When K02 does not know it, the IDM may
// have a new one since the last reading, so K02 reads its keys again.
func (c *Connection) keyFor(ctx context.Context, from *provider, id string) (key, error) {
	if used, known := from.keys[id]; known {
		return used, nil
	}
	from, err := c.refresh(ctx)
	if err != nil {
		return key{}, fmt.Errorf("%w: %w", signin.ErrNoIDM, err)
	}
	used, known := from.keys[id]
	if !known {
		return key{}, bad("the IDM has no key %.80q", id)
	}
	return used, nil
}

// statement returns what a genuine id_token says about the person, when it is for this attempt.
func (c *Connection) statement(payload []byte, attempt signin.Attempt) (*signin.Statement, error) {
	var said claims
	if err := json.Unmarshal(payload, &said); err != nil {
		return nil, bad("%w", err)
	}
	now := time.Now()
	if err := c.check(said, attempt.Nonce, now); err != nil {
		return nil, bad("%w", err)
	}
	signedIn := time.Unix(said.SignedIn, 0)
	if err := checkTime(said.SignedIn, now.Sub(signedIn), attempt.MaxAge); err != nil {
		return nil, err
	}
	subject, groups, err := c.person(payload, said.Elsewhere)
	if err != nil {
		return nil, err
	}
	return &signin.Statement{
		Subject:  directory.Subject{Issuer: c.settings.Issuer, ID: subject},
		Names:    directory.Names{Display: said.Display, User: said.User, Email: said.Email},
		Groups:   groups,
		SignedIn: signedIn, Class: said.Class, Methods: said.Methods,
	}, nil
}

// check returns why an id_token is not one of this IDM for K02 and for this attempt.
func (c *Connection) check(said claims, nonce string, now time.Time) error {
	switch {
	case said.Issuer != c.settings.Issuer:
		return fmt.Errorf("its issuer is %.255q", said.Issuer)
	case !onlyFor(said.Audience, c.settings.ClientID) || (said.Party != "" && said.Party != c.settings.ClientID):
		return errors.New("it is not made out to K02 alone")
	case nonce == "" || said.Nonce != nonce:
		return errors.New("it belongs to another attempt")
	case !now.Before(time.Unix(said.Expires, 0).Add(skew)):
		return errors.New("it has expired")
	case now.Add(skew).Before(time.Unix(max(said.IssuedAt, said.NotBefore), 0)):
		return errors.New("it lies in the future")
	}
	return nil
}

// checkTime returns why K02 cannot rely on the time at which a person signed in at the IDM. Cut-offs
// and everything that needs a fresh sign-in build on it, so an IDM that does not tell it is refused. Signing
// in again helps only when the time is too long ago; otherwise the connection is at fault.
func checkTime(authTime int64, age, maxAge time.Duration) error {
	switch {
	case authTime <= 0:
		return signin.Refuse(signin.BadTime, errors.New("the IDM does not say when the person signed in"))
	case age < -skew:
		return signin.Refuse(signin.BadTime, errors.New("the sign-in lies in the future"))
	case maxAge > 0 && age > maxAge+skew:
		return signin.Refuse(signin.SignInTime, fmt.Errorf("the sign-in is older than %s", maxAge))
	}
	return nil
}

// onlyFor reports whether an audience, one name or a list, is exactly one client.
func onlyFor(audience jsontext.Value, client string) bool {
	var one string
	if json.Unmarshal(audience, &one) == nil {
		return one == client
	}
	var several []string
	return json.Unmarshal(audience, &several) == nil && len(several) == 1 && several[0] == client
}

// person returns the immutable identifier and the groups of a person from the claims that the
// configuration names. Without the groups K02 would take somebody for less, or for somebody else's
// colleague, so an IDM that only says where to find them is refused.
func (c *Connection) person(payload []byte, elsewhere map[string]string) (string, []string, error) {
	var all map[string]jsontext.Value
	if err := json.Unmarshal(payload, &all); err != nil {
		return "", nil, bad("%w", err)
	}
	var subject string
	name := c.settings.SubjectClaim
	if json.Unmarshal(all[name], &subject) != nil || subject == "" {
		return "", nil, signin.Refuse(signin.NoSubject, fmt.Errorf("the claim %q names nobody", name))
	}
	name = c.settings.GroupsClaim
	if _, missing := elsewhere[name]; missing {
		return "", nil, signin.Refuse(signin.BadGroups, errors.New("there are more than the IDM puts into a token"))
	}
	var groups []string
	if listed, given := all[name]; given && json.Unmarshal(listed, &groups) != nil {
		return "", nil, signin.Refuse(signin.BadGroups, fmt.Errorf("the claim %q is no list of names", name))
	}
	return subject, groups, nil
}
