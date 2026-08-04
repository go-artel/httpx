package rest

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
)

// Validate is a function that validates an object.
type Validate func(ctx context.Context, obj any) error

// Bind decodes a request body into the provided destination object
// and validates it.
//
// The function uses the provided Validate functions to validate the
// object after decoding. If any validation fails, the function returns
// the error from the failed validation.
//
// If decoding the request body fails, the function returns the decode
// error.
//
// The function supports the following content types:
//   - application/json
//   - application/xml, text/xml
//
// The media type is parsed from the Content-Type header and matched exactly;
// a request with a missing, malformed or unsupported content type is rejected
// with an error.
func Bind(r *http.Request, obj any, validates ...Validate) error {
	ct, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil {
		return fmt.Errorf("unsupported content type %q: %w", r.Header.Get("Content-Type"), err)
	}

	switch ct {
	case "application/json":
		return BindJSON(r, obj, validates...)
	case "application/xml", "text/xml":
		return BindXML(r, obj, validates...)
	default:
		return fmt.Errorf("unsupported content type: %s", r.Header.Get("Content-Type"))
	}
}

// BindXML decodes an XML request body into the provided destination
// object and validates it.
//
// The function uses the provided Validate functions to validate the
// object after decoding. If any validation fails, the function returns
// the error from the failed validation.
//
// If decoding the XML fails, the function returns the decode error.
// A nil or empty body is reported as an "empty request body" error.
func BindXML(r *http.Request, obj any, validates ...Validate) error {
	if r.Body == nil {
		return errors.New("empty request body")
	}

	if err := xml.NewDecoder(r.Body).Decode(obj); err != nil {
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("empty request body: %w", err)
		}

		return err
	}

	for _, validate := range validates {
		if err := validate(r.Context(), obj); err != nil {
			return err
		}
	}

	return nil
}

// BindJSON decodes a JSON request body into the provided destination
// object and validates it.
//
// The function uses the provided Validate functions to validate the
// object after decoding. If any validation fails, the function returns
// the error from the failed validation.
//
// If decoding the JSON fails, the function returns the decode error.
// A nil or empty body is reported as an "empty request body" error.
func BindJSON(r *http.Request, obj any, validates ...Validate) error {
	if r.Body == nil {
		return errors.New("empty request body")
	}

	if err := json.NewDecoder(r.Body).Decode(obj); err != nil {
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("empty request body: %w", err)
		}

		return err
	}

	for _, validate := range validates {
		if err := validate(r.Context(), obj); err != nil {
			return err
		}
	}

	return nil
}
