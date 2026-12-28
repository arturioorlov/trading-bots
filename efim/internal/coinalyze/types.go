package coinalyze

// OIPoint is a single open-interest snapshot for a symbol.
// Coinalyze returns USD-converted OI when convert_to_usd=true is supplied.
type OIPoint struct {
	Symbol   string  `json:"symbol"`
	Value    float64 `json:"value"`
	UpdateMs int64   `json:"update"`
}
