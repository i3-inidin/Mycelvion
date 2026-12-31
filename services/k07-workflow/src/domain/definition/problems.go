// What is wrong with a definition, and where.

package definition

import (
	"fmt"
	"strings"
)

// told bounds how many problems the text of an error lists.
const told = 20

// Problem is one thing that is wrong with a definition.
type Problem struct {
	// Place is the JSON pointer of the member, or the line of a text that cannot be read.
	Place string
	What  string
}

// Problems is the error about a definition that fails its checks. It says to the author what to change.
type Problems []Problem

// Error implements error.
func (p Problems) Error() string {
	words := make([]string, 0, told+1)
	for _, problem := range p[:min(len(p), told)] {
		words = append(words, problem.Place+": "+problem.What)
	}
	if more := len(p) - told; more > 0 {
		words = append(words, fmt.Sprintf("and %d more", more))
	}
	return strings.Join(words, "; ")
}

// add puts a problem on the list.
func (p *Problems) add(place, what string) {
	*p = append(*p, Problem{Place: place, What: what})
}
