// Tests of the common contract types: accepted forms, refused forms and canonical JSON.

package wire

import (
	"encoding/json/v2"
	"errors"
	"testing"
	"time"
)

func TestIDCarriesItsCreationTime(t *testing.T) {
	before := time.Now().Add(-time.Second)
	id := NewID()
	if _, err := ParseID(string(id)); err != nil {
		t.Fatalf("new identifier is refused: %v", err)
	}
	if created := id.Time(); created.Before(before) || created.After(time.Now().Add(time.Second)) {
		t.Errorf("creation time %v is not now", created)
	}
}

func TestParseIDRefusesOtherForms(t *testing.T) {
	for _, text := range []string{
		"",
		"0193c1a2-0000-4000-8000-000000000000",
		"0193C1A2-0000-7000-8000-000000000000",
		"0193c1a2000070008000000000000000",
		"0193c1a2-0000-7000-c000-000000000000",
	} {
		if _, err := ParseID(text); !errors.Is(err, ErrMalformed) {
			t.Errorf("ParseID(%q) = %v, want ErrMalformed", text, err)
		}
	}
}

func TestTimestampKeepsMillisecondsInUTC(t *testing.T) {
	parsed, err := ParseTimestamp("2026-12-14T16:01:02.345Z")
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(struct {
		Time Timestamp `json:"time"`
	}{parsed})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"time":"2026-12-14T16:01:02.345Z"}`; string(encoded) != want {
		t.Errorf("encoded %s, want %s", encoded, want)
	}
	if _, err := ParseTimestamp("2026-12-14T17:01:02.345+01:00"); !errors.Is(err, ErrMalformed) {
		t.Errorf("an offset other than UTC is accepted: %v", err)
	}
}

func TestDecodingChecksEveryType(t *testing.T) {
	type record struct {
		ID        ID        `json:"id"`
		Area      Area      `json:"area"`
		Key       KeyRef    `json:"key"`
		Hash      Hash      `json:"hash"`
		Principal Pseudonym `json:"principal"`
	}
	valid := `{"id":"0193c1a2-0000-7000-8000-000000000000","area":"sales",` +
		`"key":"k13.checkpoint/main@3","hash":"sha256:` + sixtyFour + `",` +
		`"principal":"p-0123456789abcdefghijklmnop"}`
	var decoded record
	if err := json.Unmarshal([]byte(valid), &decoded); err != nil {
		t.Fatalf("valid record refused: %v", err)
	}
	if !decoded.Principal.IsPerson() || decoded.Principal.IsAgent() {
		t.Error("the principal is a person")
	}
	for _, broken := range []string{
		`{"id":"x"}`, `{"area":"Sales"}`, `{"key":"k13.checkpoint"}`,
		`{"hash":"sha256:abc"}`, `{"hash":"md5:` + sixtyFour + `"}`, `{"principal":"jane"}`,
	} {
		if err := json.Unmarshal([]byte(broken), &decoded); !errors.Is(err, ErrMalformed) {
			t.Errorf("%s = %v, want ErrMalformed", broken, err)
		}
	}
}

const sixtyFour = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestEvidenceRefFormRoundTrip(t *testing.T) {
	ref := EvidenceRef{Sequence: 42, Hash: "sha256:" + sixtyFour}
	parsed, err := ParseEvidenceRef(ref.Form())
	if err != nil || parsed != ref {
		t.Fatalf("round trip gave %v, %v", parsed, err)
	}
	for _, text := range []string{"", "42", "042@" + string(ref.Hash), "-1@" + string(ref.Hash), "1@x"} {
		if _, err := ParseEvidenceRef(text); !errors.Is(err, ErrMalformed) {
			t.Errorf("ParseEvidenceRef(%q) = %v, want ErrMalformed", text, err)
		}
	}
}

func TestCanonicalJSONFollowsRFC8785(t *testing.T) {
	// Member order by UTF-16 code units, shortest numbers, minimal escapes (RFC 8785, 3.2).
	in := `{"b": 1.0, "a": [1e3, 0.1, "\u00e9\u000a"], "\u20ac": null, "1": true}`
	want := `{"1":true,"a":[1000,0.1,"é\n"],"b":1,"€":null}`
	got, err := CanonicalJSON([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestCanonicalJSONRefusesAmbiguousInput(t *testing.T) {
	for name, text := range map[string]string{
		"duplicate name": `{"a":1,"a":2}`,
		"lone surrogate": `{"a":"\ud800"}`,
		"invalid UTF-8":  "{\"a\":\"\xff\"}",
		"trailing data":  `{} {}`,
		"not JSON":       `{a:1}`,
	} {
		if got, err := CanonicalJSON([]byte(text)); err == nil {
			t.Errorf("%s: accepted as %s", name, got)
		}
	}
}

func TestCanonicalDoesNotChangeItsInput(t *testing.T) {
	in := []byte(`{"b":1,"a":2}`)
	if _, err := CanonicalJSON(in); err != nil {
		t.Fatal(err)
	}
	if string(in) != `{"b":1,"a":2}` {
		t.Errorf("input was changed to %s", in)
	}
}

func TestDurationHasOneForm(t *testing.T) {
	for text, want := range map[string]struct {
		length time.Duration
		form   string
	}{
		"PT15M": {15 * time.Minute, "PT15M"}, "PT24H": {24 * time.Hour, "P1D"},
		"P7D": {7 * 24 * time.Hour, "P7D"}, "P1W": {7 * 24 * time.Hour, "P7D"},
		"P1DT2H30S": {26*time.Hour + 30*time.Second, "P1DT2H30S"}, "PT0S": {0, "PT0S"},
	} {
		parsed, err := ParseDuration(text)
		if err != nil || time.Duration(parsed) != want.length || parsed.String() != want.form {
			t.Errorf("%s is %v (%s), error %v", text, time.Duration(parsed), parsed, err)
		}
	}
	for _, text := range []string{"", "P", "PT", "P1DT", "P1Y", "P2M", "15m", "PT1.5H", "-PT1H", "PT1H ", "P99999D"} {
		if _, err := ParseDuration(text); !errors.Is(err, ErrMalformed) {
			t.Errorf("ParseDuration(%q) = %v, want ErrMalformed", text, err)
		}
	}
}

func TestDurationInJSON(t *testing.T) {
	var record struct {
		Age Duration `json:"age"`
	}
	if err := json.Unmarshal([]byte(`{"age":"PT4H"}`), &record); err != nil || record.Age != Duration(4*time.Hour) {
		t.Fatalf("%v, %v", record.Age, err)
	}
	if encoded, err := json.Marshal(record); err != nil || string(encoded) != `{"age":"PT4H"}` {
		t.Errorf("%s, %v", encoded, err)
	}
}
