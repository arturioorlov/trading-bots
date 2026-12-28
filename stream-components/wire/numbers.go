// Package wire handles fields arriving as JSON numbers or quoted numbers.
package wire

import (
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"
)

type FlexFloat float64

func (f *FlexFloat) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	s = strings.Trim(s, `"`)
	if s == "" {
		*f = 0
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return err
	}
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return errors.New("non-finite value")
	}
	*f = FlexFloat(v)
	return nil
}

func (f FlexFloat) Float64() float64 { return float64(f) }

type FlexInt int64

func (i *FlexInt) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	if s == "" || s == "null" {
		*i = 0
		return nil
	}
	s = strings.Trim(s, `"`)
	if s == "" {
		*i = 0
		return nil
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return err
	}
	*i = FlexInt(v)
	return nil
}

func (i FlexInt) Int64() int64   { return int64(i) }
func (i FlexInt) String() string { return strconv.FormatInt(int64(i), 10) }

// ParseExternalID preserves long integer IDs without converting to a float.
// Missing, malformed and unsupported values return the empty string.
func ParseExternalID(raw json.RawMessage) string {
	s := strings.TrimSpace(string(raw))
	if len(s) == 0 || s == "null" {
		return ""
	}
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		var value string
		if json.Unmarshal([]byte(s), &value) != nil {
			return ""
		}
		return value
	}
	if !json.Valid([]byte(s)) || strings.Trim(s, "0123456789") != "" {
		return ""
	}
	return s
}
