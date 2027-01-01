// What a preparation says about each thing that the units need.

package installation

import "github.com/i3-inidin/Mycelvion/libs/go-events/transport"

// Item is something that the units need, after it was prepared: a stream, a consumer, a login or a database.
type Item = transport.Item

// The states of an item: it was missing and is there now, it was there as it has to be, it was there in another
// way and still is, or nobody could find out.
const (
	Made      = transport.Made
	Right     = transport.Right
	Different = transport.Different
	Unknown   = transport.Unknown
)
