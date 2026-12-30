// Package api serves the contract k22.certificates.v1 with the errors of Catenarch.
package api

import (
	"context"
	"crypto/x509"
	_ "embed"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-identity/localca"
	"github.com/i3-inidin/Mycelvion/services/k22-standin/src/domain/certificates"
)

const (
	contentType = "application/json"
	// maxBody bounds a request; the largest is a certificate request with an ML-DSA key.
	maxBody = 64 << 10
)

//go:embed generated/k22.certificates.v1.json
var generated []byte

var provided = contract.MustLoad(generated)

// statuses maps the refusals to the status Catenarch gives them.
var statuses = map[certificates.Refusal]int{
	certificates.RequestInvalid:    http.StatusBadRequest,
	certificates.NotAuthenticated:  http.StatusUnauthorized,
	certificates.CredentialInvalid: http.StatusForbidden,
	certificates.AuthorityScope:    http.StatusForbidden,
	certificates.NotFound:          http.StatusNotFound,
	certificates.ProfileMismatch:   http.StatusUnprocessableEntity,
	certificates.KeyReused:         http.StatusUnprocessableEntity,
}

// internalError is the answer to everything the stand-in did not expect.
const internalError certificates.Refusal = "INTERNAL"

// Handler answers the requests of the components of one installation.
type Handler struct {
	installation string
	registry     *certificates.Registry
	log          *slog.Logger
}

// New creates a handler.
func New(installation string, registry *certificates.Registry, log *slog.Logger) *Handler {
	return &Handler{installation: installation, registry: registry, log: log}
}

// AllowsAnonymous is true, because a component without a certificate comes for its first one.
func (h *Handler) AllowsAnonymous() bool { return true }

// Provides returns the contract.
func (h *Handler) Provides() []*contract.Contract { return []*contract.Contract{provided} }

// caller is the component behind a request; the serial is that of its certificate.
type caller struct {
	name   identity.Name
	serial string
}

// ServeHTTP implements http.Handler.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	operation, path, found := provided.Match(r.Method, r.URL.EscapedPath())
	if !found || path["tenant"] != h.installation {
		h.send(w, "unknown", "", h.refuse(certificates.NotFound))
		return
	}
	var from caller
	if name, known := identity.Peer(r.TLS); known {
		from = caller{name: name, serial: r.TLS.PeerCertificates[0].SerialNumber.Text(16)}
	}
	if operation.Callers() == contract.Component && from.serial == "" {
		h.send(w, operation.ID, "", h.refuse(certificates.NotAuthenticated))
		return
	}
	body, err := h.answer(r, operation, path, from)
	if err != nil {
		h.send(w, operation.ID, from.name.Component, h.refuse(err))
		return
	}
	h.send(w, operation.ID, from.name.Component, h.accept(operation, body))
}

// answer checks a request against the contract and runs its operation.
func (h *Handler) answer(
	r *http.Request, operation *contract.Operation, path map[string]string, from caller,
) (any, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil || len(body) > maxBody {
		return nil, certificates.RequestInvalid
	}
	err = operation.CheckParameters(path, r.URL.Query(), r.Header)
	if err == nil {
		_, err = operation.CheckRequest(r.Header.Get("Content-Type"), body)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", certificates.RequestInvalid, err)
	}
	var request struct {
		Credential string `json:"credential"`
		Request    string `json:"csr"`
	}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &request); err != nil {
			return nil, certificates.RequestInvalid
		}
	}
	switch operation.ID {
	case "enrolWithCredential":
		return asAnswer(h.registry.Enrol(request.Credential, request.Request))
	case "issueCertificate":
		return asAnswer(h.registry.Renew(from.name, from.serial, request.Request))
	case "revokeCertificate":
		return asAnswer(h.registry.Revoke(from.name, path["issuer"], path["serial"]))
	case "getBundle":
		return h.bundle(r.Context(), path["hierarchy"])
	case "getRevocationList":
		return h.revocationList(r.Context(), path["id"], path["partition"])
	}
	return nil, fmt.Errorf("operation %s has no implementation", operation.ID)
}

// asAnswer turns the result of the registry into an answer body.
func asAnswer(issued identity.Issued, err error) (any, error) {
	return issued, err
}

// bundle returns the trust bundle of the only hierarchy the stand-in has.
func (h *Handler) bundle(ctx context.Context, hierarchy string) (any, error) {
	if hierarchy != identity.PostQuantum {
		return nil, certificates.NotFound
	}
	return h.registry.Authority().Bundle(ctx)
}

// revocationList returns the newest list in the form of Catenarch.
func (h *Handler) revocationList(ctx context.Context, id, partition string) (any, error) {
	if id != localca.ID || partition != "0" {
		return nil, certificates.NotFound
	}
	der, err := h.registry.Authority().RevocationList(ctx, id, 0)
	if err != nil {
		return nil, err
	}
	list, err := x509.ParseRevocationList(der)
	if err != nil {
		return nil, fmt.Errorf("read own revocation list: %w", err)
	}
	return map[string]any{
		"issuer":      id,
		"partition":   0,
		"number":      list.Number.Int64(),
		"this_update": list.ThisUpdate.UTC().Format(time.RFC3339),
		"next_update": list.NextUpdate.UTC().Format(time.RFC3339),
		"entries":     len(list.RevokedCertificateEntries),
		"crl":         string(pem.EncodeToMemory(&pem.Block{Type: "X509 CRL", Bytes: der})),
	}, nil
}

// reply is an answer ready to send; the failure is for the log.
type reply struct {
	status  int
	body    []byte
	failure error
}

// accept encodes the answer of an operation. An answer that breaks the contract is an error here,
// before a component sees it.
func (h *Handler) accept(operation *contract.Operation, answer any) reply {
	status := http.StatusOK
	if operation.ID == "enrolWithCredential" || operation.ID == "issueCertificate" {
		status = http.StatusCreated
	}
	body, err := json.Marshal(answer)
	if err == nil {
		err = operation.CheckResponse(status, contentType, body)
	}
	if err != nil {
		return h.refuse(err)
	}
	return reply{status: status, body: body}
}

// refuse turns an error into an answer with a code of Catenarch.
func (h *Handler) refuse(failure error) reply {
	var code certificates.Refusal
	status := 0
	if errors.As(failure, &code) {
		status = statuses[code]
	}
	if status == 0 {
		code, status = internalError, http.StatusInternalServerError
	}
	return reply{status: status, body: []byte(`{"code":"` + string(code) + `"}`), failure: failure}
}

// send writes an answer and one log line without content.
func (h *Handler) send(w http.ResponseWriter, operation, component string, answer reply) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(answer.status)
	_, err := w.Write(answer.body) //nolint:gosec // JSON of a fixed form, and never sniffed
	attributes := []any{"operation", operation, "caller", component, "status", answer.status}
	if failure := errors.Join(answer.failure, err); failure != nil {
		h.log.Warn("request refused", append(attributes, "error", failure)...)
		return
	}
	h.log.Info("request answered", attributes...)
}
