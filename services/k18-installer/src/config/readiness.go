// What the command line says for the readiness check.

package config

import (
	"flag"
	"fmt"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/services/k18-installer/src/domain/readiness"
)

// checker is the name in the certificate of the check (K22 LLD 3).
const checker = "k18-installer"

// Readiness is what the check needs to know.
type Readiness struct {
	Access
	// Confirmed says where the records are of the items that people have confirmed.
	Confirmed map[readiness.ID]string
	// Report is the path of a new file for the document; without one there is only the text.
	Report string
}

// usage says what the command does.
func (r *Readiness) usage() string {
	return `mycelvion-installer readiness [options] <installation>

Checks whether an installation has everything it needs. It repairs nothing. The certificate of the
check has the name k18-installer.

`
}

// options adds the options, which write what they say into the configuration.
func (r *Readiness) options(flags *flag.FlagSet) {
	r.files(flags)
	flags.Func("confirm", "`item=record`: a person confirms an item that no program can see ("+byPeople()+"),\n"+
		"and says where the record is; may be named several times", r.confirm)
	flags.StringVar(&r.Report, "report", "", "new `file` for the report as a document (k18.readiness.v1)")
}

// confirm reads what a person has confirmed.
func (r *Readiness) confirm(text string) error {
	id, record, _ := strings.Cut(text, "=")
	if !slices.Contains(readiness.ByPeople(), readiness.ID(id)) {
		return fmt.Errorf("a person confirms only these items: %s", byPeople())
	}
	if record = strings.TrimSpace(record); record == "" {
		return fmt.Errorf("say where the record for %s is", id)
	}
	r.Confirmed[readiness.ID(id)] = record
	return nil
}

// byPeople names the items that a person confirms.
func byPeople() string {
	items := readiness.ByPeople()
	names := make([]string, len(items))
	for index, each := range items {
		names[index] = string(each)
	}
	return strings.Join(names, ", ")
}

// complete reads the file about the installation and checks that the check can get its certificate.
func (r *Readiness) complete(arguments []string) error {
	return r.read(arguments, checker)
}
