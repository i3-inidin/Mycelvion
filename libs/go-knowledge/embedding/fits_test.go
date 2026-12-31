package embedding

import "testing"

func TestOnlyVectorsThatBelongTogetherAreTaken(t *testing.T) {
	two := [][]float32{{1, 2}, {3, 4}}
	for name, wanted := range map[string]struct {
		answer result
		model  string
		good   bool
	}{
		"as asked for":          {result{"m/1", 2, two}, "m/1", true},
		"chosen by the gateway": {result{"m/1", 2, two}, "", true},
		"another model":         {result{"m/2", 2, two}, "m/1", false},
		"no model":              {result{"", 2, two}, "", false},
		"one is missing":        {result{"m/1", 2, two[:1]}, "m/1", false},
		"another length":        {result{"m/1", 3, two}, "m/1", false},
		"an empty one":          {result{"m/1", 0, [][]float32{{}, {}}}, "m/1", false},
	} {
		if err := wanted.answer.fits(wanted.model, 2); (err == nil) != wanted.good {
			t.Errorf("%s: %v", name, err)
		}
	}
}
