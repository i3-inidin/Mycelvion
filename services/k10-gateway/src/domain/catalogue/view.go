// The catalogue as a call sees it.

package catalogue

// View is the catalogue at one moment, with the rules of one area. A call is routed by one view from
// its beginning to its end.
type View struct {
	Providers []Provider
	Models    []Model
	Rules     Rules
}
