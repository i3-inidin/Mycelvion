// Tests of what K03 remembers of the registry, in simulated time.

package facts

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

// model is a model that the area sales wants to use.
var model = Registered{Kind: "model", Subject: "large-3", Area: "sales"}

// registry is a stand-in for K04 that says how long its answers may be used.
type registry struct {
	life  time.Duration
	asked map[Registered]int
}

// check is a Registry. It admits everything, for as many data classes as it was asked.
func (r *registry) check(_ context.Context, about Registered) (Admission, time.Duration, error) {
	r.asked[about]++
	classes := []string{"public", "internal", "confidential"}
	return Admission{Admitted: true, DataClasses: classes[:r.asked[about]]}, r.life, nil
}

// admissions returns a memory above a new registry, and the registry.
func admissions(life time.Duration) (*Admissions, *registry) {
	k04 := &registry{life: life, asked: map[Registered]int{}}
	return NewAdmissions(k04.check), k04
}

// ask asks for an admission.
func ask(t *testing.T, known *Admissions, about Registered) Admission {
	t.Helper()
	found, err := known.Of(t.Context(), about)
	if err != nil {
		t.Fatal(err)
	}
	return found[about]
}

func TestAdmissionIsUsedAsLongAsTheRegistrySays(t *testing.T) {
	for name, test := range map[string]struct {
		life, last time.Duration
	}{
		"what K04 says":        {30 * time.Second, 29 * time.Second},
		"never above a minute": {time.Hour, 59 * time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				known, k04 := admissions(test.life)
				ask(t, known, model)
				time.Sleep(test.last)
				if ask(t, known, model); k04.asked[model] != 1 {
					t.Errorf("K04 was asked %d times within %s", k04.asked[model], test.last)
				}
				time.Sleep(time.Second)
				if ask(t, known, model); k04.asked[model] != 2 {
					t.Errorf("the answer is still used after %s", test.last+time.Second)
				}
			})
		})
	}
}

func TestAdmissionWithoutALifeIsUsedOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		known, k04 := admissions(0)
		for range 2 {
			if !ask(t, known, model).Admitted {
				t.Error("the answer is not used at all")
			}
		}
		if k04.asked[model] != 2 {
			t.Errorf("K04 was asked %d times", k04.asked[model])
		}
	})
}

func TestChangedAdmissionIsAskedAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		known, k04 := admissions(time.Minute)
		elsewhere, tool := model, model
		elsewhere.Area, tool.Kind = "finance", "tool"
		for _, each := range []Registered{model, elsewhere, tool} {
			ask(t, known, each)
		}
		known.Forget(model)
		for _, each := range []Registered{model, elsewhere, tool} {
			ask(t, known, each)
		}
		if k04.asked[model] != 2 || k04.asked[elsewhere] != 1 || k04.asked[tool] != 1 {
			t.Errorf("K04 was asked %v", k04.asked)
		}
		known.ForgetAll()
		if ask(t, known, elsewhere); k04.asked[elsewhere] != 2 {
			t.Error("not everything was forgotten")
		}
	})
}

func TestAdmissionCoversOnlyItsClasses(t *testing.T) {
	admitted := Admission{Admitted: true, DataClasses: []string{"public", "internal"}}
	suspended := Admission{DataClasses: admitted.DataClasses}
	for name, test := range map[string]struct {
		admission Admission
		class     string
		covers    bool
	}{
		"admitted class":            {admitted, "internal", true},
		"other class":               {admitted, "confidential", false},
		"no class":                  {admitted, "", false},
		"not admitted any more":     {suspended, "internal", false},
		"unknown to K04":            {Admission{}, "public", false},
		"admitted for no class yet": {Admission{Admitted: true}, "public", false},
	} {
		if test.admission.Covers(test.class) != test.covers {
			t.Errorf("%s: covers %t", name, !test.covers)
		}
	}
}
