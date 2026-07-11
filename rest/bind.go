package rest

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	"strings"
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
//   - application/xml
//
// If the request has an unsupported content type, the function
// returns an error.
func Bind(r *http.Request, obj any, validates ...Validate) error {
	ct := strings.ToLower(r.Header.Get("Content-Type"))

	switch {
	case strings.Contains(ct, "application/json"):
		return BindJSON(r, obj, validates...)
	case strings.Contains(ct, "application/xml"):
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
func BindXML(r *http.Request, obj any, validates ...Validate) error {
	if err := xml.NewDecoder(r.Body).Decode(obj); err != nil {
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
func BindJSON(r *http.Request, obj any, validates ...Validate) error {
	if err := json.NewDecoder(r.Body).Decode(obj); err != nil {
		return err
	}

	for _, validate := range validates {
		if err := validate(r.Context(), obj); err != nil {
			return err
		}
	}

	return nil
}
