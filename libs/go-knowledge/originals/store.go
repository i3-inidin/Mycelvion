// Package originals keeps the originals of the knowledge layer in an S3-compatible store (K09 LLD 2.1).
// They are sealed before they leave the unit: the store and its administrators see neither content nor
// names.
package originals

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/program"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
)

// timeout bounds one request to the store.
const timeout = 30 * time.Second

// The access to the store that Mycelvion brings along (services/k09-originals). Everyone can read it here:
// it protects nothing, because the companion before the store decides by the certificate who gets in.
const (
	bundledID    = "GK00000000000000000000000000000000"
	bundledProof = "0000000000000000000000000000000000000000000000000000000000000000"
)

// Store is a bucket of an S3-compatible store.
type Store struct {
	program *program.Program
	bucket  string
	signer  signer
}

// Open returns the store that the settings of a unit name. While it cannot be used, the health of the
// unit says why.
func Open(base *unit.Base) *Store {
	made := &Store{program: program.Open(base, "k09-originals")}
	if made.program.Known() {
		made.bucket = "/" + base.Settings.Optional("ORIGINALS_BUCKET", "originals")
		made.signer = signer{
			id:     base.Settings.Optional("ORIGINALS_ACCESS_ID", bundledID),
			region: base.Settings.Optional("ORIGINALS_REGION", "garage"),
			proof:  []byte(bundledProof),
		}
		if made.signer.id != bundledID {
			made.signer.proof = bytes.TrimSpace(base.Settings.File("ORIGINALS_ACCESS_FILE"))
		}
	}
	made.program.Watch(base, func(ctx context.Context) error {
		_, err := made.call(ctx, http.MethodHead, "", nil, http.StatusOK)
		return err
	})
	return made
}

// Put stores sealed content at a place. Without an error the store has it.
func (s *Store) Put(ctx context.Context, place string, sealed []byte) error {
	_, err := s.call(ctx, http.MethodPut, "/"+place, sealed, http.StatusOK)
	return err
}

// Get returns the sealed content at a place.
func (s *Store) Get(ctx context.Context, place string) ([]byte, error) {
	return s.call(ctx, http.MethodGet, "/"+place, nil, http.StatusOK)
}

// Delete removes what lies at a place. Nothing there is no error.
func (s *Store) Delete(ctx context.Context, place string) error {
	_, err := s.call(ctx, http.MethodDelete, "/"+place, nil, http.StatusNoContent, http.StatusNotFound)
	return err
}

// call sends a signed request and returns the content of an expected answer.
func (s *Store) call(ctx context.Context, method, place string, body []byte, expected ...int) ([]byte, error) {
	answer, err := s.program.Call(ctx, program.Request{
		Method: method, Path: s.bucket + place, Body: body, Time: timeout,
		Sign: func(request *http.Request) { s.signer.sign(request, body, time.Now()) },
	})
	if err != nil {
		return nil, err
	}
	if !slices.Contains(expected, answer.Status) {
		return nil, s.program.Failed(ctx, fmt.Errorf("%s ends with %d %s", method, answer.Status, code(answer.Body)))
	}
	return answer.Body, nil
}

// code returns the reason in an error of S3, such as AccessDenied.
func code(content []byte) string {
	var refused struct {
		Code string
	}
	if err := xml.Unmarshal(content, &refused); err != nil {
		return "without a reason"
	}
	return fmt.Sprintf("%.100q", refused.Code)
}
