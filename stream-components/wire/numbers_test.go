package wire

import (
	"encoding/json"
	"math"
	"testing"
)

func TestExternalID(t *testing.T) {
	for _, tc := range []struct {
		name string
		raw  string
		want string
	}{
		{"zero", "0", "0"},
		{"above float precision", "9007199254740993", "9007199254740993"},
		{"above uint64", "18446744073709551616", "18446744073709551616"},
		{"quoted leading zeros", `"00017"`, "00017"},
		{"quoted escape", `"id\u002d7"`, "id-7"},
		{"missing", "", ""},
		{"null", "null", ""},
		{"invalid leading zero", "017", ""},
		{"negative", "-1", ""},
		{"fraction", "17.4", ""},
		{"exponent", "17e2", ""},
		{"bad escape", `"id\q"`, ""},
		{"object", "{}", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ParseExternalID(json.RawMessage(tc.raw)); got != tc.want {
				t.Errorf("ParseExternalID(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestFlexInt(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want int64
		text string
	}{
		{"12", 12, "12"},
		{`"00012"`, 12, "12"},
		{`"-9223372036854775808"`, math.MinInt64, "-9223372036854775808"},
		{"9223372036854775807", math.MaxInt64, "9223372036854775807"},
		{"null", 0, "0"},
		{`""`, 0, "0"},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			value := FlexInt(99)
			if err := json.Unmarshal([]byte(tc.raw), &value); err != nil {
				t.Fatal(err)
			}
			if value.Int64() != tc.want || value.String() != tc.text {
				t.Errorf("got (%d, %q), want (%d, %q)", value.Int64(), value.String(), tc.want, tc.text)
			}
		})
	}
	for _, raw := range []string{"2.5", `"2.5"`, `"NaN"`, "9223372036854775808", `"-9223372036854775809"`} {
		t.Run(raw, func(t *testing.T) {
			var value FlexInt
			if err := json.Unmarshal([]byte(raw), &value); err == nil {
				t.Errorf("accepted invalid integer %s", raw)
			}
		})
	}
}

func TestFlexFloat(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want float64
	}{
		{"0.125", 0.125},
		{`"-1.25e2"`, -125},
		{"null", 0},
		{`""`, 0},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			value := FlexFloat(99)
			if err := json.Unmarshal([]byte(tc.raw), &value); err != nil {
				t.Fatal(err)
			}
			if got := value.Float64(); got != tc.want {
				t.Errorf("got %g, want %g", got, tc.want)
			}
		})
	}
	for _, raw := range []string{`"NaN"`, `"+Inf"`, `"-Inf"`, "1e400", `"1e400"`} {
		t.Run(raw, func(t *testing.T) {
			var value FlexFloat
			if err := json.Unmarshal([]byte(raw), &value); err == nil {
				t.Errorf("accepted invalid float %s", raw)
			}
		})
	}
}
