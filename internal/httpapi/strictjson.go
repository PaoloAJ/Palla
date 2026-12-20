package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
)

var errNullBody = errors.New("httpapi: body is null")

// decodeStrict reads exactly one JSON value from r into v. Unknown keys, a
// literal null body and anything after the value are errors, so a misspelt
// key or a stray second object is refused instead of silently ignored.
func decodeStrict(r io.Reader, v any) error {
	dec := json.NewDecoder(r)
	var raw json.RawMessage
	if err := dec.Decode(&raw); err != nil {
		return err
	}
	if err := dec.Decode(&json.RawMessage{}); err != io.EOF {
		if err == nil {
			err = errors.New("httpapi: trailing data after the body")
		}
		return err
	}
	// Decoding null into a struct succeeds and leaves it zero.
	if bytes.Equal(raw, []byte("null")) {
		return errNullBody
	}
	inner := json.NewDecoder(bytes.NewReader(raw))
	inner.DisallowUnknownFields()
	return inner.Decode(v)
}
