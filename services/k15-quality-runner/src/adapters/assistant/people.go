// Tokens of the test people.

package assistant

import (
	"context"
	"errors"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

// Nobody stands for the test people as long as K02 has no tokens for them (K15 LLD, L15-5). Nobody can
// ask then, and every run ends with this reason. It implements client.Tokens.
type Nobody struct {
	// Catalogue has the errors of the unit.
	Catalogue *problem.Catalogue
}

// Token implements client.Tokens.
func (n Nobody) Token(context.Context, callctx.Call, string) (string, *jose.LocalSigner, error) {
	return "", nil, n.Catalogue.New("unavailable.not_built",
		problem.WithCause(errors.New("K02 gives out no tokens for test people yet")))
}
