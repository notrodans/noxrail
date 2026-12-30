package xrocket

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Reject contradictory object keys before interpreting authenticated financial
// data. Go's native JSON decoder otherwise accepts the last case-insensitive key.
func decodeObject(data []byte, out any) error {
	if !utf8.Valid(data) {
		return errors.New("invalid xRocket JSON encoding")
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	token, err := d.Token()
	if err != nil {
		return err
	}
	if token != json.Delim('{') {
		return errors.New("expected xRocket JSON object")
	}
	if err := scanJSON(d, token, 0); err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}
func scanJSON(d *json.Decoder, token json.Token, depth int) error {
	if depth > 64 {
		return errors.New("xRocket JSON exceeds nesting limit")
	}
	switch token {
	case json.Delim('{'):
		keys := map[string]struct{}{}
		for d.More() {
			key, err := d.Token()
			if err != nil {
				return err
			}
			name := strings.Map(func(r rune) rune {
				min := r
				for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
					if next < min {
						min = next
					}
				}
				return min
			}, key.(string))
			if _, ok := keys[name]; ok {
				return errors.New("duplicate xRocket JSON field")
			}
			keys[name] = struct{}{}
			value, err := d.Token()
			if err != nil {
				return err
			}
			if err := scanJSON(d, value, depth+1); err != nil {
				return err
			}
		}
		_, err := d.Token()
		return err
	case json.Delim('['):
		for d.More() {
			value, err := d.Token()
			if err != nil {
				return err
			}
			if err := scanJSON(d, value, depth+1); err != nil {
				return err
			}
		}
		_, err := d.Token()
		return err
	}
	return nil
}
