package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/gin-gonic/gin"
)

// maxJSONBody caps every JSON request body except the account delete's.
const maxJSONBody = 16 << 10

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

// bindJSON reads the request's JSON body into dst. The body must be
// application/json (parameters such as a charset are fine) when there is one,
// at most max bytes,
// and pass decodeStrict. On failure it answers 415 unsupported_media_type, 413
// request_too_large or 400 invalid_request and returns false.
func bindJSON(c *gin.Context, dst any, max int64) bool {
	// A request with no body has no type to check; decoding it fails below.
	if c.Request.ContentLength != 0 {
		if mt, _, err := mime.ParseMediaType(c.GetHeader("Content-Type")); err != nil || mt != "application/json" {
			abortJSON(c, http.StatusUnsupportedMediaType, "unsupported_media_type")
			return false
		}
	}
	body := http.MaxBytesReader(c.Writer, c.Request.Body, max)
	if err := decodeStrict(body, dst); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			abortJSON(c, http.StatusRequestEntityTooLarge, "request_too_large")
		} else {
			abortJSON(c, http.StatusBadRequest, "invalid_request")
		}
		return false
	}
	return true
}
