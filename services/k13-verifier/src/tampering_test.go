// What somebody can do to a package after it was made, and what the report says about it.

package main

import (
	"maps"
	"testing"

	"github.com/transparency-dev/merkle/rfc6962"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/checkpointtest"
	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp/timestamptest"
)

// tampering is a change to the lines of a package. The package begins with three checkpoints.
type tampering struct {
	name     string
	change   func(s *sample, lines []object) []object
	sentence string
}

// entryIn returns what the package says about an entry.
func entryIn(lines []object, sequence int) object {
	return lines[4+sequence]["entry"].(object)
}

// checkpointIn returns what the package says about a checkpoint; the first one has the number 1.
func checkpointIn(lines []object, number int) object {
	return lines[number]["checkpoint"].(object)
}

var changedEntries = []tampering{
	{"an entry says something else", func(_ *sample, lines []object) []object {
		entryIn(lines, 3)["fields"] = object{"channel": "mcp", "data_class": "internal"}
		return lines
	}, "epoch 1, entry 3: it was changed"},
	{"an entry says something else, and its leaf fits", func(s *sample, lines []object) []object {
		said := entryIn(lines, 3)
		said["fields"] = object{"channel": "mcp", "data_class": "internal"}
		said["leaf"] = leaf(s.t, said)
		return lines
	}, "epoch 1, entry 3: it is not in the tree of checkpoint 20"},
	{"an entry says more", func(_ *sample, lines []object) []object {
		entryIn(lines, 3)["note"] = "nothing to see here"
		return lines
	}, "epoch 1, entry 3: it was changed"},
	{"an entry is said to have personal parts", func(_ *sample, lines []object) []object {
		entryIn(lines, 3)["purpose"], lines[7]["withheld"] = "archive", true
		return lines
	}, "epoch 1, entry 3: it was changed"},
	{"an entry is gone", func(_ *sample, lines []object) []object {
		return counted(append(lines[:7], lines[8:]...))
	}, "epoch 1: 1 entries are missing, from number 3 on"},
	{"the first entries are gone", func(_ *sample, lines []object) []object {
		return counted(append(lines[:4], lines[6:]...))
	}, "epoch 1: 2 entries are missing, from number 0 on"},
	{"the last entries are gone", func(_ *sample, lines []object) []object {
		return counted(append(lines[:len(lines)-4], lines[len(lines)-1]))
	}, "epoch 1: 3 entries are missing, from number 17 on"},
	{"two entries have changed places", func(_ *sample, lines []object) []object {
		lines[7], lines[8] = lines[8], lines[7]
		return lines
	}, "epoch 1, entry 3: it comes after entry 4"},
	{"an entry claims another place", func(_ *sample, lines []object) []object {
		entryIn(lines, 19)["sequence"] = 20
		return lines
	}, "epoch 1, entry 20: it is not in the tree of checkpoint 20"},
	{"an entry claims another epoch", func(_ *sample, lines []object) []object {
		entryIn(lines, 19)["epoch"] = 2
		return lines
	}, "epoch 2, entry 19: the package has no checkpoint to prove it with"},
}

var changedCheckpoints = []tampering{
	{"a checkpoint claims another epoch", func(_ *sample, lines []object) []object {
		checkpointIn(lines, 3)["epoch"] = 2
		return lines
	}, "epoch 2, checkpoint 20: checkpoint is not valid"},
	{"a checkpoint claims another size", func(_ *sample, lines []object) []object {
		checkpointIn(lines, 3)["size"] = 21
		return lines
	}, "epoch 1, checkpoint 21: its note is about a tree with 20 entries"},
	{"a checkpoint is signed by somebody else", func(s *sample, lines []object) []object {
		forged := *s
		forged.signer = checkpointtest.New(s.t, "1")
		lines[3]["checkpoint"] = forged.signed(1, 20, s.epochs[0].tree.HashAt(20), false)["checkpoint"]
		return lines
	}, "epoch 1, checkpoint 20: checkpoint is not valid"},
	{"a checkpoint stands among the entries", func(_ *sample, lines []object) []object {
		lines[3], lines[4] = lines[4], lines[3]
		return lines
	}, "epoch 1, checkpoint 20: it does not stand where checkpoints have their place"},
	{"a checkpoint is there twice", func(_ *sample, lines []object) []object {
		return counted(append(lines[:3], append([]object{lines[2]}, lines[3:]...)...))
	}, "epoch 1, checkpoint 15: its tree is not larger than the one before, with 15 entries"},
	{"the last checkpoint is gone", func(_ *sample, lines []object) []object {
		return counted(append(lines[:3], lines[4:]...))
	}, "epoch 1, entry 15: it is not in the tree of checkpoint 15"},
	{"entries are said to be lost", func(_ *sample, lines []object) []object {
		lines[3]["lost"] = true
		return lines
	}, "epoch 1: 1 checkpoints are said to be lost, but no restore says so"},
	{"a time stamp is that of another checkpoint", func(_ *sample, lines []object) []object {
		checkpointIn(lines, 2)["timestamp_token"] = checkpointIn(lines, 1)["timestamp_token"]
		return lines
	}, "epoch 1, checkpoint 15: no valid time stamp"},
	{"a time stamp is from somebody else", func(s *sample, lines []object) []object {
		forged := *s
		forged.authority = timestamptest.New(s.t)
		said := checkpointIn(lines, 2)
		said["timestamp_token"] = forged.stampOf([]byte(said["note"].(string)))
		return lines
	}, "epoch 1, checkpoint 15: no valid time stamp"},
}

func TestAPackageThatWasChangedIsNotValid(t *testing.T) {
	for _, each := range append(changedEntries, changedCheckpoints...) {
		t.Run(each.name, func(t *testing.T) {
			s := newSample(t)
			path := written(t, each.change(s, plain(t, s.lines())))
			checked(t, notValid, each.sentence, append(s.trust(), path)...)
		})
	}
}

// counted writes the last line anew, as somebody would do who takes lines out.
func counted(lines []object) []object {
	checkpoints, entries := 0, 0
	for _, line := range lines {
		if line["checkpoint"] != nil {
			checkpoints++
		}
		if line["entry"] != nil {
			entries++
		}
	}
	return append(lines[:len(lines)-1], object{"end": object{"checkpoints": checkpoints, "entries": entries}})
}

// leaf returns the leaf of an entry as it is now.
func leaf(t *testing.T, of object) string {
	t.Helper()
	said := maps.Clone(of)
	for _, place := range []string{"epoch", "sequence", "leaf"} {
		delete(said, place)
	}
	return hash(rfc6962.DefaultHasher.HashLeaf(canonical(t, said)))
}
