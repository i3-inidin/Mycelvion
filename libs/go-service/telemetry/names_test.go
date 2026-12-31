// Test that the names of the code are those of the contract.

package telemetry

import (
	"maps"
	"slices"
	"testing"
)

func TestTheNamesAreThoseOfTheContract(t *testing.T) {
	constants := []Name{
		Operation, Caller, Provider, Code, Alert, Origin, Run, Kind, Outcome, Subject, Purpose, Area, Agent,
		Tool, ActionType, Model, TaskType, QuestionClass, DataClass, TestSet,
	}
	named := slices.DeleteFunc(slices.Sorted(maps.Keys(list)), func(name Name) bool { return list[name] == "logs" })
	if slices.Sort(constants); !slices.Equal(constants, named) {
		t.Errorf("the code has %q, the contract %q", constants, named)
	}
	said := New(Source{}).source
	for index, each := range declared.Sender {
		if len(said) != len(declared.Sender) || said[index].Name != each.Name {
			t.Fatalf("a report says %+v about its sender, the contract %+v", said, declared.Sender)
		}
	}
	if !inLogs(leftOut) || !inLogs("run") || inLogs("question") || !inMeasurements([]Name{Operation, Outcome}) ||
		inMeasurements([]Name{Run}) || inMeasurements([]Name{"error"}) {
		t.Error("the list does not say what the contract says")
	}
}
