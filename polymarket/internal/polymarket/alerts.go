package polymarket

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"example.com/trading-bots/polymarket/internal/logger"
)

// AlertManager handles event-driven notifications
type AlertManager struct {
	db  *sql.DB
	log *logger.Logger
}

// NewAlertManager creates an alert manager
func NewAlertManager(db *sql.DB, log *logger.Logger) *AlertManager {
	return &AlertManager{db: db, log: log}
}

// Alert severity levels
const (
	SeverityInfo     = "info"
	SeverityWarning  = "warning"
	SeverityCritical = "critical"
)

// Alert types
const (
	AlertWhaleTrade     = "whale_trade"
	AlertCircuitBreaker = "circuit_breaker"
	AlertTakeProfit     = "take_profit"
	AlertPositionClose  = "position_close"
	AlertDailyReport    = "daily_report"
	AlertBotError       = "bot_error"
)

// SendAlert records an alert in the database
func (am *AlertManager) SendAlert(ctx context.Context, alertType, botName, severity, message string) error {
	_, err := am.db.ExecContext(ctx, `
		INSERT INTO alerts (alert_type, bot_name, severity, message)
		VALUES ($1, $2, $3, $4)`,
		alertType, botName, severity, message)

	if err != nil {
		am.log.Error("failed to save alert: %v", err)
		return err
	}

	// Log based on severity
	switch severity {
	case SeverityCritical:
		am.log.Error("🚨 ALERT [%s] %s: %s", alertType, botName, message)
	case SeverityWarning:
		am.log.Warn("⚠️ ALERT [%s] %s: %s", alertType, botName, message)
	default:
		am.log.Info("ℹ️ ALERT [%s] %s: %s", alertType, botName, message)
	}

	return nil
}

// GetUnsentAlerts retrieves alerts that haven't been delivered
func (am *AlertManager) GetUnsentAlerts(ctx context.Context) ([]Alert, error) {
	rows, err := am.db.QueryContext(ctx, `
		SELECT id, alert_type, bot_name, severity, message, created_at
		FROM alerts WHERE sent = false
		ORDER BY created_at ASC LIMIT 50`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var alerts []Alert
	for rows.Next() {
		var a Alert
		var botName sql.NullString
		if err := rows.Scan(&a.ID, &a.Type, &botName, &a.Severity, &a.Message, &a.CreatedAt); err != nil {
			continue
		}
		a.BotName = botName.String
		alerts = append(alerts, a)
	}
	return alerts, rows.Err()
}

// MarkSent marks alerts as delivered
func (am *AlertManager) MarkSent(ctx context.Context, ids []int64) error {
	for _, id := range ids {
		_, _ = am.db.ExecContext(ctx, "UPDATE alerts SET sent = true WHERE id = $1", id)
	}
	return nil
}

// Alert represents a stored alert
type Alert struct {
	ID        int64
	Type      string
	BotName   string
	Severity  string
	Message   string
	CreatedAt time.Time
}

// FormatAlert returns a human-readable alert string
func (a Alert) FormatAlert() string {
	emoji := "ℹ️"
	switch a.Severity {
	case SeverityCritical:
		emoji = "🚨"
	case SeverityWarning:
		emoji = "⚠️"
	}

	return fmt.Sprintf("%s [%s] %s — %s (%s)",
		emoji, a.Type, a.BotName, a.Message, a.CreatedAt.Format("15:04"))
}
