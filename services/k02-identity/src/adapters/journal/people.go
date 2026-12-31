// What changes of people lead to.

package journal

import (
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

// OfPerson returns the records of a change. The person is as saved, with the time of the cut-off.
func OfPerson(change directory.Change, saved directory.Person) []Record {
	var records []Record
	for _, kind := range change.Kinds() {
		records = append(records, Record{
			Type: "k02.person", Person: saved.Pseudonym,
			Fields: map[string]any{"change": kind, "source": change.Source},
			Events: eventsOf(kind, change.Source, saved),
		})
	}
	return records
}

// OfErasure returns the record of a person whose data K17 has had erased, with the time of the cut-off.
func OfErasure(person wire.Pseudonym, cut time.Time) Record {
	return Record{
		Type: "k02.person", Person: person,
		Fields: map[string]any{"change": directory.PersonErased, "source": directory.Request},
		Events: []Event{
			{Type: "k02.person.deprovisioned", Data: map[string]any{
				"person": person, "revoked_before": wire.At(cut), "erased": true,
			}, Proven: true},
			cutOff(directory.Person{Pseudonym: person, RevokedBefore: cut}),
		},
	}
}

// eventsOf returns the events of one kind of change.
func eventsOf(kind directory.Kind, source directory.Source, saved directory.Person) []Event {
	data := map[string]any{"person": saved.Pseudonym}
	switch kind {
	case directory.PersonProvisioned:
		data["areas"], data["source"] = saved.Areas, source
		return []Event{{Type: "k02.person.provisioned", Data: data, Proven: true}}
	case directory.PersonDeprovisioned:
		data["revoked_before"] = wire.At(saved.RevokedBefore)
		return []Event{{Type: "k02.person.deprovisioned", Data: data, Proven: true}, cutOff(saved)}
	case directory.PersonSuspended:
		data["state"], data["areas"] = saved.State, saved.Areas
		return []Event{{Type: "k02.person.changed", Data: data, Proven: true}, cutOff(saved)}
	default:
		data["state"], data["areas"] = saved.State, saved.Areas
		return []Event{{Type: "k02.person.changed", Data: data, Proven: true}}
	}
}

// cutOff tells verifiers at once what the list of revocations tells them within ten seconds.
func cutOff(saved directory.Person) Event {
	return Event{Type: "k02.revocation", Data: map[string]any{
		"kind": "principal", "id": saved.Pseudonym, "revoked_before": wire.At(saved.RevokedBefore),
	}}
}
