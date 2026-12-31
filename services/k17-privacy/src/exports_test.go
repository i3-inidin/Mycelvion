// Tests of how the data of an access request reaches the person concerned (K17 LLD 3).

package main

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"net/url"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// exportPage is what K01 gets of a holder.
type exportPage struct {
	Holder  string         `json:"holder"`
	Content jsontext.Value `json:"content"`
	Next    string         `json:"next"`
}

// hands returns a page of what a holder has, and the code with which K17 refuses it.
func (s *stage) hands(person wire.Pseudonym, id wire.ID, holder, after string) (page exportPage, code string) {
	s.t.Helper()
	input := at(id)
	input.Path["holder"] = holder
	if after != "" {
		input.Query = url.Values{"after": {after}}
	}
	code = s.call(person, "getExport", input, &page)
	return page, code
}

// answered lets every holder confirm an access request: those with an export have something, the others
// nothing.
func (s *stage) answered(id wire.ID) {
	s.t.Helper()
	for holder := range content {
		said := map[string]any{"result": "done", "export_ref": "/v1/data-requests/" + string(id) + "/data"}
		if code := s.confirms(holder, id, said); code != "" {
			s.t.Fatalf("%s hands over: %q", holder, code)
		}
	}
	s.done(id, 1, "nothing_held", "k02", "k09", "k13")
	s.sign()
}

// The person concerned gets what every holder has, page by page and as the holder gave it. Each page is in
// the evidence chain, and after a week it is over.
func TestThePersonFetchesTheirData(t *testing.T) {
	s := start(t)
	made := s.opens(mia, "access")
	s.answered(made.ID)
	s.ends(mia, made.ID)
	if found := s.sees(mia, made.ID); found.Until != "2026-01-21T12:00:00.000Z" {
		t.Errorf("the data can be fetched until %q", found.Until)
	}
	var asked, proven []string
	for _, each := range []string{"k01", "k05", "k12", "k16", "k21"} {
		first, code := s.hands(mia, made.ID, each, "")
		if code != "" || first.Holder != each || first.Next != string(s.shelves.second) {
			t.Fatalf("the first page of %s: %q, %+v", each, code, first)
		}
		last, code := s.hands(mia, made.ID, each, first.Next)
		if code != "" || last.Next != "" {
			t.Fatalf("the last page of %s: %q, %+v", each, code, last)
		}
		if found, wanted := canonical(t, last.Content), canonical(t, content[each]); found != wanted {
			t.Errorf("%s gave %s, and the person gets %s", each, wanted, found)
		}
		line := fmt.Sprintf("%s k17 system.data-requests %s", each, made.ID)
		asked = append(asked, line, line+" "+first.Next)
		proven = append(proven, each, each)
	}
	if found := s.shelves.asks(); !slices.Equal(found, asked) {
		t.Errorf("the holders were asked %q instead of %q", found, asked)
	}
	if found := s.handedOver(made.ID); !slices.Equal(found, proven) {
		t.Errorf("the evidence chain has pages of %q instead of %q", found, proven)
	}
	s.pass(7 * day)
	if _, code := s.hands(mia, made.ID, "k05", ""); code != "conflict.export_over" {
		t.Errorf("after a week: %q", code)
	}
	s.silent()
}

// canonical returns the one form that equal JSON values share.
func canonical(t *testing.T, value any) string {
	t.Helper()
	text, err := wire.Canonical(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// handedOver returns the holders whose pages the evidence chain has for a request, in their order.
func (s *stage) handedOver(id wire.ID) (found []string) {
	s.t.Helper()
	for _, entry := range s.Chain.Entries("k17.access-request") {
		var fields struct {
			Request wire.ID `json:"request"`
			Scope   string  `json:"scope"`
		}
		if err := json.Unmarshal(entry.Fields, &fields); err != nil || fields.Request != id {
			s.t.Errorf("the entry of a page: %s, %v", entry.Fields, err)
		}
		found = append(found, fields.Scope)
	}
	return found
}

// Whoever has opened a request for somebody else gets the data in their place, and no other data
// protection officer does.
func TestWhoGetsTheDataOfAPerson(t *testing.T) {
	s := start(t)
	own := s.opens(mia, "access")
	if _, code := s.hands(mia, own.ID, "k16", ""); code != "conflict.state" {
		t.Errorf("before the end: %q", code)
	}
	var behalf dataRequest
	body := map[string]any{"kind": "access", "subject": mats}
	if code := s.call(dora, "openRequest", sends(nil, body), &behalf); code != "" {
		t.Fatalf("open for somebody else: %q", code)
	}
	s.answered(own.ID)
	s.answered(behalf.ID)
	s.ends(mia, own.ID)
	s.ends(dora, behalf.ID)
	for _, each := range []struct {
		what          string
		person        wire.Pseudonym
		id            wire.ID
		holder, after string
		code          string
	}{
		{"the officer who has opened it", dora, behalf.ID, "k16", "", ""},
		{"the person concerned", mats, behalf.ID, "k16", "", ""},
		{"an officer who has not opened it", dora, own.ID, "k16", "", "forbidden.denied"},
		{"somebody else", mats, own.ID, "k16", "", "invalid.not_found"},
		{"a holder with nothing", mia, own.ID, "k02", "", "invalid.not_found"},
		{"a place that no page has named", mia, own.ID, "k16", "there", "invalid.request"},
	} {
		if _, code := s.hands(each.person, each.id, each.holder, each.after); code != each.code {
			t.Errorf("%s: %q instead of %q", each.what, code, each.code)
		}
	}
}

// Without the holder there is no page, and without its entry nobody gets one.
func TestNothingIsHandedOverInAnOutage(t *testing.T) {
	s := start(t)
	made := s.opens(mia, "access")
	s.answered(made.ID)
	s.ends(mia, made.ID)
	s.shelves.fail("halted.provider")
	if _, code := s.hands(mia, made.ID, "k16", ""); code != "halted.provider" {
		t.Errorf("K16 does not work: %q", code)
	}
	s.shelves.fail("")
	s.Chain.Fail("halted.provider")
	if page, code := s.hands(mia, made.ID, "k16", ""); code != "halted.evidence" || len(page.Content) != 0 {
		t.Errorf("without the evidence chain: %q, %s", code, page.Content)
	}
	s.Chain.Fail("")
	if _, code := s.hands(mia, made.ID, "k16", ""); code != "" || len(s.handedOver(made.ID)) != 1 {
		t.Errorf("afterwards: %q, pages of %q", code, s.handedOver(made.ID))
	}
}
