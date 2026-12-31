// Which answers the check of a question accepts, and which not.

package checks

import (
	"encoding/json/v2"
	"testing"
)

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
