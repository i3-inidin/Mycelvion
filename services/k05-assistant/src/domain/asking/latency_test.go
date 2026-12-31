// Tests of the time that an answer takes (K05 LLD 6). It does not pass by itself in them.

package asking_test

import (
	"maps"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/asking"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/planning"
)

// budget is what the steps of an answer may take, and the target for the whole of it (ADR-0040).
type budget struct {
	planning, retrieval, composition, verification, target time.Duration
}

// drafted returns a draft with some claims, one in each piece.
func drafted(claims int) []string {
	pieces := make([]string, claims)
	for index := range pieces {
		pieces[index] = `{"text": "Everybody does.", "passages": ["p1"]},`
	}
	pieces[0] = `{"insufficient": false, "contradiction": null, "claims": [` + pieces[0]
	pieces[claims-1] = strings.TrimSuffix(pieces[claims-1], ",") + "]}"
	return pieces
}

// An answer takes as long as its plan, one search, its draft and the check of one claim, however many searches and
// claims there are. K12 works beside that. So steps within their budgets leave the reserve of ADR-0040.
func TestAnAnswerTakesNoLongerThanItsSteps(t *testing.T) {
	const claims = 4
	for class, each := range map[planning.Class]budget{
		planning.Simple: {
			600 * time.Millisecond, 1500 * time.Millisecond, 2 * time.Second, 800 * time.Millisecond, 6 * time.Second,
		},
		planning.Complex: {
			800 * time.Millisecond, 3500 * time.Millisecond, 6 * time.Second, 2 * time.Second, 15 * time.Second,
		},
	} {
		synctest.Test(t, func(t *testing.T) {
			stage := wishing(t)
			if class == planning.Complex {
				stage.plan = strings.Replace(stage.plan, `"train rules"`, `"train rules", "flights", "hotels"`, 1)
			}
			stage.draft = drafted(claims)
			stage.takes = map[string]time.Duration{
				"plan": each.planning, "search": each.retrieval, "piece": each.composition / claims,
				"check": each.verification, "recall": each.retrieval, "store": each.composition,
			}
			answer, err := stage.ask(t.Context())
			if err != nil || len(answer.Claims) != claims {
				t.Fatalf("%s: the answer is %+v, %v", class, answer, err)
			}
			_, result := stage.ended()
			steps := map[asking.Step]time.Duration{
				asking.Planning: each.planning, asking.Retrieval: each.retrieval,
				asking.Composition: each.composition, asking.Verification: each.verification,
			}
			if result.QuestionClass != class || !maps.Equal(result.Steps, steps) {
				t.Errorf("%s: a question of the class %s took %v", class, result.QuestionClass, result.Steps)
			}
			first := each.planning + each.retrieval + each.composition/claims + each.verification
			whole := each.planning + each.retrieval + each.composition + each.verification
			if result.FirstClaim != first || result.Duration != whole {
				t.Errorf("%s: %s to the first claim, %s to the end", class, result.FirstClaim, result.Duration)
			}
			if reserve := each.target - result.Duration; reserve*100 < each.target*15 {
				t.Errorf("%s: only %s of %s are left", class, reserve, each.target)
			}
		})
	}
}
