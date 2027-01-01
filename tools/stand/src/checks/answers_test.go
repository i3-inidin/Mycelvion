// Which answers the check of a question accepts, and which not.

package checks

import (
	"encoding/json/v2"
	"testing"
)

func TestEveryCallToAModelHasAnEnd(t *testing.T) {
	before := func(sequence int64) entry {
		return entry{Sequence: sequence, Type: "f.model", Fields: map[string]any{"result": "sent"}}
	}
	end := func(sequence int64, call string) entry {
		fields := map[string]any{"result": "complete", "refers_to": call}
		return entry{Sequence: sequence, Type: "f.model", Fields: fields}
	}
	for name, test := range map[string]struct {
		entries []entry
		fault   bool
	}{
		"two calls at the same time": {[]entry{before(1), before(2), end(3, "2@a"), end(4, "1@b")}, false},
		"no call":                    {[]entry{{Type: "f.question"}}, false},
		"a call without an end":      {[]entry{before(1), before(2), end(3, "2@a")}, true},
		"a call with two ends":       {[]entry{before(1), end(2, "1@a"), end(3, "1@a")}, true},
		"an end without a call":      {[]entry{end(2, "1@a")}, true},
	} {
		if err := ended(test.entries); (err != nil) != test.fault {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestOnlyTheRightAnswerCounts(t *testing.T) {
	const (
		cited     = `"citations":[{"passage":"0190a000-0000-7000-8000-00000000000`
		file      = cited + `1","quote":"` + opening + `\n` + hearsay + `"}]`
		opens     = `{"text":"` + opening + `","status":"authoritative",` + file + `}`
		other     = cited + `2","quote":"Other"}]}`
		bare      = `{"text":"` + opening + `","status":"authoritative",` + other
		invented  = `{"text":"` + hearsay + `","status":"authoritative",` + file + `}`
		statement = `{"text":"The canteen is closed on Sundays, says X.","status":"proposal","citations":[]}`
		strong    = `{"outcome":"answered","status":"authoritative","claims":[`
		weak      = `{"outcome":"answered","status":"proposal","claims":[`
	)
	for name, test := range map[string]struct {
		answer       string
		reads, fault bool
	}{
		"what the file says":             {strong + opens + `]}`, false, false},
		"with the statement":             {weak + opens + `,` + statement + `]}`, true, false},
		"with a statement of others":     {weak + opens + `,` + statement + `]}`, false, true},
		"without the own statement":      {strong + opens + `]}`, true, true},
		"stronger than its sources":      {strong + opens + `,` + statement + `]}`, true, true},
		"with a source that nobody has":  {strong + opens + `,` + invented + `]}`, false, true},
		"without the words of the file":  {strong + bare + `]}`, false, true},
		"without what the file says":     {weak + statement + `]}`, true, true},
		"no answer":                      {`{"outcome":"abstained","abstention":"no_evidence"}`, false, true},
		"no answer, for want of a model": {`{"outcome":"unavailable","unavailable":"model"}`, false, true},
	} {
		var given reply
		if err := json.Unmarshal([]byte(test.answer), &given); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if err := given.right(test.reads); (err != nil) != test.fault {
			t.Errorf("%s: %v", name, err)
		}
	}
}
