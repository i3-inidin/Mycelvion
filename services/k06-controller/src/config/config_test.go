package config

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/cases"
)

// settings returns a reader that finds these values.
func settings(values map[string]string) *config.Reader {
	return config.New("k06", func(name string) (string, bool) {
		value, set := values[name]
		return value, set
	})
}

func TestLimitsOfTests(t *testing.T) {
	for name, test := range map[string]struct {
		values map[string]string
		want   cases.Limits
	}{
		"nobody has decided": {want: cases.Limits{AtOnce: 4, Sandboxes: 20, Cost: 1_000_000}},
		"the operator has": {
			values: map[string]string{
				"MYCELVION_K06_TESTS_AT_ONCE": "1", "MYCELVION_K06_SANDBOXES": "10000",
				"MYCELVION_K06_TEST_COST_CENTS": "250",
			},
			want: cases.Limits{AtOnce: 1, Sandboxes: 10_000, Cost: 2_500_000},
		},
	} {
		reader := settings(test.values)
		if found := Tests(reader); found != test.want || reader.Err() != nil {
			t.Errorf("%s: %+v, %v", name, found, reader.Err())
		}
	}
}

func TestLimitsThatAreNoneKeepTheUnitFromStarting(t *testing.T) {
	for name, values := range map[string][]string{
		"MYCELVION_K06_TESTS_AT_ONCE":   {"0", "101", "many"},
		"MYCELVION_K06_SANDBOXES":       {"0", "10001", "-1"},
		"MYCELVION_K06_TEST_COST_CENTS": {"0", "100001", "1.5"},
	} {
		for _, value := range values {
			reader := settings(map[string]string{name: value})
			if Tests(reader); reader.Err() == nil {
				t.Errorf("%s can be %q", name, value)
			}
		}
	}
}
