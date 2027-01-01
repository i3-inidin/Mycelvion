// Data requests as the contract shows them to people.

package api

import (
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/requests"
)

// dataRequest is a request.
type dataRequest struct {
	ID        wire.ID          `json:"id"`
	Kind      requests.Kind    `json:"kind"`
	Subject   wire.Pseudonym   `json:"subject"`
	OnBehalf  bool             `json:"on_behalf"`
	Area      wire.Area        `json:"area"`
	Note      string           `json:"note,omitzero"`
	State     requests.State   `json:"state"`
	Opened    wire.Timestamp   `json:"opened"`
	Due       wire.Timestamp   `json:"due"`
	Delayed   bool             `json:"delayed"`
	Holders   []holderPart     `json:"holders"`
	Keys      []destroyedKey   `json:"keys,omitempty"`
	Decisions []decisionMade   `json:"decisions,omitempty"`
	Ended     wire.Timestamp   `json:"ended,omitzero"`
	Until     wire.Timestamp   `json:"export_until,omitzero"`
	Evidence  wire.EvidenceRef `json:"evidence"`
}

// holderPart is the part of one holder. While it waits, an earlier confirmation is not shown, because it
// does not count any more.
type holderPart struct {
	Component    string             `json:"component"`
	State        requests.PartState `json:"state"`
	Asked        wire.Timestamp     `json:"asked,omitzero"`
	Confirmed    wire.Timestamp     `json:"confirmed,omitzero"`
	Export       bool               `json:"export,omitzero"`
	Evidence     []wire.EvidenceRef `json:"evidence,omitempty"`
	Certificates []wire.ID          `json:"destruction_certificates,omitempty"`
	ObjectsOpen  int                `json:"objects_open,omitzero"`
	Objects      []wire.ID          `json:"objects,omitempty"`
	Note         string             `json:"note,omitzero"`
	Repetition   *repetition        `json:"repetition,omitempty"`
}

// repetition is what has become of data that had come back with a backup.
type repetition struct {
	At     wire.Timestamp  `json:"at"`
	Result requests.Result `json:"result"`
	Note   string          `json:"note,omitzero"`
}

// destroyedKey is an order to K18 to destroy a ring of the person.
type destroyedKey struct {
	Purpose        string            `json:"purpose"`
	Year           int               `json:"year,omitzero"`
	Retention      string            `json:"retention,omitzero"`
	State          requests.KeyState `json:"state"`
	Certificate    wire.ID           `json:"certificate,omitzero"`
	Executed       wire.Timestamp    `json:"executed,omitzero"`
	BackupFreeFrom wire.Timestamp    `json:"backup_free_from,omitzero"`
	Evidence       wire.EvidenceRef  `json:"evidence,omitzero"`
}

// decisionMade is what the controller has decided.
type decisionMade struct {
	Decision      requests.Verdict `json:"decision"`
	Holder        string           `json:"holder,omitzero"`
	Justification string           `json:"justification"`
	At            wire.Timestamp   `json:"at"`
}

// showRequest returns a request as the contract has it. Which objects of others mention the person is
// only for the data protection officer.
func showRequest(request requests.Request, officer bool) dataRequest {
	shown := dataRequest{
		ID: request.ID, Kind: request.Kind, Subject: request.Subject, OnBehalf: request.OnBehalf(),
		Area: request.Area, Note: request.Note, State: request.State(), Opened: wire.At(request.Opened),
		Due: wire.At(request.Due), Delayed: !request.Delayed.IsZero(), Ended: moment(request.Ended),
		Until: moment(request.ExportUntil()), Holders: make([]holderPart, len(request.Parts)),
		Evidence: request.Evidence,
	}
	for index, each := range request.Parts {
		part := holderPart{Component: each.Component, State: each.State, Asked: moment(each.Asked)}
		if last := each.Repetition; !last.At.IsZero() {
			part.Repetition = &repetition{last.At, last.Result, last.Note}
		}
		if each.State != requests.PartWaiting {
			part.Confirmed, part.Export, part.Note = moment(each.Confirmed), each.Said.Export != "", each.Said.Note
			part.Evidence, part.Certificates = each.Said.Evidence, each.Said.Certificates
		}
		if each.State == requests.PartPartial {
			part.ObjectsOpen = len(each.Said.Objects)
			if officer {
				part.Objects = each.Said.Objects
			}
		}
		shown.Holders[index] = part
	}
	for _, each := range request.Keys {
		shown.Keys = append(shown.Keys, destroyedKey{
			Purpose: each.Purpose, Year: each.Year, Retention: each.Class, State: each.State,
			Certificate: each.Certificate.ID, Executed: each.Certificate.Executed,
			BackupFreeFrom: each.Certificate.BackupFreeFrom, Evidence: each.Certificate.Evidence,
		})
	}
	for _, each := range request.Decisions {
		shown.Decisions = append(shown.Decisions, decisionMade{
			Decision: each.Verdict, Holder: each.Holder, Justification: each.Justification, At: wire.At(each.At),
		})
	}
	return shown
}

// moment returns a time as the contract has it; one that is zero is left out.
func moment(at time.Time) wire.Timestamp {
	if at.IsZero() {
		return wire.Timestamp{}
	}
	return wire.At(at)
}
