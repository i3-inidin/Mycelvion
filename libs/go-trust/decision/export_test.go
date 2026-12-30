// What tests need to see from inside the package.

package decision

import "time"

// SetClock gives the client a clock of the test.
func (c *Client) SetClock(now func() time.Time) { c.now = now }
