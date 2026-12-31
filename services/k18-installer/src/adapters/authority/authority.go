// Package authority says what is wrong with K22 when the check gets no certificate there.
package authority

import (
	"errors"
	"net/url"

	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/services/k18-installer/src/domain/readiness"
)

// Workload is the name in the certificate of K22.
const Workload = "k22"

// Explain returns what a failed enrolment of the check says about the installation. It returns false if the
// reason lies with the check itself, e.g. with a file that cannot be written.
func Explain(err error) (readiness.ByItem, bool) {
	var fault readiness.Finding
	var unreachable *url.Error
	switch {
	case errors.Is(err, identity.ErrBundle):
		fault = readiness.Wrong(Workload, "Its trust bundle does not fit the bundle key that the check was given. "+
			"Either this is not the key of the installation, or somebody else answers at the address.", err)
	case errors.As(err, &unreachable):
		fault = readiness.Wrong(Workload, "It could not be reached, or it did not prove its name. "+
			"Without it no unit gets a certificate.", err)
	case errors.Is(err, identity.ErrAuthority):
		fault = readiness.Unseen(Workload, "It answers, but it gave the check no certificate.", err)
	default:
		return nil, false
	}
	return readiness.ByItem{readiness.Units: {
		fault,
		readiness.Unseen("", "The check has no certificate, so it could not look at the other units.", nil),
	}}, true
}
