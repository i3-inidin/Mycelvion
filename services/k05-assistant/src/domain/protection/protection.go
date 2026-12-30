// Package protection says which data class a question has, with everything that goes into its answer. The
// class decides which models may see it (K05 LLD 2.1; K10 LLD 3).
package protection

import (
	"errors"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/catalogue"
)

// Classes has the current data classes (K03).
type Classes interface {
	Catalogue() (*catalogue.Catalogue, error)
}

// Highest returns the class that needs the most protection. A class that the catalogue does not have is an
// error: nobody can say how to protect it.
func Highest(current *catalogue.Catalogue, ids ...string) (catalogue.Class, error) {
	highest := catalogue.Class{Rank: -1}
	for _, id := range ids {
		class, known := current.Class(id)
		if !known {
			return catalogue.Class{}, fmt.Errorf("the catalogue has no data class %.64q", id)
		}
		if class.Rank > highest.Rank {
			highest = class
		}
	}
	if highest.Rank < 0 {
		return catalogue.Class{}, errors.New("no data class to choose from")
	}
	return highest, nil
}
