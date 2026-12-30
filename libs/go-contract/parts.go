// Multipart bodies: every part is a field of the object that the contract describes.

package contract

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime"
	"mime/multipart"
	"net/textproto"
	"slices"
)

// Part is one field of a multipart body.
type Part struct {
	MediaType string
	Content   []byte
}

// Parts returns the parts of a multipart body by their names. The content type names the boundary
// between them.
func Parts(contentType string, body []byte) (map[string]Part, error) {
	found := map[string]Part{}
	err := eachPart(contentType, body, func(name, mediaType string, content io.Reader) error {
		text, err := io.ReadAll(content)
		found[name] = Part{mediaType, text}
		return err
	})
	if err != nil {
		return nil, err
	}
	return found, nil
}

// Join makes a multipart body of parts and returns it with its content type.
func Join(parts map[string]Part) (contentType string, body []byte, err error) {
	var text bytes.Buffer
	writer := multipart.NewWriter(&text)
	for _, name := range slices.Sorted(maps.Keys(parts)) {
		part, err := writer.CreatePart(textproto.MIMEHeader{
			"Content-Disposition": {mime.FormatMediaType("form-data", map[string]string{"name": name})},
			"Content-Type":        {parts[name].MediaType},
		})
		if err == nil {
			_, err = part.Write(parts[name].Content)
		}
		if err != nil {
			return "", nil, fmt.Errorf("part %s of a body: %w", name, err)
		}
	}
	if err := writer.Close(); err != nil {
		return "", nil, fmt.Errorf("end of a multipart body: %w", err)
	}
	return writer.FormDataContentType(), text.Bytes(), nil
}

// eachPart gives take every part of a body in its order. A name can appear once.
func eachPart(
	contentType string, body []byte, take func(name, mediaType string, content io.Reader) error,
) error {
	_, parameters, err := mime.ParseMediaType(contentType)
	if err != nil || parameters["boundary"] == "" {
		return errors.New("a multipart body without its boundary")
	}
	reader, seen := multipart.NewReader(bytes.NewReader(body), parameters["boundary"]), map[string]bool{}
	for {
		part, err := reader.NextRawPart()
		// Only the end itself is io.EOF; a body that breaks off has it inside of another error.
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("a multipart body: %w", err)
		}
		name := part.FormName()
		if name == "" || seen[name] {
			return errors.New("a part of a multipart body has no name of its own")
		}
		seen[name] = true
		if err := take(name, part.Header.Get("Content-Type"), part); err != nil {
			return fmt.Errorf("part %.64s of a multipart body: %w", name, err)
		}
	}
}

// checkParts checks a multipart body as an object of its parts. A part with JSON counts as its value,
// every other one as a text: a schema says nothing about its content.
func (c *Contract) checkParts(name, contentType string, body []byte) error {
	value := map[string]any{}
	err := eachPart(contentType, body, func(field, mediaType string, content io.Reader) error {
		value[field] = ""
		base, _, err := mime.ParseMediaType(mediaType)
		if err != nil || !isJSON(base) {
			return nil
		}
		text, err := io.ReadAll(content)
		if err != nil {
			return err
		}
		value[field], err = decode(text)
		return err
	})
	if err != nil {
		return &Fault{"body", []string{"is not multipart with valid parts"}}
	}
	return c.check("body", name, value)
}
