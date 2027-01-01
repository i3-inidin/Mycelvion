// What the server has although no unit needs it.

package transport

import (
	"context"
	"fmt"
	"slices"
)

// nobody is what is said about a stream or a consumer that the units do not need.
const nobody = "no unit of this release needs it"

// unneeded names the streams and consumers that no unit needs: those of an older release, and those that
// somebody has made by hand. It comes last, when the items have everything that the units do need.
func (p *preparation) unneeded(ctx context.Context) error {
	needed := map[string]bool{}
	for _, item := range p.items {
		needed[item.Name] = true
	}
	components, err := collected(p.server.StreamNames(ctx))
	if err != nil {
		return fmt.Errorf("list the streams: %w", err)
	}
	for _, component := range components {
		if !needed[streamName(component)] {
			p.compared(streamName(component), []string{nobody})
			continue
		}
		stream, err := p.server.Stream(ctx, component)
		if err != nil {
			return fmt.Errorf("%s: %w", streamName(component), err)
		}
		consumers, err := collected(stream.ConsumerNames(ctx))
		if err != nil {
			return fmt.Errorf("list the consumers of stream %s: %w", component, err)
		}
		for _, each := range consumers {
			if name := consumerName(each, component); !needed[name] {
				p.compared(name, []string{nobody})
			}
		}
	}
	return nil
}

// streamName is the name of the stream of a component among the items.
func streamName(component string) string { return "stream " + component }

// consumerName is the name of a consumer among the items.
func consumerName(durable, component string) string {
	return "consumer " + durable + " of stream " + component
}

// names is a list that the server sends page by page.
type names interface {
	Name() <-chan string
	Err() error
}

// collected returns a whole list, in the order of the alphabet.
func collected(list names) ([]string, error) {
	var all []string
	for each := range list.Name() {
		all = append(all, each)
	}
	slices.Sort(all)
	return all, list.Err()
}
