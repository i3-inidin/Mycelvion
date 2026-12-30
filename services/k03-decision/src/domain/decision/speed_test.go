// Measures what a decision costs without the network (K03 LLD 8).

package decision

import (
	"strconv"
	"testing"
)

func BenchmarkDecision(b *testing.B) {
	for _, count := range []int{1, 200, 1000} {
		b.Run(strconv.Itoa(count), func(b *testing.B) {
			world := newWorld(b)
			resources := make([]Resource, count)
			for index := range resources {
				resources[index] = document("doc-" + strconv.Itoa(index))
			}
			call, question := callOf(anna), reading(resources...)
			for b.Loop() {
				world.decide(call, question)
				world.recorded, world.asked, world.halts = nil, nil, nil
			}
		})
	}
}
