package definition

import (
	"strings"
	"testing"
)

func TestYAMLSaysTheSameInJSON(t *testing.T) {
	for _, same := range []struct{ yaml, json string }{
		{"a: { b: [1, -2.5, 1e3, true, False] }", `{"a":{"b":[1,-2.5,1000,true,false]}}`},
		{"a: 2026-12-31\nb: '12'\nc: yes", `{"a":"2026-12-31","b":"12","c":"yes"}`},
		{"a: |\n  one\n  two\n", `{"a":"one\ntwo\n"}`},
		{"# only a comment\na: b # and one more", `{"a":"b"}`},
	} {
		read, err := FromYAML([]byte(same.yaml))
		if err != nil {
			t.Errorf("%q: %v", same.yaml, err)
			continue
		}
		if err := read.Canonicalize(); err != nil || string(read) != same.json {
			t.Errorf("%q is %s in JSON, not %s: %v", same.yaml, read, same.json, err)
		}
	}
}

func TestOnlyWhatJSONHasAsWell(t *testing.T) {
	for _, wrong := range []struct{ yaml, place, what string }{
		{"", "text", "is empty"},
		{"# nothing", "text", "is empty"},
		{"a: b\n---\nc: d", "text", "goes on"},
		{"a: b\n\tc: d", "text", "line 2"},
		{"a: &same b\nc: *same", "line 1", "anchors"},
		{"a: &same b\nc: *same", "line 2", "aliases"},
		{"a: !!binary aGVsbG8=", "line 1", "tags"},
		{"a: 1\nb: 2\na: 3", "line 3", "the name a occurs twice"},
		{"a:\n  1: b", "line 2", "a name has to be a text"},
		{"a:\nb: 1", "line 1", "there is no value"},
		{"<<: { a: b }", "line 1", "only texts, numbers and truth values"},
		{"a: 0x1F", "line 1", "as in JSON"},
		{"a: 1_000", "line 1", "as in JSON"},
		{"a: 010", "line 1", "as in JSON"},
		{"a: .inf", "line 1", "as in JSON"},
		{"a: 9007199254740993", "line 1", "too large"},
		{"a: " + strings.Repeat("[", 30) + strings.Repeat("]", 30), "line 1", "too many"},
	} {
		_, err := FromYAML([]byte(wrong.yaml))
		expect(t, err, wrong.place, wrong.what)
	}
}

func TestALongListOfProblemsIsCut(t *testing.T) {
	_, err := FromYAML([]byte("a: [" + strings.Repeat("~, ", 300) + "~]"))
	if err == nil || !strings.HasSuffix(err.Error(), "and 281 more") {
		t.Errorf("the error is %v", err)
	}
}
