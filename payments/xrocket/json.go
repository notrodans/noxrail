package xrocket

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"unicode"
)

// Reject contradictory object keys before interpreting authenticated financial
// data. Go's native JSON decoder otherwise accepts the last case-insensitive key.
func decodeObject(data []byte, out any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	token, err := d.Token()
	if err != nil {
		return err
	}
	if token != json.Delim('{') {
		return errors.New("expected xRocket JSON object")
	}
	if err := scanJSON(d, token); err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}
func scanJSON(d *json.Decoder, token json.Token) error {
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
			if err := scanJSON(d, value); err != nil {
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
			if err := scanJSON(d, value); err != nil {
				return err
			}
		}
		_, err := d.Token()
		return err
	}
	return nil
}
