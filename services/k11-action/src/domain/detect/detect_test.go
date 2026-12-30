package detect

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// number is an account number of the corpus.
const number = "DE89370400440532013000"

// corpusCase is one case of contracts/k11-detector-corpus.yaml.
type corpusCase struct {
	Name       string         `json:"name"`
	Recipients []string       `json:"recipients"`
	Texts      []string       `json:"texts"`
	Facts      jsontext.Value `json:"facts"`
}

// corpus reads the cases and the domains of the organisation they are about.
func corpus(t testing.TB) (domains []string, cases []corpusCase) {
	t.Helper()
	text, err := os.ReadFile("testdata/generated/k11.detector-corpus.v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Content struct {
			Domains []string     `json:"domains"`
			Cases   []corpusCase `json:"cases"`
		} `json:"content"`
	}
	if err := json.Unmarshal(text, &parsed); err != nil {
		t.Fatal(err)
	}
	if len(parsed.Content.Domains) == 0 || len(parsed.Content.Cases) == 0 {
		t.Fatal("the corpus is empty")
	}
	return parsed.Content.Domains, parsed.Content.Cases
}

// asText returns facts as text, so that they can be compared.
func asText(t testing.TB, facts Facts) []byte {
	t.Helper()
	text, err := wire.Canonical(facts)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

func TestTheFactsAreThoseOfTheCorpus(t *testing.T) {
	domains, cases := corpus(t)
	detector := New(domains)
	for _, each := range cases {
		t.Run(each.Name, func(t *testing.T) {
			var wanted Facts
			if err := json.Unmarshal(each.Facts, &wanted, json.RejectUnknownMembers(true)); err != nil {
				t.Fatal(err)
			}
			found := detector.Facts(Content{Recipients: each.Recipients, Texts: each.Texts})
			if found, wanted := asText(t, found), asText(t, wanted); !bytes.Equal(found, wanted) {
				t.Errorf("found\n%s\nwanted\n%s", found, wanted)
			}
		})
	}
}

func TestWithoutFindingsTheListsAreEmptyAndNotMissing(t *testing.T) {
	if text := string(asText(t, New(nil).Facts(Content{}))); strings.Contains(text, "null") {
		t.Errorf("a rule cannot read %s", text)
	}
}

func TestOnlyWhatAReaderSeesIsShown(t *testing.T) {
	for text, wanted := range map[string]string{
		"a<b>b</b>c":                   "abc",
		"a<br/>b<P class=x>c":          "a\nb\nc",
		"a<!-- <p> -->b":               "ab",
		"a<!-->b<!--->c<!-- x --!>d":   "abcd",
		`a<b title="x > y">b`:          "ab",
		"a<b title = 'x > y'>b":        "ab",
		"a<b title=x>y>b":              "ay>b",
		"1 < 2 &lt; 3 &#38; &auml;":    "1 < 2 < 3 & \u00e4",
		"a<":                           "a<",
		"a</":                          "a</",
		"a<b title=\"never <p> closed": "a",
		"a<!-- never closed":           "a",
		"a<b":                          "a",
	} {
		if seen, ok := shown(text); !ok || seen != wanted {
			t.Errorf("of %q a reader sees %q, wanted %q", text, seen, wanted)
		}
	}
	if _, ok := shown("no markup"); ok {
		t.Error("a text without markup has some")
	}
}

// Whoever writes the text around a number does not decide whether it is found.
func FuzzAnAccountNumberIsFoundInAnyText(f *testing.F) {
	_, cases := corpus(f)
	for _, each := range cases {
		text := strings.Join(each.Texts, "\n")
		f.Add(text, text, " ")
	}
	f.Add("<a href=\"", "\">", "-")
	f.Add("<!--", "", "\u200b\u00a0")
	f.Add("\xff\xfeRE", "GB82", "\r\n> ")
	f.Fuzz(func(t *testing.T, before, after, mark string) {
		seen := fold(mark)
		if len(seen) > widestGap || strings.ContainsFunc(seen, func(char rune) bool { return between(char) == apart }) {
			mark = "" // it ends a number
		}
		signs := strings.Join(strings.Split(number, ""), mark)
		found := New(nil).Facts(Content{Texts: []string{before, signs, after}})
		if found.IBANs.Count == 0 {
			t.Errorf("%q is not found between %q and %q", signs, before, after)
		}
	})
}

// A digit mistyped or two exchanged is no national number, or every order number would be one.
func TestMistypedNationalNumbersAreNone(t *testing.T) {
	for _, valid := range []string{"36574261809", "15070649C103", "1237010180", "7569217076985", "47101010033"} {
		if found := nationals(valid); len(found) != 1 || found[0].value != valid {
			t.Errorf("%s is not found: %v", valid, found)
		}
		for place := range len(valid) {
			for _, other := range plainDigits {
				mistyped := valid[:place] + string(other) + valid[place+1:]
				if isDigit(valid[place]) && mistyped != valid && len(nationals(mistyped)) > 0 {
					t.Errorf("%s counts like %s", mistyped, valid)
				}
			}
		}
	}
}

// Rules rely on the bounds of the contract, whatever the text is.
func FuzzFactsStayWithinTheirContract(f *testing.F) {
	_, cases := corpus(f)
	for _, each := range cases {
		f.Add(strings.Join(each.Texts, "\n"))
	}
	f.Add("0 \u20ac, -5 EUR, 1.234.56 USD, \u20ac 1'2'3, EUR EUR 7")
	f.Add("@@ a@b.cd@ef.gh +49+49+49 0044 0044 0044 0044 tel tel. 00")
	f.Fuzz(func(t *testing.T, text string) {
		facts := New(nil).Facts(Content{Texts: []string{text}})
		if facts.Amounts.LargestCents < 0 || facts.Amounts.LargestCents > most ||
			facts.Amounts.Count == 0 && facts.Amounts.LargestCents != 0 {
			t.Errorf("amounts %+v", facts.Amounts)
		}
		if (facts.IBANs.Count == 0) != (len(facts.IBANs.Forms) == 0) || facts.IBANs.Count > facts.PersonalData.Count {
			t.Errorf("account numbers %+v, personal data %+v", facts.IBANs, facts.PersonalData)
		}
		for _, class := range facts.PersonalData.Classes {
			if !slices.Contains([]string{"email", "iban", "national_id", "phone"}, class) {
				t.Errorf("a class the contract does not know: %s", class)
			}
		}
	})
}

// A text that is made to cost time must not hold a declaration up.
func TestLongTextsAreSearchedInTime(t *testing.T) {
	const size = 1 << 17
	for name, piece := range map[string]string{
		"beginnings of numbers": "GT82",
		"beginnings of tags":    "<a",
		"open comments":         "<!-",
		"encoded signs":         "QUFB",
		"number words":          "eight",
		"wide gaps":             "G********T********8********2********",
		"characters by number":  "&#68;",
		"accents":               "e\u0301",
		"marks of currencies":   "\u20ac1 ",
		"groups of digits":      "0049 ",
		"mailboxes":             "a@",
	} {
		t.Run(name, func(t *testing.T) {
			text := strings.Repeat(piece, size/len(piece))
			begun := time.Now()
			New(nil).Facts(Content{Texts: []string{text}})
			if took := time.Since(begun); took > 5*time.Second {
				t.Errorf("%d bytes took %s", size, took)
			}
		})
	}
}
