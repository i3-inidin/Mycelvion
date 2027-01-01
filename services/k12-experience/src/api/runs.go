// Operations on run records: what a component has seen of a run, and what the person says about its
// result (K12 LLD 3.1). The entry in the evidence chain comes first, then the record.

package api

import (
	"bytes"
	"context"
	"net/http"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/people"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/runs"
)

// Records keeps run records and the feedback about them; postgres.Store does.
type Records interface {
	Sent(ctx context.Context, sender, request string) (runs.Kept, bool, error)
	Knows(ctx context.Context, period people.Period, hash people.Hash) (bool, error)
	Add(ctx context.Context, record runs.Kept, pseudonym *keys.Sealed) (bool, error)
	Of(ctx context.Context, run wire.ID, sender string, area wire.Area) (runs.Kept, bool, error)
	Rated(ctx context.Context, record wire.ID, request string) (runs.Sent, bool, error)
	Rate(ctx context.Context, record wire.ID, rating runs.Rating) (bool, error)
}

// Seals seals values that only K18 can open again; keys.Box does.
type Seals interface {
	Seal(ctx context.Context, value []byte, place string) (keys.Sealed, error)
}

// Recorder is what the operations on run records work with.
type Recorder struct {
	Hashes  Hashes
	Records Records
	Seals   Seals
	Proofs  Proofs
	// Now is the clock: time.Now outside of tests.
	Now func() time.Time
}

// Runs returns the handlers for run records and feedback.
func Runs(recorder Recorder) server.Handlers {
	return server.Handlers{"recordRun": recorder.record, "addFeedback": recorder.rate}
}

// record keeps what a component has seen of a run. The person, the agent and the area are those of the
// token, and the sender is the one of the certificate.
func (r Recorder) record(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var record runs.Record
	if err := read(request, &record); err != nil {
		return nil, err
	}
	sender := component(request)
	if err := record.Check(sender); err != nil {
		return nil, refusal(err)
	}
	if record.Run != request.Call.Run {
		return nil, Catalogue.New("invalid.request", problem.WithDetail("the run is not the one of the call"))
	}
	before, found, err := r.Records.Sent(ctx, sender, key(request))
	if err != nil {
		return nil, err
	}
	if !found {
		before.Period = people.During(request.Call.Token.Area, r.Now())
	}
	content, err := fingerprint(ctx, r.Hashes, before.Period, request)
	if err != nil {
		return nil, err
	}
	if found {
		return repeated(before.Sent, content)
	}
	kept := runs.Kept{
		Record: record, Sent: runs.Sent{Request: key(request), Content: content},
		ID: wire.NewID(), Recorded: r.Now(), Sender: sender, Period: before.Period,
	}
	return r.keep(ctx, request, kept)
}

// keep proves a new record and then keeps it.
func (r Recorder) keep(ctx context.Context, request *server.Request, kept runs.Kept) (*server.Answer, error) {
	pseudonym, err := r.attribute(ctx, request, &kept)
	if err != nil {
		return nil, err
	}
	kept.Evidence, err = r.Proofs.Write(ctx, entry("l.recorded", kept.Content, shown(kept.Record)))
	if err != nil {
		return nil, err
	}
	added, err := r.Records.Add(ctx, kept, pseudonym)
	if err != nil {
		return nil, err
	}
	if !added {
		// The same key came twice at the same time, and the other request was faster.
		first, _, err := r.Records.Sent(ctx, kept.Sender, kept.Request)
		if err != nil {
			return nil, err
		}
		return repeated(first.Sent, kept.Content)
	}
	return server.JSON(http.StatusCreated, recorded{kept.Evidence}), nil
}

// attribute says who was behind a run. The first record of a person in a period also gets the sealed
// pseudonym, for the question about legal holds (K12 LLD 3.6).
func (r Recorder) attribute(
	ctx context.Context, request *server.Request, kept *runs.Kept,
) (pseudonym *keys.Sealed, err error) {
	token := request.Call.Token
	kept.Personal = token.Subject.IsPerson()
	kept.Agent, _ = token.Agent()
	if kept.Principal, err = r.Hashes.Person(ctx, kept.Period, token.Subject); err != nil {
		return nil, err
	}
	known, err := r.Records.Knows(ctx, kept.Period, kept.Principal)
	if err != nil || known {
		return nil, err
	}
	sealed, err := r.Seals.Seal(ctx, []byte(token.Subject), kept.Period.Holder(kept.Principal))
	return &sealed, err
}

// shown is what the evidence chain says about a record: numbers and references, never content.
func shown(record runs.Record) map[string]any {
	fields := map[string]any{
		"task": record.Task, "parts": len(record.Parts), "signal_parts": record.Signals(),
	}
	if ending := record.Ending(); ending != "" {
		fields["outcome"] = ending
	}
	if tool, one := record.Tool(); one {
		fields["tool"] = tool
	}
	if len(record.EntriesUsed) > 0 {
		fields["entries_used"] = record.EntriesUsed
	}
	return fields
}

// rate adds what the person says about the result of their own run. What an agent says for them is no
// feedback of the person.
func (r Recorder) rate(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var said runs.Feedback
	if err := read(request, &said); err != nil {
		return nil, err
	}
	record, err := r.own(ctx, request)
	if err != nil {
		return nil, err
	}
	content, err := fingerprint(ctx, r.Hashes, record.Period, request)
	if err != nil {
		return nil, err
	}
	before, found, err := r.Records.Rated(ctx, record.ID, key(request))
	if err != nil {
		return nil, err
	}
	if found {
		return repeated(before, content)
	}
	rating := runs.Rating{
		Sent: runs.Sent{Request: key(request), Content: content}, Given: r.Now(),
		Class: said.Class, Answer: said.Answer, EntriesUsed: said.EntriesUsed,
	}
	if said.Correction != "" {
		sealed, err := r.Seals.Seal(ctx, []byte(said.Correction), runs.CorrectionOf(record.ID))
		if err != nil {
			return nil, err
		}
		rating.Correction = &sealed
	}
	return r.add(ctx, record, rating)
}

// own returns the caller's record of a run that was for the person themself. Whether there is a run of
// somebody else, nobody learns.
func (r Recorder) own(ctx context.Context, request *server.Request) (runs.Kept, error) {
	token := request.Call.Token
	unknown := Catalogue.New("invalid.not_found")
	if _, acts := token.Agent(); acts {
		return runs.Kept{}, unknown
	}
	record, found, err := r.Records.Of(ctx, wire.ID(request.Path["run"]), component(request), token.Area)
	if err != nil {
		return runs.Kept{}, err
	}
	if !found {
		return runs.Kept{}, unknown
	}
	person, err := r.Hashes.Person(ctx, record.Period, token.Subject)
	if err != nil {
		return runs.Kept{}, err
	}
	if !bytes.Equal(person, record.Principal) {
		return runs.Kept{}, unknown
	}
	return record, nil
}

// add proves a feedback and then keeps it. The entry belongs to the run that is rated and not to that of the call. So
// K13 takes a repeat of the request for one, also when its call has another run (K13 LLD 3.1).
func (r Recorder) add(ctx context.Context, record runs.Kept, rating runs.Rating) (*server.Answer, error) {
	fields := map[string]any{"class": rating.Class}
	if rating.Answer != "" {
		fields["answer"] = rating.Answer
	}
	call, _ := callctx.From(ctx)
	call.Run = record.Run
	rated, cancel := callctx.With(ctx, call)
	defer cancel()
	proof, err := r.Proofs.Write(rated, entry("l.feedback", rating.Content, fields))
	if err != nil {
		return nil, err
	}
	rating.Evidence = proof
	added, err := r.Records.Rate(ctx, record.ID, rating)
	if err != nil {
		return nil, err
	}
	if added {
		return server.JSON(http.StatusCreated, recorded{proof}), nil
	}
	first, found, err := r.Records.Rated(ctx, record.ID, rating.Request)
	if err != nil {
		return nil, err
	}
	if !found {
		// The person has had their data erased in this moment.
		return nil, Catalogue.New("invalid.not_found")
	}
	return repeated(first, rating.Content)
}
