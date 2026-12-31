// What K17 gets for a person who wants to know everything about them.

package requests

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// page is how many records K17 gets at a time. K18 has to open the title of every object, and K17 waits only
// ten seconds.
const page = 20

// Originals opens what the metadata have of an object only sealed.
type Originals interface {
	Description(ctx context.Context, revision *knowledge.Revision) (knowledge.Description, error)
}

// Texts opens what people have written.
type Texts interface {
	Open(ctx context.Context, sealed keys.Sealed, place string) ([]byte, error)
}

// Export is a page of what K09 has about a person (PersonalExport in the contract).
type Export struct {
	Records []Record `json:"records"`
	Next    wire.ID  `json:"next,omitzero"`
}

// Record is something that K09 has about a person (PersonalRecord in the contract).
type Record struct {
	ID   wire.ID        `json:"id"`
	Kind string         `json:"kind"`
	Area wire.Area      `json:"area"`
	Time wire.Timestamp `json:"time"`

	// Of an object.
	Source string `json:"source,omitzero"`
	knowledge.Description
	MediaType string         `json:"media_type,omitzero"`
	Size      *int           `json:"size,omitzero"`
	Modified  wire.Timestamp `json:"modified,omitzero"`

	// Of a statement.
	Space         string           `json:"space,omitzero"`
	Status        knowledge.Status `json:"status,omitzero"`
	Roles         []string         `json:"roles,omitempty"`
	Text          string           `json:"text,omitzero"`
	Justification string           `json:"justification,omitzero"`

	// What is still sealed.
	revision  *knowledge.Revision
	statement knowledge.Statement
}

// Export returns the next records of the person of an access request.
func (d *Desk) Export(ctx context.Context, request *server.Request) (*Export, error) {
	made := &Export{Records: []Record{}}
	err := d.Records.Store.Read(ctx, func(tx pgx.Tx) error {
		person, err := d.holder.Person(ctx, tx, request)
		if err != nil {
			return err
		}
		ctx := d.Records.Within(ctx, tx)
		found, err := d.Records.Personal(ctx, person, wire.ID(request.Query.Get("after")), page+1)
		if err != nil {
			return err
		}
		if len(found) > page {
			found = found[:page]
			made.Next = found[page-1].ID
		}
		for _, each := range found {
			record, err := d.record(ctx, person, each)
			if err != nil {
				return err
			}
			made.Records = append(made.Records, record)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for index := range made.Records {
		if err := d.open(ctx, &made.Records[index]); err != nil {
			return nil, err
		}
	}
	return made, nil
}

// record returns what the metadata have of a record.
func (d *Desk) record(ctx context.Context, person wire.Pseudonym, of knowledge.Personal) (Record, error) {
	made := Record{ID: of.ID, Kind: "object", Time: wire.At(of.Created)}
	if of.Statement {
		found, err := d.Records.Statements(ctx, []wire.ID{of.ID})
		made.Kind, made.statement = "statement", found[of.ID]
		made.Area, made.Space, made.Status = made.statement.Area, made.statement.Space, made.statement.Status
		made.Roles = roles(&made.statement, person)
		return made, err
	}
	object, err := d.Records.Item(ctx, of.ID)
	if err != nil {
		return made, err
	}
	source, err := d.Records.Source(ctx, object.Source)
	if err != nil {
		return made, err
	}
	if made.revision, err = d.Records.Revision(ctx, object.ID, object.Revision); err != nil {
		return made, err
	}
	made.Area, made.Source = object.Area, source.Name
	made.MediaType, made.Size = made.revision.MediaType, &made.revision.Size
	made.Modified = wire.At(made.revision.Modified)
	return made, nil
}

// roles says what a person has to do with a statement.
func roles(statement *knowledge.Statement, person wire.Pseudonym) (all []string) {
	if statement.Author == person {
		all = append(all, "author")
	}
	if slices.Contains(statement.Owners, person) {
		all = append(all, "owner")
	}
	if statement.Review != nil && statement.Review.By == person {
		all = append(all, "reviewer")
	}
	return all
}

// open adds what K18 has to open: the title of an object, and of a statement what the person has written.
func (d *Desk) open(ctx context.Context, record *Record) (err error) {
	if record.revision != nil {
		record.Description, err = d.Originals.Description(ctx, record.revision)
		return err
	}
	statement := &record.statement
	if statement.Erased() {
		return nil
	}
	if slices.Contains(record.Roles, "author") {
		text, err := d.Texts.Open(ctx, statement.Text, statement.TextPlace())
		if err != nil {
			return err
		}
		record.Text = string(text)
	}
	if slices.Contains(record.Roles, "reviewer") {
		reason, err := d.Texts.Open(ctx, statement.Review.Justification, statement.ReasonPlace())
		if err != nil {
			return err
		}
		record.Justification = string(reason)
	}
	return nil
}
