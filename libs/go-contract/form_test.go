// Tests of forms that are no contract.

package contract

import "testing"

const note = `{
	"type": "object", "required": ["lines"], "additionalProperties": false,
	"properties": {"lines": {"type": "array", "maxItems": 2, "items": {"type": "string", "maxLength": 5}}}
}`

func TestAFormChecksATextAndItsParts(t *testing.T) {
	form := MustForm(note)
	line := form.MustPart("/properties/lines/items")
	if string(form.Schema()) != note {
		t.Error("a form does not say what its schema is")
	}
	for text, fault := range map[string]string{
		`{"lines": ["one", "two"]}`:  "",
		`{"lines": ["a long one"]}`:  "answer does not match the contract: /lines/0",
		`{"lines": [], "rows": []}`:  "answer does not match the contract: / has unknown fields",
		`{}`:                         "answer does not match the contract: / lacks lines",
		`{"lines": [], "lines": []}`: "answer does not match the contract: is not valid JSON",
		`no JSON at all`:             "answer does not match the contract: is not valid JSON",
	} {
		found := ""
		if err := form.Check("answer", []byte(text)); err != nil {
			found = err.Error()
		}
		if found != fault {
			t.Errorf("%s: %q, not %q", text, found, fault)
		}
	}
	if err := line.Check("line", []byte(`"short"`)); err != nil {
		t.Error(err)
	}
	if err := line.Check("line", []byte(`"longer"`)); err == nil {
		t.Error("a part takes what it must not take")
	}
}

func TestAFormFromElsewhereCanBeBroken(t *testing.T) {
	form, err := ReadForm(note)
	if err != nil {
		t.Fatal(err)
	}
	if err := form.Check("answer", []byte(`{"lines": ["a long one"]}`)); err == nil {
		t.Error("it takes what it must not take")
	}
	if _, err := ReadForm(`{"type": 5}`); err == nil {
		t.Error("nobody notices that it is broken")
	}
}

func TestABrokenFormStopsTheProgram(t *testing.T) {
	for name, build := range map[string]func(){
		"no JSON":      func() { MustForm("{") },
		"no schema":    func() { MustForm(`{"type": 5}`) },
		"no such part": func() { MustForm(note).MustPart("/properties/pages") },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Error("nobody notices")
				}
			}()
			build()
		})
	}
}
