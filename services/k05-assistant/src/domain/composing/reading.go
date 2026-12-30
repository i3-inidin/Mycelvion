// Reading a draft while the model still writes it.

package composing

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
)

// The parts of the form, each checked as soon as it is complete.
var (
	members = map[string]*contract.Form{
		"insufficient":  form.MustPart("/properties/insufficient"),
		"contradiction": form.MustPart("/properties/contradiction"),
	}
	claimForm = form.MustPart("/properties/claims/items")
)

var (
	errForm = errors.New("the draft does not have the form that was asked for")
	errMore = errors.New("the draft has more claims than allowed")
	errRest = errors.New("there is something after the draft")
	errLack = errors.New("the draft lacks a member")
)

// draft is what is known of a draft while it is read.
type draft struct {
	from     *jsontext.Decoder
	listener Listener

	insufficient  bool
	contradiction *Contradiction
	seen          map[string]bool
	// early are claims that came before the members that belong in front of them.
	early []Claim
	count int
}

// read reads a draft to its end and tells the listener what is complete. Its errors name fields of the form,
// never what the model has written.
func read(from io.Reader, listener Listener) error {
	made := &draft{from: jsontext.NewDecoder(from), listener: listener, seen: map[string]bool{}}
	if err := made.expect('{'); err != nil {
		return err
	}
	for made.from.PeekKind() != '}' {
		if err := made.member(); err != nil {
			return err
		}
	}
	if err := made.expect('}'); err != nil {
		return err
	}
	if len(made.seen) != len(members)+1 {
		return errLack
	}
	if _, err := made.from.ReadToken(); !errors.Is(err, io.EOF) {
		return errRest
	}
	return nil
}

// expect reads one token of a kind.
func (d *draft) expect(kind jsontext.Kind) error {
	token, err := d.from.ReadToken()
	if err != nil {
		return d.stopped(err)
	}
	if token.Kind() != kind {
		return errForm
	}
	return nil
}

// stopped returns why nothing more can be read. The text of a syntax error could repeat what the model has
// written, so only its place is left.
func (d *draft) stopped(err error) error {
	if _, syntax := errors.AsType[*jsontext.SyntacticError](err); syntax || errors.Is(err, io.ErrUnexpectedEOF) {
		return fmt.Errorf("the draft is no JSON after %d bytes", d.from.InputOffset())
	}
	return err
}

// member reads one member of the draft.
func (d *draft) member() error {
	name, err := d.from.ReadToken()
	if err != nil {
		return d.stopped(err)
	}
	key := name.String()
	if key == "claims" {
		err = d.claims()
	} else {
		err = d.head(key)
	}
	if err != nil {
		return err
	}
	if d.seen[key] = true; key != "claims" && d.known() {
		d.begin()
	}
	return nil
}

// head reads one of the members in front of the claims.
func (d *draft) head(key string) error {
	expected, known := members[key]
	if !known {
		return errForm
	}
	value, err := d.from.ReadValue()
	if err != nil {
		return d.stopped(err)
	}
	if err := expected.Check(key, value); err != nil {
		return err
	}
	if key == "insufficient" {
		return json.Unmarshal(value, &d.insufficient)
	}
	return json.Unmarshal(value, &d.contradiction)
}

// begin tells the listener what stands in front of the claims as soon as all of it is known. Normally that
// is before the first claim; a model that writes the members in another order only takes longer.
func (d *draft) begin() {
	d.listener.Begin(d.insufficient, d.contradiction)
	for _, claim := range d.early {
		d.listener.Claim(claim)
	}
	d.early = nil
}

// known reports whether everything in front of the claims has been read.
func (d *draft) known() bool { return d.seen["insufficient"] && d.seen["contradiction"] }

// claims reads the claims one after another.
func (d *draft) claims() error {
	if err := d.expect('['); err != nil {
		return err
	}
	for d.from.PeekKind() != ']' {
		value, err := d.from.ReadValue()
		if err != nil {
			return d.stopped(err)
		}
		if d.count++; d.count > mostClaims {
			return errMore
		}
		if err := claimForm.Check("claim", value); err != nil {
			return err
		}
		var claim Claim
		if err := json.Unmarshal(value, &claim); err != nil {
			return err
		}
		if d.known() {
			d.listener.Claim(claim)
		} else {
			d.early = append(d.early, claim)
		}
	}
	return d.expect(']')
}
