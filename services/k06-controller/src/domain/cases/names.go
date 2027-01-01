// The IDs under which an agent knows the passages of its case.

package cases

import (
	"crypto/sha256"
	"encoding/hex"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// nameOf returns the ID of a passage in a test. Passages have names of their own in a case; the agent sees IDs
// like those of K09. The same passage has the same one in the whole test, and another one in every other test.
func nameOf(test wire.ID, passage string) wire.ID {
	sum := sha256.Sum256([]byte(string(test) + "/" + passage))
	// The members of a UUIDv7: 48 bits of time, here that of the test, then the version, and the variant.
	octets := sum[:16]
	octets[6], octets[8] = 0x70|octets[6]&0x0f, 0x80|octets[8]&0x3f
	text := hex.EncodeToString(octets)
	return test[:13] + wire.ID("-"+text[12:16]+"-"+text[16:20]+"-"+text[20:])
}
