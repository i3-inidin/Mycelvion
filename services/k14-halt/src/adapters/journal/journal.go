// Package journal writes the entries of K14 into the evidence chain of K13 (K14 LLD 3.7).
package journal

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/deliver"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// At returns how entries get into the chain of K13: each under its own key and for whoever is behind it.
func At(chain *evidence.Writer) deliver.Write {
	return func(ctx context.Context, entries []halts.Entry) error {
		written := make([]evidence.Entry, len(entries))
		for index, entry := range entries {
			kind, fields := entry.Content()
			written[index] = evidence.Entry{Type: kind, Key: entry.Key, Fields: fields, Principal: entry.Principal}
		}
		_, err := chain.WriteAll(ctx, written)
		return err
	}
}
