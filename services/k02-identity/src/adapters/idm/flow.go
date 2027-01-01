// The way of a person through the IDM: the address they are sent to, and the code they bring back
// (OpenID Connect Core 1.0, 3.1, with PKCE).

package idm

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/signin"
)

const (
	assertionType = "urn:ietf:params:oauth:client-assertion-type:jwt-bearer"
	// assertionLife is how long a statement is good with which K02 proves itself.
	assertionLife = time.Minute
)

// Begin implements signin.IDM.
func (c *Connection) Begin(attempt signin.Attempt) (string, error) {
	from, err := c.current()
	if err != nil {
		return "", err
	}
	address, err := url.Parse(from.Authorization)
	if err != nil {
		return "", err
	}
	challenge := sha256.Sum256([]byte(attempt.Verifier))
	query := address.Query()
	for name, value := range map[string]string{
		"response_type":         "code",
		"client_id":             c.settings.ClientID,
		"redirect_uri":          c.settings.Redirect,
		"scope":                 strings.Join(append([]string{"openid"}, c.settings.Scopes...), " "),
		"state":                 attempt.State,
		"nonce":                 attempt.Nonce,
		"code_challenge":        base64.RawURLEncoding.EncodeToString(challenge[:]),
		"code_challenge_method": "S256",
	} {
		query.Set(name, value)
	}
	if attempt.Again {
		query.Set("prompt", "login")
	}
	if attempt.MaxAge > 0 {
		query.Set("max_age", strconv.Itoa(int(attempt.MaxAge.Seconds())))
	}
	address.RawQuery = query.Encode()
	return address.String(), nil
}

// Complete implements signin.IDM.
func (c *Connection) Complete(
	ctx context.Context, attempt signin.Attempt, answer signin.Answer,
) (*signin.Statement, error) {
	from, err := c.current()
	if err != nil {
		return nil, err
	}
	if answer.Issuer != c.settings.Issuer && (answer.Issuer != "" || from.NamesItself) {
		return nil, signin.Refuse(signin.OtherIDM, fmt.Errorf("the answer is from %.255q", answer.Issuer))
	}
	if answer.Error != "" || answer.Code == "" {
		return nil, signin.Refuse(signin.ByIDM, fmt.Errorf("the IDM gives no code, error %.80q", answer.Error))
	}
	text, err := c.redeem(ctx, from, attempt.Verifier, answer.Code)
	if err != nil {
		return nil, err
	}
	payload, algorithm, err := c.open(ctx, from, text)
	if err != nil {
		return nil, err
	}
	made, err := c.statement(payload, attempt)
	if err != nil {
		return nil, err
	}
	made.Assertion = wire.SHA256([]byte(text))
	c.log.InfoContext(ctx, "signature of the IDM accepted", "algorithm", algorithm)
	return made, nil
}

// redeem exchanges a code for the id_token of the person. The IDM's other tokens are dropped: K02
// needs none (K02 LLD 5.6 will).
func (c *Connection) redeem(ctx context.Context, from *provider, verifier, code string) (string, error) {
	status, text, err := c.exchange(ctx, from, url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {c.settings.Redirect},
		"code_verifier": {verifier},
	})
	if err != nil {
		return "", fmt.Errorf("redeem a code: %w", err)
	}
	var read struct {
		Token string `json:"id_token"`
		Error string `json:"error"`
	}
	err = json.Unmarshal(text, &read)
	switch {
	case status == http.StatusOK && err == nil && read.Token != "":
		return read.Token, nil
	case status == http.StatusOK && err == nil:
		return "", bad("the IDM gives none")
	case status == http.StatusOK:
		return "", bad("%w", err)
	case read.Error == "invalid_grant":
		return "", signin.Refuse(signin.ByIDM, errors.New("the IDM does not take the code"))
	case read.Error == "invalid_client" || read.Error == "unauthorized_client":
		return "", fmt.Errorf("%w: status %d, error %s", signin.ErrNotAccepted, status, read.Error)
	}
	// Anything else is not about the person either.
	return "", fmt.Errorf("%w: it does not redeem a code, status %d, error %.80q", signin.ErrNoIDM, status, read.Error)
}

// exchange asks the IDM for a token. K02 proves itself with a statement that it signs.
func (c *Connection) exchange(ctx context.Context, from *provider, form url.Values) (int, []byte, error) {
	proof, err := c.assertion(ctx)
	if err != nil {
		return 0, nil, err
	}
	form.Set("client_id", c.settings.ClientID)
	form.Set("client_assertion_type", assertionType)
	form.Set("client_assertion", proof)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, from.Token, strings.NewReader(form.Encode()))
	if err != nil {
		return 0, nil, err
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	status, text, err := c.ask(request)
	if err != nil {
		return 0, nil, fmt.Errorf("%w: %w", signin.ErrNoIDM, err)
	}
	return status, text, nil
}

// assertion returns a statement by which the IDM recognises K02 (RFC 7523). It is good for one use,
// and only at this IDM.
func (c *Connection) assertion(ctx context.Context) (string, error) {
	now := time.Now()
	payload, err := json.Marshal(map[string]any{
		"iss": c.settings.ClientID, "sub": c.settings.ClientID, "aud": c.settings.Issuer,
		"iat": now.Unix(), "exp": now.Add(assertionLife).Unix(), "jti": wire.NewID(),
	})
	if err != nil {
		return "", err
	}
	text, err := jose.SignCompact(ctx, c.signer, jose.Header{Type: "JWT"}, payload)
	if err != nil {
		return "", fmt.Errorf("prove K02 at the IDM: %w", err)
	}
	return text, nil
}
