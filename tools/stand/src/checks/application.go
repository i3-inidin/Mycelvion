// The web application for a person: their browser gets it from K01, they sign in, ask a question and see
// what comes of it. The browser of the stand runs no script, so the check sends the requests that the
// script would send.

package checks

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-installation"
	"github.com/i3-inidin/Mycelvion/libs/go-service/eventstream"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/containers"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/outside"
)

const (
	webContract = "k01.web.v1"
	peopleAPI   = "k01.api.v1"

	// using bounds how long the whole visit may take.
	using = 2 * time.Minute

	keptForGood   = "immutable"
	keptByNobody  = "no-store"
	forEverything = "*/*"
	forPages      = "text/html," + forEverything + ";q=0.8"
)

// named finds the files that a page is made of, and written what of a page a browser would not run or
// show under a policy without exceptions: a script or a style in the page itself.
var (
	named   = regexp.MustCompile(`\s(?:src|href)="(/[^"]+)"`)
	written = regexp.MustCompile(`<style|\sstyle=|\son[a-z]+=|<script(?:\s[^>]*)?>[^<]`)
)

// Application checks that somebody can use the web application at the outer door of K01.
func Application(ctx context.Context, stand *containers.Stand, units *installation.Installation) error {
	if err := stand.Ready(ctx); err != nil {
		return fmt.Errorf("not every unit can do its work:\n%w", err)
	}
	if err := (callers{stand: stand, units: units}).released(ctx); err != nil {
		return err
	}
	way, wayErr := stand.Way()
	people, peopleErr := stand.People()
	if err := errors.Join(wayErr, peopleErr); err != nil {
		return err
	}
	defer way.CloseIdleConnections()
	browser, err := outside.NewBrowser(way, "")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, using)
	defer cancel()
	who := &visitor{browser: browser, contracts: units.Contract}
	for _, step := range []struct {
		name string
		do   func(context.Context) error
	}{
		{"open the application", who.opens},
		{"open an address where nothing is", who.getsLost},
		{"ask who is signed in before anybody is", who.isNobody},
		{"sign in", func(ctx context.Context) error { return who.signsIn(ctx, "staff-1", people["staff-1"]) }},
		{"ask a question", who.asks},
		{"sign out", who.leaves},
	} {
		if err := step.do(ctx); err != nil {
			return fmt.Errorf("%s: %w", step.name, err)
		}
	}
	return nil
}

// opens gets the page and every file that it names, and checks what a browser is told about them.
func (v *visitor) opens(ctx context.Context) error {
	header, page, err := v.gets(ctx, "/", forPages, http.StatusOK)
	if err != nil {
		return err
	}
	if policy := header.Get("Content-Security-Policy"); !strings.Contains(policy, "default-src 'self'") ||
		strings.Contains(policy, "unsafe-") {
		return fmt.Errorf("the page has the policy %q", policy)
	}
	if kept := header.Get("Cache-Control"); kept != keptByNobody {
		return fmt.Errorf("a browser keeps the page: %q", kept)
	}
	if found := written.Find(page); found != nil {
		return fmt.Errorf("the page has %q, which its own policy forbids", found)
	}
	v.page = string(page)
	var kinds []string
	for _, each := range named.FindAllSubmatch(page, -1) {
		path := string(each[1])
		header, content, err := v.gets(ctx, path, forEverything, http.StatusOK)
		if err != nil {
			return err
		}
		if kept := header.Get("Cache-Control"); len(content) == 0 || !strings.Contains(kept, keptForGood) {
			return fmt.Errorf("%s has %d bytes and %q", path, len(content), kept)
		}
		kind, _, _ := strings.Cut(header.Get("Content-Type"), ";")
		kinds = append(kinds, kind)
		fmt.Printf("%s: %s, %d bytes\n", path, kind, len(content))
	}
	for _, needed := range []string{"text/javascript", "text/css"} {
		if !slices.Contains(kinds, needed) {
			return fmt.Errorf("the page has no file of the type %s", needed)
		}
	}
	return nil
}

// getsLost opens an address that K01 does not have, and one of a file that it does not have any more.
func (v *visitor) getsLost(ctx context.Context) error {
	for _, path := range []string{"/nowhere", "/assets/app-old.js"} {
		header, page, err := v.gets(ctx, path, forPages, http.StatusNotFound)
		if err != nil {
			return err
		}
		if header.Get("Cache-Control") != keptByNobody || !bytes.Contains(page, []byte(`<a href="/">`)) {
			return fmt.Errorf("%s shows no way back, or a browser keeps it:\n%s", path, page)
		}
	}
	return nil
}

// isNobody lets the application ask for its session when there is none.
func (v *visitor) isNobody(ctx context.Context) error {
	var refusal struct {
		Code string `json:"code"`
	}
	err := v.calls(ctx, wish{contract: webContract, operation: "getSession"}, http.StatusUnauthorized, &refusal)
	if err == nil && refusal.Code != "k01.forbidden.signed_out" {
		err = fmt.Errorf("the application is told %q", refusal.Code)
	}
	return err
}

// signsIn goes the whole way over the customer's identity provider and back into the application, which
// then learns who is there.
func (v *visitor) signsIn(ctx context.Context, name, password string) error {
	home := "https://" + outside.PlatformHost
	if _, err := v.browser.Open(ctx, home+"/sign-in?return_to=/"); err != nil {
		return err
	}
	if _, err := v.browser.Login(ctx, name, password); err != nil {
		return err
	}
	if v.browser.Page() != v.page {
		return fmt.Errorf("the browser does not get back to the application, but to this page:\n%s", v.browser.Page())
	}
	var session struct {
		Proof string `json:"csrf"`
		Area  string `json:"area"`
	}
	if err := v.calls(ctx, wish{contract: webContract, operation: "getSession"}, http.StatusOK, &session); err != nil {
		return err
	}
	v.proof, v.area = session.Proof, session.Area
	return nil
}

// asks begins a conversation and asks a question in it. Nothing on the stand says anything about it, so an
// answer with claims would be made up: the assistant has to say that it does not answer, and why.
func (v *visitor) asks(ctx context.Context) error {
	var conversation struct {
		ID string `json:"id"`
	}
	begin := wish{contract: peopleAPI, operation: "startConversation", body: map[string]string{"language": "en"}}
	if err := v.calls(ctx, begin, http.StatusCreated, &conversation); err != nil {
		return err
	}
	response, operation, err := v.sends(ctx, wish{
		contract: peopleAPI, operation: "ask", path: map[string]string{"conversation": conversation.ID},
		body: map[string]any{"question": "How many days of leave do I have?", "stream": true},
	})
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()
	if err := operation.CheckStream(response.StatusCode, response.Header.Get("Content-Type")); err != nil {
		text, _ := io.ReadAll(io.LimitReader(response.Body, maxAnswer))
		return fmt.Errorf("status %d, %w: %s", response.StatusCode, err, text)
	}
	return unanswered(operation, response.Body)
}

// unanswered reads the events up to the answer, and checks that it is an honest one without a source.
func unanswered(operation *contract.Operation, stream io.Reader) error {
	events := eventstream.NewReader(stream, nil)
	for {
		event, err := events.Next()
		if err != nil {
			return fmt.Errorf("the stream ends without an answer: %w", err)
		}
		if err := operation.CheckEvent(event.Name, event.Data); err != nil {
			return err
		}
		switch event.Name {
		case "error":
			return fmt.Errorf("the question fails: %s", event.Data)
		case "done":
			var answer struct {
				Outcome    string `json:"outcome"`
				Missing    string `json:"unavailable"`
				Abstention string `json:"abstention"`
			}
			if err := json.Unmarshal(event.Data, &answer); err != nil {
				return err
			}
			if answer.Outcome == "answered" || answer.Missing+answer.Abstention == "" {
				return fmt.Errorf("without any source the assistant says: %s", event.Data)
			}
			fmt.Printf("the assistant gives no answer: %s, %s\n", answer.Outcome, answer.Missing+answer.Abstention)
			return nil
		}
	}
}

// leaves signs the person out, after which nobody is signed in.
func (v *visitor) leaves(ctx context.Context) error {
	err := v.calls(ctx, wish{contract: webContract, operation: "signOut"}, http.StatusNoContent, nil)
	if err != nil {
		return err
	}
	return v.isNobody(ctx)
}
