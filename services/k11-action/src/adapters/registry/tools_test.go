package registry_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/neighbourstest"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/registry"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/installation"
)

// stage is K04 with what K11 knows about it.
type stage struct {
	t      *testing.T
	kernel *trusttest.Kernel
	k04    *neighbourstest.Registry
	tools  *registry.Tools
}

// open starts K04 with a mail gateway.
func open(t *testing.T) *stage {
	t.Helper()
	made := &stage{t: t, kernel: trusttest.New(t)}
	made.k04 = neighbourstest.NewRegistry(t, made.kernel)
	made.k04.Admit(neighbourstest.MailGateway(neighbourstest.Area))
	calls := made.kernel.Client("k11", registry.Provider(made.k04.Address), nil)
	made.tools = registry.New(calls, servicetest.Catalogue(t, "k11"))
	return made
}

// ask asks for a tool and returns the answer with the code of the error.
func (s *stage) ask(tool, version string, area wire.Area) (installation.Admission, string) {
	s.t.Helper()
	found, err := s.tools.Admission(servicetest.Run(s.t), tool, version, area)
	if err == nil {
		return found, ""
	}
	failure, known := problem.As(err)
	if !known {
		s.t.Fatal(err)
	}
	return found, failure.Code
}

// admitted asks for the mail gateway and reports whether it is admitted.
func (s *stage) admitted() bool {
	s.t.Helper()
	found, code := s.ask("mail-gateway", "1.4.0", neighbourstest.Area)
	if code != "" {
		s.t.Fatal(code)
	}
	return found.Admitted
}

func TestAnAdmissionComesWithItsManifest(t *testing.T) {
	s := open(t)
	for range 2 {
		found, code := s.ask("mail-gateway", "1.4.0", neighbourstest.Area)
		if code != "" || !found.Admitted || found.Autonomy != installation.Supervised ||
			!slices.Equal(found.ActionTypes, []string{"mail.send"}) {
			t.Fatalf("%+v, %s", found, code)
		}
		if manifest := found.Manifest; manifest.Guarded || manifest.Protocol != "smtp" || manifest.Class != "B" ||
			manifest.Outcome.Guarantee != installation.Verifiable || !manifest.Offers("mail.send") {
			t.Errorf("manifest %+v", manifest)
		}
	}
	if s.k04.Asked("checkAdmission") != 1 || s.k04.Asked("getVersion") != 1 {
		t.Errorf("K04 was asked %d times, and %d times for the manifest",
			s.k04.Asked("checkAdmission"), s.k04.Asked("getVersion"))
	}
}

func TestAnAdmissionIsForOneVersionInOneArea(t *testing.T) {
	s := open(t)
	for _, each := range []struct {
		tool, version string
		area          wire.Area
	}{
		{"mail-gateway", "1.4.1", neighbourstest.Area}, {"mail-gateway", "1.4.0", "sales"},
		{"erp-payments", "3.2.0", "default"},
	} {
		if found, code := s.ask(each.tool, each.version, each.area); found.Admitted || code != "" {
			t.Errorf("%+v: %+v, %s", each, found, code)
		}
	}
}

func TestAFailureOfK04IsNotKept(t *testing.T) {
	s := open(t)
	for _, operation := range []string{"checkAdmission", "getVersion"} {
		s.k04.Fail(operation, "halted.provider")
		found, code := s.ask("mail-gateway", "1.4.0", neighbourstest.Area)
		if found.Admitted || code != "k11.halted.provider" {
			t.Errorf("%s: %+v, %s", operation, found, code)
		}
		s.k04.Fail(operation, "")
	}
	if !s.admitted() {
		t.Error("the tool is not admitted after K04 has come back")
	}
}

func TestAnotherManifestThanTheAdmittedOneIsNotUsed(t *testing.T) {
	s := open(t)
	other := neighbourstest.MailGateway(neighbourstest.Area).Manifest
	other["endpoint"] = "smtp://elsewhere.example.com:465"
	s.k04.Swap(other)
	if found, code := s.ask("mail-gateway", "1.4.0", neighbourstest.Area); found.Admitted ||
		code != "k11.internal.bad_response" {
		t.Errorf("%+v, %s", found, code)
	}
}

func TestAnEventEndsAnAnswer(t *testing.T) {
	s := open(t)
	watched := []transport.Follow{{Provider: registry.Events, Subject: "mycelvion.k04.admissions"},
		{Provider: registry.Events, Subject: "mycelvion.k04.entries"}}
	carrier := eventstest.Start(t, s.kernel.Installation,
		transport.Unit{Workload: "k11", Watches: watched}, transport.Unit{Workload: "k04", Publishes: registry.Events})
	watch := func(_ context.Context, base *unit.Base) error {
		bus, err := events.Connect(base, nil)
		if err != nil {
			return err
		}
		return s.tools.Watch(bus)
	}
	if _, err := unittest.Run(t, s.kernel.Installation, "k11", carrier.Settings(), watch); err != nil {
		t.Fatal(err)
	}
	if !s.admitted() {
		t.Fatal("the tool is not admitted")
	}
	// The unit may still be connecting, so K04 says it until K11 has heard it.
	for end := time.Now().Add(20 * time.Second); s.admitted(); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("K11 has not heard that the admission has ended")
		}
		s.k04.Revoke(carrier, "mail-gateway")
	}
}
