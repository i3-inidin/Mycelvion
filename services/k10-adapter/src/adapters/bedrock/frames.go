// Frames, in which the provider sends the events of an answer: two lengths and their check sum, headers,
// a document, and the check sum of all of it (application/vnd.amazon.eventstream).

package bedrock

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
)

const (
	// preludeLength is that of the two lengths and their check sum; sumLength is that of a check sum.
	preludeLength, sumLength = 12, 4
	// maxFrame bounds a frame. The events of an answer are small.
	maxFrame = 1 << 20

	// The types of header values that say their length themselves.
	typeBytes, typeString = 6, 7
)

var (
	errDamaged = errors.New("a frame of the answer is damaged")
	errLength  = errors.New("a frame of the answer has an impossible length")
)

// lengths are those of all other header values, by their type.
var lengths = map[byte]int{0: 0, 1: 0, 2: 1, 3: 2, 4: 4, 5: 8, 8: 8, 9: 16}

// frame is one message of the stream, with those of its headers that are texts.
type frame struct {
	headers map[string]string
	payload []byte
}

// readFrame reads the next frame. At the end of the stream the error is io.EOF. Of a frame that is cut off
// or whose sums are wrong nothing counts.
func readFrame(stream io.Reader) (frame, error) {
	prelude := make([]byte, preludeLength)
	if _, err := io.ReadFull(stream, prelude); err != nil {
		return frame{}, err
	}
	total, headers := binary.BigEndian.Uint32(prelude), binary.BigEndian.Uint32(prelude[4:])
	if binary.BigEndian.Uint32(prelude[8:]) != crc32.ChecksumIEEE(prelude[:8]) {
		return frame{}, errDamaged
	}
	if total > maxFrame || headers > maxFrame || total < preludeLength+headers+sumLength {
		return frame{}, errLength
	}
	rest := make([]byte, total-preludeLength)
	if _, err := io.ReadFull(stream, rest); err != nil {
		if errors.Is(err, io.EOF) {
			err = io.ErrUnexpectedEOF
		}
		return frame{}, fmt.Errorf("read a frame: %w", err)
	}
	content, sum := rest[:len(rest)-sumLength], rest[len(rest)-sumLength:]
	if crc32.Update(crc32.ChecksumIEEE(prelude), crc32.IEEETable, content) != binary.BigEndian.Uint32(sum) {
		return frame{}, errDamaged
	}
	named, err := readHeaders(content[:headers])
	if err != nil {
		return frame{}, err
	}
	return frame{named, content[headers:]}, nil
}

// readHeaders reads the headers of a frame: for each the length of its name, the name, the type of its value,
// for some types a length, and the value.
func readHeaders(encoded []byte) (map[string]string, error) {
	named, rest := map[string]string{}, reader{left: encoded}
	for len(rest.left) > 0 && !rest.short {
		name := rest.take(int(rest.one()))
		kind := rest.one()
		length, isFixed := lengths[kind]
		switch {
		case isFixed:
		case kind == typeBytes || kind == typeString:
			length = int(rest.one())<<8 | int(rest.one())
		default:
			return nil, errDamaged
		}
		if value := rest.take(length); kind == typeString {
			named[string(name)] = string(value)
		}
	}
	if rest.short {
		return nil, errDamaged
	}
	return named, nil
}

// reader takes bytes from a text; short is set once there were fewer than wanted.
type reader struct {
	left  []byte
	short bool
}

func (r *reader) take(count int) []byte {
	if count > len(r.left) {
		r.left, r.short = nil, true
		return nil
	}
	taken := r.left[:count]
	r.left = r.left[count:]
	return taken
}

func (r *reader) one() byte {
	if taken := r.take(1); len(taken) == 1 {
		return taken[0]
	}
	return 0
}
