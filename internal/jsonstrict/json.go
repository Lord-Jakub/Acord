// Package jsonstrict provides JSON decoding helpers that reject duplicate
// object member names, which encoding/json otherwise accepts silently.
package jsonstrict

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
)

// Validate checks JSON syntax, rejects duplicate object keys and disallows null.
func Validate(data []byte) error {
	return validate(data, false)
}

// ValidateAllowNull checks syntax and duplicate object names while permitting
// JSON null values for API fields whose contracts distinguish null from omit.
func ValidateAllowNull(data []byte) error {
	return validate(data, true)
}

func validate(data []byte, allowNull bool) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	if err := value(d, allowNull); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return fmt.Errorf("trailing JSON data")
	}
	return nil
}
func value(d *json.Decoder, allowNull bool) error {
	t, err := d.Token()
	if err != nil {
		return err
	}
	switch x := t.(type) {
	case nil:
		if !allowNull {
			return fmt.Errorf("null values are not permitted")
		}
		return nil
	case json.Delim:
		switch x {
		case '{':
			seen := map[string]bool{}
			for d.More() {
				k, err := d.Token()
				if err != nil {
					return err
				}
				name, ok := k.(string)
				if !ok {
					return fmt.Errorf("object member name is not text")
				}
				if seen[name] {
					return fmt.Errorf("duplicate object member %q", name)
				}
				seen[name] = true
				if err := value(d, allowNull); err != nil {
					return err
				}
			}
			_, err = d.Token()
			return err
		case '[':
			for d.More() {
				if err := value(d, allowNull); err != nil {
					return err
				}
			}
			_, err = d.Token()
			return err
		default:
			return fmt.Errorf("unexpected delimiter")
		}
	default:
		return nil
	}
}
