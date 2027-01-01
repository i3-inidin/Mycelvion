// What the preparation of an installation says to people.

package api

import (
	"fmt"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-installation"
)

// Occasion says what was prepared, when and with what. Whoever keeps the text finds out later what it was about.
type Occasion struct {
	// Title names the work and the installation.
	Title   string
	Started time.Time
	// Program is the version of this program, which is that of the release, and Package the directory with the
	// descriptions.
	Program, Package string
	// Servers say who was asked, and at which address.
	Servers []string
}

// Preparation returns what was made and found as a text. An item without a state counts as unknown.
func Preparation(occasion Occasion, items []installation.Item) string {
	var text strings.Builder
	fmt.Fprintf(&text, "%s\n%s, program %s, package %s\n", occasion.Title,
		occasion.Started.UTC().Format(time.RFC3339), occasion.Program, occasion.Package)
	for _, each := range occasion.Servers {
		fmt.Fprintf(&text, "With %s\n", each)
	}
	text.WriteString("\n")
	made, right, different, unknown := 0, 0, 0, 0
	for _, item := range items {
		switch item.State {
		case installation.Made:
			made++
		case installation.Right:
			right++
		case installation.Different:
			different++
		default:
			unknown++
			item.State = installation.Unknown
		}
		fmt.Fprintf(&text, "%-9s  %s\n", item.State, item.Name)
		for _, difference := range item.Differences {
			fmt.Fprintf(&text, "           %s\n", difference)
		}
	}
	fmt.Fprintf(&text, "\nMade: %d. Right: %d. Different: %d.", made, right, different)
	if unknown > 0 {
		fmt.Fprintf(&text, " Unknown: %d.", unknown)
	}
	text.WriteString("\n")
	if different > 0 {
		text.WriteString("What is different was left as it is. Somebody has to decide what is right.\n")
	}
	if unknown > 0 {
		text.WriteString("What is unknown could not be checked. The error names the cause.\n")
	}
	return text.String()
}
