// Somebody at the outer door of K01: their browser, and the requests of the application in it.

package checks

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/outside"
)

const (
	// proofHeader carries the proof that a request comes from the application (contract k01.web.v1).
	proofHeader = "Mycelvion-CSRF"
	// maxAnswer bounds what the check reads of one answer.
	maxAnswer = 4 << 20
)

// visitor is a person with a browser in which the application is open.
type visitor struct {
	browser   *outside.Browser
	contracts func(name string) *contract.Contract
	// page is the page of the application as it was opened first.
	page string
	// proof shows K01 that a request comes from the application; it is empty before the sign-in.
	proof string
}

// wish is one request of the application.
type wish struct {
	contract, operation string
	path                map[string]string
	body                any
}

// gets opens an address of the platform and returns what comes back with the expected status.
func (v *visitor) gets(ctx context.Context, path, accept string, status int) (http.Header, []byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+outside.PlatformHost+path, nil)
	if err != nil {
		return nil, nil, err
	}
	request.Header.Set("Accept", accept)
	response, err := v.browser.Fetch(request)
	if err != nil {
		return nil, nil, err
	}
	content, err := received(response, status)
	return response.Header, content, err
}

// calls sends a request of the application, checks the answer against the contract, and reads it.
func (v *visitor) calls(ctx context.Context, what wish, status int, into any) error {
	response, operation, err := v.sends(ctx, what)
	if err != nil {
		return err
	}
	content, err := received(response, status)
	if err != nil {
		return err
	}
	if err := operation.CheckResponse(status, response.Header.Get("Content-Type"), content); err != nil {
		return err
	}
	if into == nil {
		return nil
	}
	return json.Unmarshal(content, into)
}

// sends sends a request as the script of the application does, with the headers that a browser adds.
func (v *visitor) sends(ctx context.Context, what wish) (*http.Response, *contract.Operation, error) {
	operation, known := v.contracts(what.contract).Operation(what.operation)
	if !known {
		return nil, nil, fmt.Errorf("%s has no operation %s", what.contract, what.operation)
	}
	path, err := operation.URL(what.path, nil)
	if err != nil {
		return nil, nil, err
	}
	var body []byte
	if what.body != nil {
		if body, err = json.Marshal(what.body); err != nil {
			return nil, nil, err
		}
	}
	home := "https://" + outside.PlatformHost
	request, err := http.NewRequestWithContext(ctx, operation.Method, home+path, bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	request.Header.Set("Sec-Fetch-Site", "same-origin")
	if operation.Method != http.MethodGet {
		request.Header.Set("Origin", home)
		request.Header.Set(proofHeader, v.proof)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := v.browser.Fetch(request)
	return response, operation, err
}

// received returns the content of an answer that has the expected status.
func received(response *http.Response, status int) ([]byte, error) {
	defer func() { _ = response.Body.Close() }()
	content, err := io.ReadAll(io.LimitReader(response.Body, maxAnswer))
	if err == nil && response.StatusCode != status {
		err = fmt.Errorf("%s: status %d, not %d:\n%s", response.Request.URL.Path, response.StatusCode, status, content)
	}
	return content, err
}
