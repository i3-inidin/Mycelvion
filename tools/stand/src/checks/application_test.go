package checks

import (
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
)

const askingContract = `{"contract": "k01.test.v1", "version": "0.1.0", "consumers": ["all"], "operations": [
 {"id": "ask", "method": "POST", "path": "/v1/questions", "security": [["session"]], "parameters": [],
  "responses": {"200": {"text/event-stream": "text"}},
  "events": {"status": "object", "done": "object", "error": "object"}}],
 "schemas": {"$schema": "https://json-schema.org/draft/2020-12/schema",
  "$defs": {"object": {"type": "object"}, "text": {"type": "string"}}}}`

func TestWithoutAModelOnlyNoAnswerIsHonest(t *testing.T) {
	operation, _ := contract.MustLoad([]byte(askingContract)).Operation("ask")
	ending := func(answer string) string { return "event: done\ndata: " + answer + "\n\n" }
	const step = "event: status\ndata: {\"step\":\"planning\"}\n\n"
	for _, each := range []struct{ stream, fault string }{
		{step + ending(`{"outcome":"unavailable","unavailable":"model"}`), ""},
		{ending(`{"outcome":"abstained","abstention":"not_allowed_model"}`), ""},
		{step + ending(`{"outcome":"answered"}`), "without any model"},
		{ending(`{"outcome":"unavailable"}`), "without any model"},
		{step + "event: error\ndata: {\"code\":\"k01.halted.halt\"}\n\n", "the question fails"},
		{"event: news\ndata: {}\n\n", "not in the contract"},
		{step, "ends without an answer"},
	} {
		err := unanswered(operation, strings.NewReader(each.stream))
		if (err == nil) != (each.fault == "") || err != nil && !strings.Contains(err.Error(), each.fault) {
			t.Errorf("%q: %v", each.stream, err)
		}
	}
}

func TestWhatThePolicyForbidsIsFound(t *testing.T) {
	const fine = `<link rel="stylesheet" href="/assets/app-A1.css" />` +
		`<script type="module" src="/assets/app-B2.js"></script>`
	if found := written.FindString(fine); found != "" {
		t.Errorf("the page has %q", found)
	}
	if files := named.FindAllStringSubmatch(fine, -1); len(files) != 2 || files[1][1] != "/assets/app-B2.js" {
		t.Errorf("the page is made of %q", files)
	}
	for _, page := range []string{
		`<script>let a;</script>`, `<script type="module">let a;</script>`, `<style>a{}</style>`,
		`<p style="color:red">`, `<a href="/" onclick="go()">`,
	} {
		if !written.MatchString(page) {
			t.Errorf("nobody sees what is wrong with %s", page)
		}
	}
}
