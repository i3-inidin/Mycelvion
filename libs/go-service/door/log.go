// A log without network addresses. net/http names the address of the other side in every error of a
// connection, and at a door that is the device of a person.

package door

import (
	"context"
	"log/slog"
	"net/netip"
	"regexp"
	"strings"
)

// addressLike finds what can be a network address: IPv4 or IPv6, with a zone or a port.
var addressLike = regexp.MustCompile(`\[?[0-9A-Fa-f:.]+(%[0-9A-Za-z_-]+)?\]?(:[0-9]+)?`)

// withoutAddresses replaces every network address in a text.
func withoutAddresses(text string) string {
	return addressLike.ReplaceAllStringFunc(text, func(found string) string {
		// A colon or a full stop at the end belongs to the sentence.
		bare := strings.TrimRight(found, ":.")
		_, withPort := netip.ParseAddrPort(bare)
		_, alone := netip.ParseAddr(strings.Trim(bare, "[]"))
		if withPort != nil && alone != nil {
			return found
		}
		return "[address]" + found[len(bare):]
	})
}

// discreet passes on what is logged without the network addresses in it.
type discreet struct{ slog.Handler }

// Handle implements slog.Handler.
func (d discreet) Handle(ctx context.Context, record slog.Record) error {
	passed := slog.NewRecord(record.Time, record.Level, record.Message, record.PC)
	record.Attrs(func(each slog.Attr) bool {
		passed.AddAttrs(covered(each))
		return true
	})
	return d.Handler.Handle(ctx, passed)
}

// WithAttrs implements slog.Handler.
func (d discreet) WithAttrs(given []slog.Attr) slog.Handler {
	return discreet{d.Handler.WithAttrs(allCovered(given))}
}

// WithGroup implements slog.Handler.
func (d discreet) WithGroup(name string) slog.Handler {
	return discreet{d.Handler.WithGroup(name)}
}

// allCovered returns attributes without network addresses.
func allCovered(given []slog.Attr) []slog.Attr {
	kept := make([]slog.Attr, len(given))
	for index, each := range given {
		kept[index] = covered(each)
	}
	return kept
}

// covered returns an attribute without network addresses.
func covered(given slog.Attr) slog.Attr {
	value := given.Value.Resolve()
	switch value.Kind() {
	case slog.KindString:
		value = slog.StringValue(withoutAddresses(value.String()))
	case slog.KindGroup:
		value = slog.GroupValue(allCovered(value.Group())...)
	case slog.KindAny:
		if failure, isError := value.Any().(error); isError {
			value = slog.StringValue(withoutAddresses(failure.Error()))
		}
	}
	return slog.Attr{Key: given.Key, Value: value}
}
