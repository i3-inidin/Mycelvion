package stamps_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/domain/stamps"
)

// soon is the time until the next look of a stamper. A test does something in between them.
const between, soon = 2 * time.Second, 5 * time.Second

func TestTheLastCheckpointGetsATimeStampEvery15Minutes(t *testing.T) {
	run(t, func(of *stage) {
		stamper, end := of.start()
		defer end()
		time.Sleep(between)
		for range 60 {
			of.sign(1)
			time.Sleep(time.Minute)
		}
		of.expect("stamp 1/1", "stamp 1/16", "stamp 1/31", "stamp 1/46")
		_, kept, heard := of.seen()
		last, gap := stamper.Report()
		came := kept[3].Received.Sub(of.begin)
		if came != 45*time.Minute+soon || last.Time != kept[3].Time || gap != nil {
			t.Errorf("the last time stamp came after %s; the stamper says %s and a gap %v", came, last.Time, gap)
		}
		event := fmt.Sprintf(`k13.timestamp.received {"epoch":1,"size":46,"provider":"authority",`+
			`"time":%q,"added_later":false}`, last.Time)
		if len(heard) != 4 || heard[3] != event {
			t.Errorf("heard %q", heard)
		}
	})
}

func TestACheckpointGetsOneTimeStamp(t *testing.T) {
	run(t, func(of *stage) {
		stamper, end := of.start()
		defer end()
		time.Sleep(time.Hour)
		last, _ := stamper.Report()
		if asked, _, _ := of.seen(); asked != 0 || stamper.Fault() != nil || !last.Time.IsZero() {
			t.Errorf("asked %d times without a checkpoint, fault %v", asked, stamper.Fault())
		}
		of.sign(1)
		time.Sleep(24 * time.Hour)
		of.expect("stamp 1/1")
		if asked, _, _ := of.seen(); asked != 1 {
			t.Errorf("asked %d times", asked)
		}
	})
}

func TestTheFirstCheckpointOfAnEpochDoesNotWait(t *testing.T) {
	run(t, func(of *stage) {
		_, end := of.start()
		defer end()
		time.Sleep(between)
		of.sign(1)
		of.sign(1)
		time.Sleep(soon)
		of.expect("stamp 1/2")
		of.sign(1)
		time.Sleep(soon)
		of.expect("stamp 1/2")
		of.sign(2)
		time.Sleep(soon)
		of.expect("stamp 1/2", "stamp 2/1")
	})
}

// The checkpoints after the last time stamp are those of the epoch that has ended.
func TestTheTimeOfARestoreIsAGap(t *testing.T) {
	run(t, func(of *stage) {
		of.sign(1)
		_, end := of.start()
		time.Sleep(between)
		of.sign(1)
		time.Sleep(soon)
		end()
		time.Sleep(time.Hour)
		of.sign(2)
		_, end = of.start()
		defer end()
		time.Sleep(between)
		of.expect("stamp 1/1", "stamp 2/1", "gap 2s 1h0m7s offline")
	})
}

// A checkpoint is signed every minute, and from the beginning the authority gives no time stamp.
func TestAMissingTimeStampIsAGap(t *testing.T) {
	for reason, failure := range map[string]error{
		"offline": errDown, "provider_outage": fmt.Errorf("%w: busy", stamps.ErrOutage),
	} {
		run(t, func(of *stage) {
			stamper, end := of.start()
			defer end()
			grow := func(minutes int) {
				for range minutes {
					of.sign(1)
					time.Sleep(time.Minute)
				}
			}
			of.fail("authority", failure)
			time.Sleep(between)
			grow(17)
			of.expect()
			if asked, _, _ := of.seen(); asked != 17 || stamper.Fault() == nil {
				t.Errorf("asked %d times in 17 minutes, fault %v", asked, stamper.Fault())
			}
			if _, gap := stamper.Report(); gap != nil {
				t.Errorf("a gap since %s after 17 minutes", gap.From)
			}
			grow(10)
			of.expect("gap 2s open " + reason)
			if _, gap := stamper.Report(); gap == nil || gap.From.Sub(of.begin) != between {
				t.Errorf("the stamper says the gap %v", gap)
			}
			of.fail("authority", nil)
			grow(1)
			of.expect("gap 2s open "+reason, "stamp 1/28", "gap 2s 27m5s "+reason)
			_, _, heard := of.seen()
			if len(heard) != 1 || !strings.HasSuffix(heard[0], `"added_later":true}`) || stamper.Fault() != nil {
				t.Errorf("heard %q, fault %v", heard, stamper.Fault())
			}
			if _, gap := stamper.Report(); gap != nil {
				t.Errorf("the gap since %s has not ended", gap.From)
			}
			grow(30)
			of.expect("gap 2s open "+reason, "stamp 1/28", "gap 2s 27m5s "+reason, "stamp 1/43", "stamp 1/58")
		})
	}
}

func TestAGapOutlivesTheStamper(t *testing.T) {
	run(t, func(of *stage) {
		of.fail("authority", errDown)
		of.sign(1)
		_, end := of.start()
		time.Sleep(20*time.Minute + between)
		end()
		of.expect("gap 0s open offline")
		_, end = of.start()
		defer end()
		time.Sleep(20*time.Minute + between)
		of.fail("authority", nil)
		time.Sleep(time.Minute)
		of.expect("gap 0s open offline", "stamp 1/1", "gap 0s 41m2s offline")
	})
}

func TestTheTimeWithoutAStamperIsAGap(t *testing.T) {
	run(t, func(of *stage) {
		of.sign(1)
		time.Sleep(18 * time.Minute)
		_, end := of.start()
		defer end()
		time.Sleep(between)
		of.expect("stamp 1/1", "gap 0s 18m0s offline")
	})
}

func TestAShortFailureIsNoGap(t *testing.T) {
	run(t, func(of *stage) {
		of.fail("authority", errDown)
		of.sign(1)
		_, end := of.start()
		defer end()
		time.Sleep(16*time.Minute + between)
		of.fail("authority", nil)
		time.Sleep(time.Minute)
		of.expect("stamp 1/1")
	})
}

func TestAGapIsWrittenDownAsSoonAsThatWorks(t *testing.T) {
	run(t, func(of *stage) {
		of.fail("authority", errDown)
		of.fail("begin", errDown)
		of.sign(1)
		_, end := of.start()
		defer end()
		time.Sleep(30*time.Minute + between)
		of.expect()
		of.fail("begin", nil)
		time.Sleep(time.Minute)
		of.expect("gap 0s open offline")
	})
}

func TestTwoStampersKeepOneTimeStamp(t *testing.T) {
	run(t, func(of *stage) {
		of.sign(1)
		for range 2 {
			_, end := of.start()
			defer end()
		}
		time.Sleep(time.Hour)
		of.expect("stamp 1/1")
		if _, _, heard := of.seen(); len(heard) != 1 {
			t.Errorf("heard %q", heard)
		}
	})
}

func TestATimeStampCountsWhenItIsKept(t *testing.T) {
	run(t, func(of *stage) {
		of.fail("state", errDown)
		of.sign(1)
		stamper, end := of.start()
		defer end()
		time.Sleep(time.Hour + between)
		if asked, _, _ := of.seen(); asked != 0 || stamper.Fault() == nil {
			t.Errorf("asked %d times although nobody knows for what, fault %v", asked, stamper.Fault())
		}
		of.fail("state", nil)
		of.fail("add", errDown)
		time.Sleep(10 * time.Minute)
		if asked, _, heard := of.seen(); asked != 10 || len(heard) != 0 || stamper.Fault() == nil {
			t.Errorf("asked %d times in 10 minutes, heard %q, fault %v", asked, heard, stamper.Fault())
		}
		of.fail("add", nil)
		time.Sleep(time.Minute)
		of.expect("stamp 1/1", "gap 0s 1h10m5s offline")
		if err := stamper.Fault(); err != nil {
			t.Error(err)
		}
	})
}

func TestAnEventThatGetsLostChangesNothing(t *testing.T) {
	run(t, func(of *stage) {
		of.fail("publish", errDown)
		of.sign(1)
		stamper, end := of.start()
		defer end()
		time.Sleep(time.Hour)
		of.expect("stamp 1/1")
		if asked, _, _ := of.seen(); asked != 1 || stamper.Fault() != nil {
			t.Errorf("asked %d times, fault %v", asked, stamper.Fault())
		}
	})
}
