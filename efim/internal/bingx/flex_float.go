package bingx

import (
	"strconv"
	"strings"
)

// FlexFloat is a float64 that decodes from either a JSON number or a JSON
// string. BingX is inconsistent — some endpoints return "1.23", others 1.23.
// Using FlexFloat avoids "invalid use of ,string struct tag" errors when the
// remote switches representation.
type FlexFloat float64

func (f *FlexFloat) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	// Strip surrounding quotes if present
	s = strings.Trim(s, `"`)
	if s == "" {
		*f = 0
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return err
	}
	*f = FlexFloat(v)
	return nil
}

// Float64 returns the value as a plain float64 — convenience for callers that
// need the underlying numeric type without a cast.
func (f FlexFloat) Float64() float64 { return float64(f) }
