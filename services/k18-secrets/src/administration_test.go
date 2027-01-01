// Tests of what people see and do through K01 (K18 LLD part 3, 4 and 5).

package main

import (
	"bytes"
	"encoding/json/jsontext"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/domain/secrets"
)

// destruction is the request that destroys versions of a secret, or all of them.
func destruction(secret secrets.Secret, versions ...int) client.Input {
	body := map[string]any{"reason": "somebody has sent it around by mail"}
	if len(versions) > 0 {
		body["versions"] = versions
	}
	return client.Input{Path: pathOf(secret), Body: body}
}

func TestAnAdministratorDestroysAValue(t *testing.T) {
	stage := start(t)
	stage.put(models, "first", nil)
	stage.put(models, "second", nil)
	var left secrets.Meta
	if code := stage.manage(by(administrator), "destroySecretVersions", destruction(models, 2), &left); code != "" {
		t.Fatal(code)
	}
	stage.hear("created 1", "rotated 2", "destroyed 2")
	if value, code := stage.read(holder, models, 0); code != unknown {
		t.Errorf("the holder gets %+v, %s", value, code)
	}
	var found secrets.Meta
	if code := stage.manage(by(administrator), "getSecret", client.Input{Path: pathOf(models)}, &found); code != "" {
		t.Fatal(code)
	}
	gone, before := found.Versions[0], found.Versions[1]
	if gone.State != secrets.Destroyed || gone.DestroyedBy != administrator || gone.CreatedBy != administrator ||
		gone.Reason != because || gone.DestructionReason == "" || before.State != secrets.Overlap {
		t.Errorf("the secret is %+v", found)
	}
	code := stage.manage(by(administrator), "destroySecretVersions", destruction(models, 2, 9), nil)
	if code != unknown {
		t.Errorf("a version that does not exist: %q", code)
	}
	expired := newValue(models, "third", map[string]any{"expires": wire.At(time.Now().Add(-time.Hour))})
	if code := stage.manage(by(administrator), "putSecretVersion", expired, nil); code != "k18.invalid.request" {
		t.Errorf("a value that has expired: %q", code)
	}
}

func TestWhoMayNotManageASecret(t *testing.T) {
	stage := start(t)
	stage.allow(holder, "k13")
	stage.put(models, "first", nil)
	tired := by(administrator)
	tired.AuthTime = time.Now().Add(-10 * time.Minute).Unix()
	attempts := map[string]client.Input{
		"getSecret": {Path: pathOf(models)}, "putSecretVersion": newValue(models, "second", nil),
		"destroySecretVersions": destruction(models),
	}
	for operation, input := range attempts {
		if code := stage.manage(by(employee), operation, input, nil); code != "k18.forbidden.denied" {
			t.Errorf("%s by an employee: %q", operation, code)
		}
		if operation == "getSecret" {
			continue
		}
		if code := stage.manage(tired, operation, input, nil); code != "k18.forbidden.sign_in_age" {
			t.Errorf("%s after an old sign-in: %q", operation, code)
		}
	}
	unread := newValue(secrets.Secret{Owner: "k13", Name: "models"}, "first", nil)
	if code := stage.manage(by(administrator), "putSecretVersion", unread, nil); code != "k18.invalid.request" {
		t.Errorf("a value that nobody can read: %q", code)
	}
	var refusals []secrets.Refusal
	for _, entry := range stage.entries()[1:] {
		refusals = append(refusals, entry.Refusal)
	}
	if !slices.Equal(refusals, []secrets.Refusal{secrets.OldSignIn, secrets.OldSignIn}) {
		t.Errorf("refusals %q", refusals)
	}
	if value, code := stage.read(holder, models, 0); value.Value != "first" {
		t.Errorf("the holder gets %+v, %s", value, code)
	}
}

func TestAListHasWhatThePersonMayManage(t *testing.T) {
	stage := start(t)
	list := func(person wire.Pseudonym, owner string) ([]string, string) {
		var found []secrets.Meta
		input := client.Input{}
		if owner != "" {
			input.Query = url.Values{"owner": {owner}}
		}
		code := stage.manage(by(person), "listSecrets", input, &found)
		names := []string{}
		for _, one := range found {
			names = append(names, one.ID())
		}
		return names, code
	}
	// Nobody learns from a refusal whether there are secrets: it is the same before and after there are any.
	refused := func(when string) {
		t.Helper()
		for _, owner := range []string{"", holder, mail.Owner} {
			if names, code := list(employee, owner); code != "k18.forbidden.denied" {
				t.Errorf("the secrets of %q for an employee, %s: %q, %s", owner, when, names, code)
			}
		}
	}
	refused("without any")
	stage.allow(holder, mail.Owner, "k18-secrets")
	for _, owner := range []string{"", holder} {
		if names, code := list(administrator, owner); code != "" || len(names) != 0 {
			t.Errorf("no secrets of %q: %q, %s", owner, names, code)
		}
	}
	stage.put(models, "first", nil)
	stage.put(mail, "first", nil)
	if names, code := list(administrator, ""); !slices.Equal(names, []string{mail.ID(), models.ID()}) {
		t.Errorf("all secrets: %q, %s", names, code)
	}
	stage.allow(holder)
	if names, code := list(administrator, ""); !slices.Equal(names, []string{models.ID()}) {
		t.Errorf("the secrets of K10: %q, %s", names, code)
	}
	if names, code := list(administrator, mail.Owner); code != "k18.forbidden.denied" {
		t.Errorf("the secrets of another owner: %q, %s", names, code)
	}
	refused("with two")
}

func TestARefusedValueIsKeptNowhere(t *testing.T) {
	value := strings.Repeat("0a", 16)
	stage := start(t)
	before := len(stage.Chain.Entries(""))
	for what, each := range map[string]struct {
		input client.Input
		code  string
	}{
		"the value as the name": {
			newValue(secrets.Secret{Owner: holder, Name: value}, value, nil), "k18.invalid.request",
		},
		"the value in the reason": {
			newValue(models, value, map[string]any{"reason": "the new key is " + value}), "k18.invalid.request",
		},
		"an expiry that is not in UTC": {
			newValue(models, value, map[string]any{"expires": "2099-01-01T00:00:00+01:00"}), "k18.invalid.request",
		},
		"a version that the person has not seen": {
			newValue(models, value, map[string]any{"based_on": 1}), "k18.conflict.changed_meanwhile",
		},
	} {
		if code := stage.manage(by(administrator), "putSecretVersion", each.input, nil); code != each.code {
			t.Errorf("%s: %q", what, code)
		}
	}
	for _, entry := range stage.Chain.Entries("")[before:] {
		t.Errorf("the evidence chain has %s of %s", entry.Fields, entry.Type)
	}
	for _, asked := range stage.Rules.Asked() {
		if strings.Contains(asked.Resource.ID, value) {
			t.Errorf("K03 was asked about %s", asked.Resource.ID)
		}
	}
	code := stage.manage(by(administrator), "getSecret", client.Input{Path: pathOf(models)}, nil)
	if code != unknown {
		t.Errorf("there is a secret: %q", code)
	}
}

func TestOnlyTheHolderSeesAValue(t *testing.T) {
	const value = "for k10 only"
	stage := start(t)
	stage.put(models, value, nil)
	stage.read(holder, models, 0)
	for operation, input := range map[string]client.Input{
		"listSecrets": {}, "getSecret": {Path: pathOf(models)}, "putSecretVersion": newValue(models, value, nil),
		"destroySecretVersions": destruction(models),
	} {
		var answer jsontext.Value
		if code := stage.manage(by(administrator), operation, input, &answer); code != "" {
			t.Errorf("%s: %s", operation, code)
		}
		if len(answer) == 0 || bytes.Contains(answer, []byte(value)) {
			t.Errorf("%s answers %s", operation, answer)
		}
	}
	for _, entry := range stage.Chain.Entries("") {
		if bytes.Contains(entry.Fields, []byte(value)) || bytes.Contains(entry.Fields, []byte(because)) {
			t.Errorf("the evidence chain has %s", entry.Fields)
		}
	}
}

func TestWhatNeedsTheTrustKernel(t *testing.T) {
	const (
		unproven  = "k18.halted.evidence"
		undecided = "k18.halted.provider"
		shut      = "k18.halted.keys"
	)
	stage := start(t)
	stage.put(models, "first", nil)
	// A new start forgets the data keys that the unit has opened.
	stage.run()
	manage := func(operation string, input client.Input) string {
		return stage.manage(by(administrator), operation, input, nil)
	}
	for name, each := range map[string]struct {
		fail            func(reason string)
		list, put, read string
	}{
		"key service":    {stage.Vault.Fail, "", shut, shut},
		"evidence chain": {stage.Chain.Fail, "", unproven, unproven},
		"K03":            {stage.Rules.Fail, undecided, undecided, ""},
	} {
		each.fail("halted.provider")
		if code := manage("listSecrets", client.Input{}); code != each.list {
			t.Errorf("a list without the %s: %q", name, code)
		}
		if code := manage("putSecretVersion", newValue(models, "second", nil)); code != each.put {
			t.Errorf("a new value without the %s: %q", name, code)
		}
		if _, code := stage.read(holder, models, 0); code != each.read {
			t.Errorf("a value without the %s: %q", name, code)
		}
		each.fail("")
		stage.run()
	}
	if value, code := stage.read(holder, models, 0); value.Ref != "secret/k10-adapter/models@1" {
		t.Errorf("the holder gets %+v, %s", value, code)
	}
}
