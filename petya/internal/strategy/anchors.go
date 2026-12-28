package strategy

import (
	"encoding/json"
	"fmt"
	"math"
	"time"
)

type OHLCV struct {
	Time   time.Time
	Open   float64
	High   float64
	Low    float64
	Close  float64
	Volume float64
}

type AnchorType string

const (
	AnchorHigh AnchorType = "HIGH"
	AnchorLow  AnchorType = "LOW"
)

type Anchor struct {
	ID          string     `json:"id"`
	Type        AnchorType `json:"type"`
	AnchorIdx   int        `json:"anchor_idx"`
	AnchorTime  time.Time  `json:"anchor_time"`
	AnchorPrice float64    `json:"anchor_price"`
	CumPV       float64    `json:"cum_pv"`
	CumV        float64    `json:"cum_v"`
	LastIdx     int        `json:"last_idx"`
	CreatedAt   time.Time  `json:"created_at"`
}

func DetectSwings(bars []OHLCV, lookback int) (highIdxs, lowIdxs []int) {
	if len(bars) < 2*lookback+1 {
		return nil, nil
	}
	for i := lookback; i < len(bars)-lookback; i++ {
		isHigh := true
		isLow := true
		for j := i - lookback; j <= i+lookback; j++ {
			if j == i {
				continue
			}
			if bars[j].High > bars[i].High {
				isHigh = false
			}
			if bars[j].Low < bars[i].Low {
				isLow = false
			}
			if !isHigh && !isLow {
				break
			}
		}
		if isHigh {
			highIdxs = append(highIdxs, i)
		}
		if isLow {
			lowIdxs = append(lowIdxs, i)
		}
	}
	return highIdxs, lowIdxs
}

func FilterSignificant(swingIdxs []int, bars []OHLCV, isHigh bool, minReversalPct float64) []int {
	const lookForward = 30
	var result []int
	for _, idx := range swingIdxs {
		if idx < 0 || idx >= len(bars) {
			continue
		}
		swingPrice := bars[idx].High
		if !isHigh {
			swingPrice = bars[idx].Low
		}
		end := idx + lookForward
		if end > len(bars) {
			end = len(bars)
		}
		found := false
		for i := idx + 1; i < end; i++ {
			var movePct float64
			if isHigh {
				movePct = (swingPrice - bars[i].Low) / swingPrice
			} else {
				movePct = (bars[i].High - swingPrice) / swingPrice
			}
			if movePct >= minReversalPct {
				found = true
				break
			}
		}
		if found {
			result = append(result, idx)
		}
	}
	return result
}

func BuildAnchorsFromSwings(bars []OHLCV, highIdxs, lowIdxs []int, maxActive int) []*Anchor {
	var all []*Anchor
	for _, idx := range highIdxs {
		if idx < 0 || idx >= len(bars) {
			continue
		}
		a := &Anchor{
			ID:          fmt.Sprintf("HIGH-%d", bars[idx].Time.Unix()),
			Type:        AnchorHigh,
			AnchorIdx:   idx,
			AnchorTime:  bars[idx].Time,
			AnchorPrice: bars[idx].High,
			LastIdx:     idx - 1,
			CreatedAt:   time.Now().UTC(),
		}
		a.BackfillFromBars(bars, idx)
		all = append(all, a)
	}
	for _, idx := range lowIdxs {
		if idx < 0 || idx >= len(bars) {
			continue
		}
		a := &Anchor{
			ID:          fmt.Sprintf("LOW-%d", bars[idx].Time.Unix()),
			Type:        AnchorLow,
			AnchorIdx:   idx,
			AnchorTime:  bars[idx].Time,
			AnchorPrice: bars[idx].Low,
			LastIdx:     idx - 1,
			CreatedAt:   time.Now().UTC(),
		}
		a.BackfillFromBars(bars, idx)
		all = append(all, a)
	}

	for i := 0; i < len(all); i++ {
		for j := i + 1; j < len(all); j++ {
			if all[j].AnchorTime.After(all[i].AnchorTime) {
				all[i], all[j] = all[j], all[i]
			}
		}
	}
	if maxActive > 0 && len(all) > maxActive {
		all = all[:maxActive]
	}
	return all
}

func (a *Anchor) UpdateWithBar(bar OHLCV, idx int) {
	if idx <= a.LastIdx {
		return
	}
	typical := (bar.High + bar.Low + bar.Close) / 3.0
	a.CumPV += typical * bar.Volume
	a.CumV += bar.Volume
	a.LastIdx = idx
}

func (a *Anchor) AVWAP() float64 {
	if a.CumV == 0 {
		return 0
	}
	return a.CumPV / a.CumV
}

func (a *Anchor) BackfillFromBars(bars []OHLCV, fromIdx int) {
	if fromIdx < 0 {
		fromIdx = 0
	}
	for i := fromIdx; i < len(bars); i++ {
		a.UpdateWithBar(bars[i], i)
	}
}

func SerializeAnchors(anchors []*Anchor) (string, error) {
	b, err := json.Marshal(anchors)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func DeserializeAnchors(s string) ([]*Anchor, error) {
	if s == "" {
		return []*Anchor{}, nil
	}
	var anchors []*Anchor
	if err := json.Unmarshal([]byte(s), &anchors); err != nil {
		return nil, err
	}
	return anchors, nil
}

func AbsFloat(x float64) float64 {
	return math.Abs(x)
}
