// Tests of the review dates of legal holds (K17 LLD 3.1).

package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// reviewed is the event about the outcome of a review.
func (h hold) reviewed(result string) string {
	return fmt.Sprintf(`k17.legal-hold.reviewed {"area":"default","hold":%q,"result":%q}`, h.ID, result)
}

// A hold whose review date has passed stays in force. Everybody hears of it once, and the health report
// says it until somebody has decided. Others hear of the decision too.
func TestReviewsAreAnnouncedOnce(t *testing.T) {
	s := start(t)
	made := s.propose(mia)
	s.decided(lars, made.ID, "confirm", "active")
	s.propose(mats)
	s.notice("legal holds to review", false)
	s.pass(200 * 24 * time.Hour)
	due := func(at wire.Timestamp) string {
		return fmt.Sprintf(`k17.legal-hold.review-due {"area":"default","due":%q,"hold":%q}`, at.String(), made.ID)
	}
	s.expect(due(made.ReviewDue))
	s.notice("legal holds to review: 1", true)
	if s.kept("k16", mia) == "" {
		t.Error("the hold keeps nothing any more")
	}
	s.decided(lena, made.ID, "propose_release", "release_proposed")
	after := s.decided(lars, made.ID, "reject", "active")
	s.notice("legal holds to review", false)
	s.pass(200 * 24 * time.Hour)
	s.expect(due(made.ReviewDue), made.reviewed("kept"), due(after.ReviewDue))
	s.decided(lena, made.ID, "propose_release", "release_proposed")
	s.decided(lars, made.ID, "confirm_release", "released")
	s.expect(due(made.ReviewDue), made.reviewed("kept"), due(after.ReviewDue), made.reviewed("released"))
}
