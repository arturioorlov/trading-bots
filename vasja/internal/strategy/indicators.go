package strategy

import "math"

func EMA(prices []float64, period int) float64 {
	if len(prices) < period {
		return 0
	}
	k := 2.0 / float64(period+1)
	sum := 0.0
	for i := 0; i < period; i++ {
		sum += prices[i]
	}
	ema := sum / float64(period)

	for i := period; i < len(prices); i++ {
		ema = prices[i]*k + ema*(1-k)
	}
	return ema
}

func EMASeries(prices []float64, period int) []float64 {
	result := make([]float64, len(prices))
	if len(prices) < period {
		return result
	}
	k := 2.0 / float64(period+1)

	sum := 0.0
	for i := 0; i < period; i++ {
		sum += prices[i]
	}
	ema := sum / float64(period)
	result[period-1] = ema

	for i := period; i < len(prices); i++ {
		ema = prices[i]*k + ema*(1-k)
		result[i] = ema
	}
	return result
}

func RSI(prices []float64, period int) float64 {
	if len(prices) <= period {
		return 0
	}

	var gains, losses float64
	for i := 1; i <= period; i++ {
		change := prices[i] - prices[i-1]
		if change > 0 {
			gains += change
		} else {
			losses -= change
		}
	}
	avgGain := gains / float64(period)
	avgLoss := losses / float64(period)

	for i := period + 1; i < len(prices); i++ {
		change := prices[i] - prices[i-1]
		if change > 0 {
			avgGain = (avgGain*float64(period-1) + change) / float64(period)
			avgLoss = (avgLoss * float64(period-1)) / float64(period)
		} else {
			avgGain = (avgGain * float64(period-1)) / float64(period)
			avgLoss = (avgLoss*float64(period-1) - change) / float64(period)
		}
	}

	if avgLoss == 0 {
		return 100
	}
	rs := avgGain / avgLoss
	return 100 - (100 / (1 + rs))
}

type Candle struct {
	Open   float64
	High   float64
	Low    float64
	Close  float64
	Volume float64
}

func ATR(candles []Candle, period int) float64 {
	if len(candles) <= period {
		return 0
	}

	trs := make([]float64, 0, len(candles)-1)
	for i := 1; i < len(candles); i++ {
		tr := math.Max(
			candles[i].High-candles[i].Low,
			math.Max(
				math.Abs(candles[i].High-candles[i-1].Close),
				math.Abs(candles[i].Low-candles[i-1].Close),
			),
		)
		trs = append(trs, tr)
	}

	if len(trs) < period {
		return 0
	}

	sum := 0.0
	for i := 0; i < period; i++ {
		sum += trs[i]
	}
	atr := sum / float64(period)

	for i := period; i < len(trs); i++ {
		atr = (atr*float64(period-1) + trs[i]) / float64(period)
	}
	return atr
}

func SMA(prices []float64, period int) float64 {
	if len(prices) < period {
		return 0
	}
	sum := 0.0
	for i := len(prices) - period; i < len(prices); i++ {
		sum += prices[i]
	}
	return sum / float64(period)
}

func stdDev(prices []float64, period int, mean float64) float64 {
	if len(prices) < period {
		return 0
	}
	sumSq := 0.0
	for i := len(prices) - period; i < len(prices); i++ {
		d := prices[i] - mean
		sumSq += d * d
	}
	return math.Sqrt(sumSq / float64(period))
}

func BollingerBands(prices []float64, period int, sigma float64) (lower, middle, upper float64) {
	if len(prices) < period {
		return 0, 0, 0
	}
	middle = SMA(prices, period)
	sd := stdDev(prices, period, middle)
	lower = middle - sigma*sd
	upper = middle + sigma*sd
	return
}

func BollingerBandwidth(prices []float64, period int, sigma float64) float64 {
	lower, middle, upper := BollingerBands(prices, period, sigma)
	if middle == 0 {
		return 0
	}
	return (upper - lower) / middle
}

func rsiSeries(prices []float64, period int) []float64 {
	result := make([]float64, len(prices))
	if len(prices) <= period {
		return result
	}
	var gains, losses float64
	for i := 1; i <= period; i++ {
		change := prices[i] - prices[i-1]
		if change > 0 {
			gains += change
		} else {
			losses -= change
		}
	}
	avgGain := gains / float64(period)
	avgLoss := losses / float64(period)
	if avgLoss == 0 {
		result[period] = 100
	} else {
		result[period] = 100 - (100 / (1 + avgGain/avgLoss))
	}
	for i := period + 1; i < len(prices); i++ {
		change := prices[i] - prices[i-1]
		if change > 0 {
			avgGain = (avgGain*float64(period-1) + change) / float64(period)
			avgLoss = (avgLoss * float64(period-1)) / float64(period)
		} else {
			avgGain = (avgGain * float64(period-1)) / float64(period)
			avgLoss = (avgLoss*float64(period-1) - change) / float64(period)
		}
		if avgLoss == 0 {
			result[i] = 100
		} else {
			result[i] = 100 - (100 / (1 + avgGain/avgLoss))
		}
	}
	return result
}

func StochRSI(prices []float64, rsiPeriod, stochPeriod, smoothK, smoothD int) (k, d float64) {
	rsis := rsiSeries(prices, rsiPeriod)
	if len(rsis) < rsiPeriod+stochPeriod {
		return 0, 0
	}
	rawK := make([]float64, len(rsis))
	for i := rsiPeriod + stochPeriod - 1; i < len(rsis); i++ {
		minR, maxR := rsis[i], rsis[i]
		for j := i - stochPeriod + 1; j <= i; j++ {
			if rsis[j] < minR {
				minR = rsis[j]
			}
			if rsis[j] > maxR {
				maxR = rsis[j]
			}
		}
		if maxR-minR == 0 {
			rawK[i] = 0
		} else {
			rawK[i] = (rsis[i] - minR) / (maxR - minR) * 100
		}
	}
	if len(rawK) < smoothK {
		return 0, 0
	}
	kSeries := make([]float64, len(rawK))
	for i := smoothK - 1; i < len(rawK); i++ {
		sum := 0.0
		for j := i - smoothK + 1; j <= i; j++ {
			sum += rawK[j]
		}
		kSeries[i] = sum / float64(smoothK)
	}
	k = kSeries[len(kSeries)-1]
	if len(kSeries) < smoothD {
		return k, 0
	}
	sumD := 0.0
	for i := len(kSeries) - smoothD; i < len(kSeries); i++ {
		sumD += kSeries[i]
	}
	d = sumD / float64(smoothD)
	return k, d
}
