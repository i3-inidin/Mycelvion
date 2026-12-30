// Findings of K15 about what a released halt was for (K14 LLD 3.4).

package watch

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// Finding is an anomaly that K15 has found in what an agent, a tool, an action type or a component does.
type Finding struct {
	Dimension string
	Subject   string
	Found     wire.Timestamp
}

// Return brings the halts back that a finding disturbs in their observation.
func Return(ctx context.Context, node Node, finding Finding) error {
	observes := false
	if err := node.Read(ctx, func(book *halts.Book) { observes = book.Observes() }); err != nil || !observes {
		return err
	}
	_, err := node.Propose(ctx, halts.Command{Anomaly: &halts.Anomaly{
		Found: finding.Found, Scope: halts.Scope(finding.Dimension), Subject: finding.Subject, Origin: origin(),
	}})
	return err
}
