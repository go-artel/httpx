package rest

import (
	"bytes"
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
// with an error. Data after the decoded document is rejected — see BindJSON
// and BindXML.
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
// Content after the root element other than whitespace, comments and
// processing instructions (all legal in an XML document) is rejected:
// silently ignoring it would let a security filter that parses the whole
// body and this handler disagree about what the request says.
func BindXML(r *http.Request, obj any, validates ...Validate) error {
	if r.Body == nil {
		return errors.New("empty request body")
	}

	dec := xml.NewDecoder(r.Body)
	if err := dec.Decode(obj); err != nil {
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("empty request body: %w", err)
		}

		return err
	}

	if err := requireXMLEpilogue(dec); err != nil {
		return err
	}

	for _, validate := range validates {
		if err := validate(r.Context(), obj); err != nil {
			return err
		}
	}

	return nil
}

// requireXMLEpilogue consumes what remains after the decoded root element and
// rejects anything an XML document epilogue may not contain: only whitespace,
// comments and processing instructions are legal there.
func requireXMLEpilogue(dec *xml.Decoder) error {
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}

		if err != nil {
			return fmt.Errorf("trailing data after XML body: %w", err)
		}

		switch t := tok.(type) {
		case xml.Comment, xml.ProcInst:
			// legal in the document epilogue
		case xml.CharData:
			if len(bytes.TrimSpace(t)) != 0 {
				return errors.New("trailing data after XML body")
			}
		default:
			return errors.New("trailing data after XML body")
		}
	}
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
// Data after the first JSON value is rejected: silently ignoring it would
// let a security filter that parses the whole body and this handler disagree
// about what the request says.
func BindJSON(r *http.Request, obj any, validates ...Validate) error {
	if r.Body == nil {
		return errors.New("empty request body")
	}

	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(obj); err != nil {
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("empty request body: %w", err)
		}

		return err
	}

	// dec.More() is built for iterating containers: a stray "}" or "]" makes
	// it report "no more" without looking behind it. Token reads the next
	// value and only a clean EOF proves the body held exactly one
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("trailing data after JSON body")
		}

		return fmt.Errorf("trailing data after JSON body: %w", err)
	}

	for _, validate := range validates {
		if err := validate(r.Context(), obj); err != nil {
			return err
		}
	}

	return nil
}
