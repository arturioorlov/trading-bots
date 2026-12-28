package strategy

import (
	"time"

	"petya-xau/internal/config"
)

type PauseChecker struct {
	cfg config.Pause
}

func NewPauseChecker(cfg config.Pause) *PauseChecker {
	return &PauseChecker{cfg: cfg}
}

func (p *PauseChecker) IsPaused(now time.Time, bbw float64) (bool, string) {
	for _, w := range p.cfg.Windows {
		start, end := w.ParsedRange()
		if start.IsZero() || end.IsZero() {
			continue
		}
		if (now.Equal(start) || now.After(start)) && now.Before(end) {
			return true, w.Reason
		}
	}

	if p.cfg.BBWMax > 0 && bbw > 0 && bbw > p.cfg.BBWMax {
		return true, "regime: BBW > pause threshold"
	}

	return false, ""
}
