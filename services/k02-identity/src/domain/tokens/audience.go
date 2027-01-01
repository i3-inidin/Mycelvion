// Which component gets tokens for which others (contract k02.configuration.v1, audiences).

package tokens

import "slices"

// Audiences has the components that each one gets tokens for, by the name in its certificate. One that is missing
// gets none.
type Audiences map[string][]string

// permit returns a refusal when a holder has no business with the audience of its request.
func (a Audiences) permit(request Request) error {
	if slices.Contains(a[request.Holder.Name], request.Audience) {
		return nil
	}
	return refuse(invalidTarget, OtherAudience, nil)
}

// permitSession does the same for the holder of a session. The first token of a session is made out to the holder, so
// it can always get the next one for itself.
func (a Audiences) permitSession(request Request) error {
	if request.Audience == request.Holder.Component() {
		return nil
	}
	return a.permit(request)
}
