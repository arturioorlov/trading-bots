package strategy

func DistanceToAVWAPPct(price, avwap float64) float64 {
	if avwap == 0 {
		return 0
	}
	d := price - avwap
	if d < 0 {
		d = -d
	}
	return d / avwap
}

func FindNearbyAnchors(price float64, anchors []*Anchor, proximityPct float64) []*Anchor {
	var result []*Anchor
	for _, a := range anchors {
		v := a.AVWAP()
		if v == 0 {
			continue
		}
		if DistanceToAVWAPPct(price, v) <= proximityPct {
			result = append(result, a)
		}
	}
	return result
}

func ConfluenceCount(price float64, anchors []*Anchor, proximityPct float64) int {
	return len(FindNearbyAnchors(price, anchors, proximityPct))
}

func NextAVWAPAbove(price float64, anchors []*Anchor) (float64, *Anchor) {
	var best *Anchor
	bestVal := 0.0
	for _, a := range anchors {
		v := a.AVWAP()
		if v <= price {
			continue
		}
		if best == nil || v < bestVal {
			best = a
			bestVal = v
		}
	}
	if best == nil {
		return 0, nil
	}
	return bestVal, best
}

func NextAVWAPBelow(price float64, anchors []*Anchor) (float64, *Anchor) {
	var best *Anchor
	bestVal := 0.0
	for _, a := range anchors {
		v := a.AVWAP()
		if v <= 0 || v >= price {
			continue
		}
		if best == nil || v > bestVal {
			best = a
			bestVal = v
		}
	}
	if best == nil {
		return 0, nil
	}
	return bestVal, best
}

func VolumeMA(volumes []float64, period int) float64 {
	if period <= 0 || len(volumes) < period {
		return 0
	}
	sum := 0.0
	for _, v := range volumes[len(volumes)-period:] {
		sum += v
	}
	return sum / float64(period)
}
