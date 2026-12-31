package main

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

// checked starts the program and compares what it returns and what stands in the report.
func checked(t *testing.T, expected int, sentence string, arguments ...string) string {
	t.Helper()
	var report, problems bytes.Buffer
	if returned := run(arguments, &report, &problems); returned != expected {
		t.Errorf("the program returned %d instead of %d", returned, expected)
	}
	said := report.String() + problems.String()
	if !strings.Contains(said, sentence) {
		t.Errorf("there is no %q in\n%s", sentence, said)
	}
	return said
}

func TestAPackageThatNobodyTouchedIsValid(t *testing.T) {
	s := newSample(t)
	path := written(t, s.lines())
	report := checked(t, valid, "\nVALID.", append(s.trust(), path)...)
	for _, sentence := range []string{
		"Package 0193c1a2-0000-7000-8000-0000000000aa of the installation example, made 2026-12-14T18:00:00.000Z",
		"Asked for: the whole evidence chain",
		"checkpoints: 3, the last one over 20 entries",
		"entries: 20, numbers 0 to 19, none left out between them",
		"existed at the last time stamp: 15 entries",
		"the entries from number 15 on have no time stamp in this package",
		"k13.checkpoint/post-quantum@1, ML-DSA-65, thumbprint ",
	} {
		if !strings.Contains(report, sentence) {
			t.Errorf("there is no %q in\n%s", sentence, report)
		}
	}
}

func TestWhatTheReaderDoesNotNameIsNotChecked(t *testing.T) {
	s := newSample(t)
	path, trust := written(t, s.lines()), s.trust()
	checked(t, incomplete, "who has signed. The keys come from the package itself", append(trust[2:], path)...)
	checked(t, incomplete, "2 time stamps. No certificate was named that counts for them", append(trust[:2], path)...)
	checked(t, incomplete, "NOT COMPLETELY CHECKED", path)
}

func TestTheArchiveIsReadAsItIs(t *testing.T) {
	s := newSample(t)
	lines := []byte(text(t, s.lines()))
	pack := func(names ...string) []byte {
		var packed bytes.Buffer
		archive := zip.NewWriter(&packed)
		for _, name := range names {
			part, err := archive.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := part.Write(lines); err != nil {
				t.Fatal(err)
			}
		}
		if err := archive.Close(); err != nil {
			t.Fatal(err)
		}
		return packed.Bytes()
	}
	whole := pack("README.txt", "package.jsonl")
	checked(t, valid, "\nVALID.", append(s.trust(), file(t, "whole.zip", whole))...)

	damaged := bytes.ReplaceAll(whole, []byte("internal"), []byte("internel"))
	checked(t, notValid, "it was changed", append(s.trust(), file(t, "changed.zip", damaged))...)

	checked(t, notStarted, "instead of one", file(t, "two.zip", pack("package.jsonl", "package.jsonl")))
	checked(t, notStarted, "instead of one", file(t, "none.zip", pack("README.txt")))
	checked(t, notStarted, "open the package", file(t, "cut.zip", whole[:len(whole)/2]))
}

func TestTheCommandLineHasToBeUnderstood(t *testing.T) {
	s := newSample(t)
	path, trust := written(t, s.lines()), s.trust()
	help := checked(t, valid, "-authorities file", "-help")
	if !strings.Contains(help, "k13-verifier [options] <package>") {
		t.Errorf("help\n%s", help)
	}
	for sentence, arguments := range map[string][]string{
		"name one package":              {},
		"open the package":              {path + ".gone"},
		"read a file":                   {"-keys", path + ".gone", path},
		"the key set has no key":        {"-keys", file(t, "keys.json", []byte(`{"keys":[]}`)), path},
		"there is no certificate":       {"-authorities", trust[1], path},
		"flag provided but not defined": {"-trust-me", path},
	} {
		checked(t, notStarted, sentence, arguments...)
	}
}

func TestLinesThatNobodyUnderstandsEndTheCheck(t *testing.T) {
	lines := newSample(t).lines()
	first, rest := lines[:1:1], lines[1:]
	for name, each := range map[string]struct {
		text, sentence string
	}{
		"no line":            {"", "the package is empty"},
		"no JSON":            {"What a day\n", "line 1 is not valid JSON"},
		"two meanings":       {`{"end": {"checkpoints": 0, "entries": 0}, "end": null}`, "line 1 is not valid JSON"},
		"another form":       {`{"package": {"contract": "k13.other.v1"}}`, "line 1 does not match the contract"},
		"too long":           {strings.Repeat(" ", 1<<20) + "{}", "line 1 cannot be read"},
		"no beginning":       {text(t, rest), "has to say what the package is about"},
		"two beginnings":     {text(t, append(first, lines...)), "has to say what the package is about"},
		"no end":             {text(t, lines[:len(lines)-1]), "the line that ends it is missing"},
		"more after the end": {text(t, append(lines, rest[0])), "there are lines after the end"},
		"a line is missing":  {text(t, append(first, lines[2:]...)), "lines are missing: the package had 3"},
	} {
		t.Run(name, func(t *testing.T) {
			checked(t, notValid, each.sentence, file(t, "package.jsonl", []byte(each.text)))
		})
	}
}

func TestAPackageOfOneRunShowsOnlyWhatItHas(t *testing.T) {
	s := newSample(t)
	s.selection = object{"run": "0193c1a2-0000-7000-8000-000000000000", "area": "sales"}
	lines := s.lines()
	path := written(t, counted(append(lines[:6], lines[9:]...)))
	report := checked(t, valid, "entries: 17, numbers 0 to 19, with others left out in 1 places",
		append(s.trust(), path)...)
	for _, sentence := range []string{
		"Asked for: run 0193c1a2-0000-7000-8000-000000000000, area sales",
		"whether there are more entries of this run or area",
	} {
		if !strings.Contains(report, sentence) {
			t.Errorf("there is no %q in\n%s", sentence, report)
		}
	}
}

func TestAPackageOfATimeHasNoGap(t *testing.T) {
	s := newSample(t)
	s.selection = object{"from": "2026-12-14T16:00:02.000Z", "to": "2026-12-14T17:00:00.000Z"}
	lines := s.lines()
	later := append(lines[:4:4], lines[6:]...)
	checked(t, valid, "entries: 18, numbers 2 to 19, none left out", append(s.trust(), written(t, counted(later)))...)
	hole := append(later[:6:6], later[7:]...)
	checked(t, notValid, "epoch 1: 1 entries are missing, from number 4 on",
		append(s.trust(), written(t, counted(hole)))...)
}

func TestPersonalPartsThatAreLeftOutAreNamed(t *testing.T) {
	s := newSample(t)
	first := s.epochs[0]
	first.change("h.approval", "k11", object{"result": "confirmed"}, object{"personal_parts": []object{{
		"ring": "k13.person/p-00000000000000000000000001/2026/standard", "key": "k13.person/p-1@1",
		"ciphertext": []byte("nobody can read this"), "wrapped_key": []byte("nor this"),
	}}})
	first.sign(true)
	lines := plain(t, s.lines())
	checked(t, valid, "\nVALID.", append(s.trust(), written(t, lines))...)

	line := lines[len(lines)-2]
	delete(line["entry"].(object), "personal_parts")
	checked(t, notValid, "epoch 1, entry 20: it was changed", append(s.trust(), written(t, lines))...)
	line["withheld"] = true
	checked(t, incomplete, "epoch 1: whether 1 entries are unchanged. Their personal parts are left out",
		append(s.trust(), written(t, lines))...)
}

func TestTimesWithoutATimeStampAreNamed(t *testing.T) {
	s := newSample(t)
	first := s.epochs[0]
	began := object{"from": "2026-12-14T16:00:00.000Z", "reason": "provider_outage"}
	first.add("system.timestamp.gap", "k13-checkpoint", began)
	first.add("system.timestamp.gap", "k13-checkpoint", object{
		"from": "2026-12-14T16:00:00.000Z", "to": "2026-12-14T16:40:00.000Z", "reason": "provider_outage",
	})
	first.add("system.timestamp.gap", "k13-checkpoint", object{"from": "2026-12-14T17:00:00.000Z", "reason": "offline"})
	first.sign(true)
	report := checked(t, valid,
		"no time stamps from 2026-12-14T16:00:00.000Z to 2026-12-14T16:40:00.000Z (provider_outage)",
		append(s.trust(), written(t, s.lines()))...)
	if !strings.Contains(report, "no time stamps since 2026-12-14T17:00:00.000Z, without an end in this package") {
		t.Errorf("the open one is not named:\n%s", report)
	}
}
