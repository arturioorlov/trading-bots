package strategy

import (
	"context"
	"time"

	"xauusd-bot/internal/db"
	"xauusd-bot/internal/logger"
	"xauusd-bot/internal/saxo"
)

func ReconcileClosePnL(client *saxo.Client, database *db.DB, log *logger.Logger, tradeID int64, saxoPositionID *string, fallbackPnL float64) {
	if saxoPositionID == nil || *saxoPositionID == "" {
		log.Warn("reconciler: trade #%d has no saxo_position_id, leaving fallback pnl=$%.2f", tradeID, fallbackPnL)
		return
	}
	time.Sleep(5 * time.Second)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	positions, err := client.GetClosedPositions(ctx, 100)
	if err != nil {
		log.Warn("reconciler: GetClosedPositions failed for trade #%d: %v", tradeID, err)
		return
	}
	realPnL, n := saxo.FindClosedPnLByOpeningId(positions, *saxoPositionID)
	if n == 0 {
		log.Warn("reconciler: trade #%d pos_id=%s not found in Saxo /closedpositions (%d positions checked)", tradeID, *saxoPositionID, len(positions))
		return
	}
	if err := database.SetTradePnL(ctx, tradeID, realPnL); err != nil {
		log.Error("reconciler: SetTradePnL failed for trade #%d: %v", tradeID, err)
		return
	}
	delta := realPnL - fallbackPnL
	log.Info("📊 reconciler: trade #%d pnl adjusted from $%.2f to $%.2f (Δ=$%.2f, %d FIFO chunks)",
		tradeID, fallbackPnL, realPnL, delta, n)
}
