package bingx

import (
	"strconv"
	"strings"
)

// FlexInt is an int64 that decodes from either a JSON number or a JSON string.
// BingX is inconsistent (orderId is sometimes "12345", sometimes 12345).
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
		// Fallback: maybe it's a float-formatted string we want as int
		if f, err2 := strconv.ParseFloat(s, 64); err2 == nil {
			*i = FlexInt(int64(f))
			return nil
		}
		return err
	}
	*i = FlexInt(v)
	return nil
}

func (i FlexInt) Int64() int64   { return int64(i) }
func (i FlexInt) String() string { return strconv.FormatInt(int64(i), 10) }
