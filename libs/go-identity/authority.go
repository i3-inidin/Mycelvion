// Client of K22: enrolment, renewal, revocation, bundle and lists (contract k22.certificates.v1).

package identity

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Profile is the only certificate profile of Mycelvion components (K22 LLD 3).
const Profile = "mycelvion-component"

// authorityComponent is the workload name of K22 itself.
const authorityComponent = "k22"

// maxAnswer bounds an answer of K22; the largest is a revocation list.
const maxAnswer = 4 << 20

// ErrAuthority is wrapped by every refusal of K22.
var ErrAuthority = errors.New("certificate authority refused")

// Issued is a certificate as K22 returns it.
type Issued struct {
	Issuer         string    `json:"issuer"`
	Serial         string    `json:"serial"`
	Certificate    string    `json:"certificate"`
	Chain          []string  `json:"chain"`
	Profile        string    `json:"profile"`
	ProfileVersion int       `json:"profile_version"`
	NotBefore      time.Time `json:"not_before"`
	NotAfter       time.Time `json:"not_after"`
}

// enrolment is the body of enrolWithCredential.
type enrolment struct {
	Credential string `json:"credential"`
	Request    string `json:"csr"`
	Profile    string `json:"profile"`
}

// renewal is the body of issueCertificate.
type renewal struct {
	Profile string `json:"profile"`
	Request string `json:"csr"`
}

// authority calls K22 for one installation.
type authority struct {
	// prefix is the address of the installation's part of the K22 API, ending with a slash.
	prefix string
	client *http.Client
}

// newAuthority prepares calls with given TLS settings.
func newAuthority(address, installation string, settings *tls.Config) (*authority, error) {
	base, err := url.Parse(address)
	if err != nil || base.Scheme != "https" || base.Host == "" {
		return nil, fmt.Errorf("address of K22 %.200q must be an https URL", address)
	}
	return &authority{
		prefix: strings.TrimSuffix(base.String(), "/") + "/v1/tenants/" + url.PathEscape(installation) + "/",
		client: &http.Client{
			Timeout: 30 * time.Second,
			Transport: &http.Transport{
				TLSClientConfig:     settings,
				ForceAttemptHTTP2:   true,
				TLSHandshakeTimeout: 10 * time.Second,
			},
		},
	}, nil
}

// Bundle implements Source.
func (a *authority) Bundle(ctx context.Context) (SignedBundle, error) {
	var bundle SignedBundle
	err := a.call(ctx, http.MethodGet, "bundles/"+PostQuantum, nil, &bundle)
	return bundle, err
}

// RevocationList implements Source.
func (a *authority) RevocationList(ctx context.Context, id string, partition int) ([]byte, error) {
	var answer struct {
		CRL string `json:"crl"`
	}
	path := fmt.Sprintf("authorities/%s/lists/%d", url.PathEscape(id), partition)
	if err := a.call(ctx, http.MethodGet, path, nil, &answer); err != nil {
		return nil, err
	}
	block, _ := pem.Decode([]byte(answer.CRL))
	if block == nil {
		return nil, fmt.Errorf("revocation list is not PEM: %w", ErrAuthority)
	}
	return block.Bytes, nil
}

// enrol asks for the first certificate with a single-use credential.
func (a *authority) enrol(ctx context.Context, credential, request string) (Issued, error) {
	var issued Issued
	body := enrolment{Credential: credential, Request: request, Profile: Profile}
	err := a.call(ctx, http.MethodPost, "credential-enrolments", body, &issued)
	return issued, err
}

// renew asks for the next certificate with the current one.
func (a *authority) renew(ctx context.Context, request string) (Issued, error) {
	var issued Issued
	err := a.call(ctx, http.MethodPost, "certificates", renewal{Profile, request}, &issued)
	return issued, err
}

// call sends one request and decodes the answer.
func (a *authority) call(ctx context.Context, method, path string, body, answer any) error {
	var content io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode request to K22: %w", err)
		}
		content = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, a.prefix+path, content)
	if err != nil {
		return fmt.Errorf("prepare request to K22: %w", err)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := a.client.Do(request)
	if err != nil {
		return fmt.Errorf("reach K22: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	limited := io.LimitReader(response.Body, maxAnswer)
	if response.StatusCode >= http.StatusMultipleChoices {
		var refusal struct {
			Code string `json:"code"`
		}
		if err := json.UnmarshalRead(limited, &refusal); err != nil {
			return fmt.Errorf("%w with status %d and an unreadable reason", ErrAuthority, response.StatusCode)
		}
		return fmt.Errorf("%w: %.80s (status %d)", ErrAuthority, refusal.Code, response.StatusCode)
	}
	if !strings.HasPrefix(response.Header.Get("Content-Type"), "application/json") {
		return fmt.Errorf("answer of K22 is not JSON: %w", ErrAuthority)
	}
	if err := json.UnmarshalRead(limited, answer); err != nil {
		return fmt.Errorf("read answer of K22: %w", err)
	}
	return nil
}
