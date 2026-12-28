package notify

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"example.com/trading-bots/momentum/internal/strategy"
)

// Config is the trimmed-down struct the Telegram client cares about. The

// this. Keeping the type local avoids a notify → config import cycle.
type Config struct {
	Enabled                 bool
	BotToken                string
	ChatID                  string
	ErrorDedupWindowMinutes int
}

// Notifier is the interface main.go holds. It extends the strategy
// surface with a Stop() so the caller can clean up the background sender
// goroutine on shutdown.
type Notifier interface {
	strategy.Notifier
	Stop()
}

// NewTelegram constructs the Telegram notifier. If cfg.Enabled is false or
// BotToken is empty, returns a no-op so callers can wire the same builder
// regardless of config state.
func NewTelegram(cfg Config) Notifier {
	if !cfg.Enabled || cfg.BotToken == "" {
		return noopTG{}
	}
	t := newWithBaseURL("https://api.telegram.org", cfg.BotToken, cfg.ChatID, cfg.Enabled)
	if cfg.ErrorDedupWindowMinutes > 0 {
		t.dedupWindow = time.Duration(cfg.ErrorDedupWindowMinutes) * time.Minute
	}
	t.start()
	return t
}

// telegramImpl is the live Telegram client. Concurrency: one goroutine
// (`loop`) reads `events` and posts; events are produced by the seven
// strategy.Notifier methods. On HTTP failure messages spill to a buffer
// (capped at 100) and are flushed on the next successful send tagged
// with [delayed].
type telegramImpl struct {
	baseURL string
	token   string
	chatID  string
	enabled bool

	events chan string
	stopCh chan struct{}
	wg     sync.WaitGroup
	httpc  *http.Client

	stopOnce sync.Once

	dedupMu       sync.Mutex
	lastErrorSent map[string]time.Time
	dedupWindow   time.Duration

	bufferMu  sync.Mutex
	buffer    []string
	bufferMax int
}

// newWithBaseURL is package-private so tests can swap in httptest.NewServer.URL.
func newWithBaseURL(baseURL, token, chatID string, enabled bool) *telegramImpl {
	return &telegramImpl{
		baseURL:       baseURL,
		token:         token,
		chatID:        chatID,
		enabled:       enabled,
		events:        make(chan string, 256),
		stopCh:        make(chan struct{}),
		httpc:         &http.Client{Timeout: 5 * time.Second},
		lastErrorSent: make(map[string]time.Time),
		dedupWindow:   5 * time.Minute,
		bufferMax:     100,
	}
}

func (t *telegramImpl) start() {
	t.wg.Add(1)
	go t.loop()
}

// Stop signals the loop goroutine and waits for it to finish. Safe to
// call multiple times via stopOnce.
func (t *telegramImpl) Stop() {
	t.stopOnce.Do(func() {
		close(t.stopCh)
	})
	t.wg.Wait()
}

func (t *telegramImpl) stop() { t.Stop() }

// loop is the single producer-consumer goroutine. We don't drain the events
// channel on stop — pending sends are abandoned. (The scanner is shutting
// down anyway; we don't want the parent goroutine to block waiting on a
// slow Telegram API.)
func (t *telegramImpl) loop() {
	defer t.wg.Done()
	for {
		select {
		case <-t.stopCh:
			return
		case msg := <-t.events:
			t.send(msg)
		}
	}
}

// send POSTs to /bot<TOKEN>/sendMessage. On any error or non-2xx status,
// the message goes into the buffer (capped). On success, the buffer is
// drained back through the events channel, each message prefixed with
// "[delayed] " so the user sees the gap retroactively.
func (t *telegramImpl) send(text string) {
	resp, err := t.httpc.PostForm(
		fmt.Sprintf("%s/bot%s/sendMessage", t.baseURL, t.token),
		url.Values{
			"chat_id":    {t.chatID},
			"text":       {text},
			"parse_mode": {"HTML"},
		},
	)
	if err != nil {
		t.appendBuffer(text)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		// 4xx (chat-id wrong, banned) is unrecoverable — buffer to avoid
		// data loss, but will keep failing. 5xx is transient — same.
		t.appendBuffer(text)
		return
	}
	t.flushBuffer()
}

func (t *telegramImpl) appendBuffer(text string) {
	t.bufferMu.Lock()
	defer t.bufferMu.Unlock()
	if len(t.buffer) >= t.bufferMax {
		// Drop oldest. Spec calls this a ring buffer.
		t.buffer = t.buffer[1:]
	}
	t.buffer = append(t.buffer, text)
}

// flushBuffer drains the buffer back into the events channel
// non-blockingly. If events is full, the remainder stays buffered for the
// next successful send.
func (t *telegramImpl) flushBuffer() {
	t.bufferMu.Lock()
	defer t.bufferMu.Unlock()
	if len(t.buffer) == 0 {
		return
	}
	pending := t.buffer
	t.buffer = nil
	for i, m := range pending {
		select {
		case t.events <- "[delayed] " + m:
		default:
			// Channel is full — re-buffer the rest.
			t.buffer = append(t.buffer, pending[i:]...)
			return
		}
	}
}

// --- strategy.Notifier implementation ---

func (t *telegramImpl) TradeOpened(e strategy.TradeOpenedEvent) {
	msg := fmt.Sprintf(
		"🟢 OPEN <b>%s</b> LONG @ %.4f\nqty: %.4f | SL: %.4f | TP1: %.4f | TP2: %.4f | TP3: %.4f\nrisk: %.1f%% | trigger: OI+%.1f%% vol×%.1f mom+%.1f%%",
		e.Symbol, e.Entry, e.Qty, e.SL, e.TP1, e.TP2, e.TP3, e.RiskPct, e.OIDeltaPct, e.VolRatio, e.Mom,
	)
	t.enqueue(msg)
}

func (t *telegramImpl) TPHit(e strategy.TPHitEvent) {
	msg := fmt.Sprintf(
		"🎯 TP%d <b>%s</b> @ %.4f | closed %d%% | realized PnL: %.2f",
		e.Stage, e.Symbol, e.Price, e.ClosePct, e.RealizedPnL,
	)
	t.enqueue(msg)
}

func (t *telegramImpl) BEMove(e strategy.BEMoveEvent) {
	msg := fmt.Sprintf(
		"🟡 BE-MOVE <b>%s</b> @ %.4f | reason: %s",
		e.Symbol, e.NewSL, e.Reason,
	)
	t.enqueue(msg)
}

func (t *telegramImpl) TradeClosed(e strategy.TradeClosedEvent) {
	emoji := "🔴"
	if e.RealizedPnL >= 0 {
		emoji = "🟢"
	}
	msg := fmt.Sprintf(
		"%s CLOSE <b>%s</b> | reason: %s | exit: %.4f | total PnL: %.2f USDT",
		emoji, e.Symbol, e.Reason, e.ExitPrice, e.RealizedPnL,
	)
	t.enqueue(msg)
}

func (t *telegramImpl) RiskStateChange(e strategy.RiskStateChangeEvent) {
	msg := fmt.Sprintf(
		"⚠️ RISK STATE: %s → <b>%s</b> | risk_pct: %.2f%% | open: %d | dailyPnL%%: %.2f | streak_sl: %d",
		e.From, e.To, e.RiskPct, e.OpenPositions, e.DailyRealizedPnLPct, e.ConsecutiveSL,
	)
	t.enqueue(msg)
}

func (t *telegramImpl) DailySummary(e strategy.DailySummaryEvent) {
	msg := fmt.Sprintf(
		"📊 Day %s: trades %d | win-rate %.1f%% | realized PnL %.2f USDT | open %d | equity %.2f",
		e.Date, e.TradesCount, e.WinRate, e.RealizedPnL, e.OpenPositions, e.Equity,
	)
	t.enqueue(msg)
}

// Errorf is rate-limited per error-prefix. The prefix is the substring
// before the first ':'. Messages with the same prefix within dedupWindow
// collapse to one.
func (t *telegramImpl) Errorf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	key := strings.SplitN(msg, ":", 2)[0]
	t.dedupMu.Lock()
	if last, ok := t.lastErrorSent[key]; ok && time.Since(last) < t.dedupWindow {
		t.dedupMu.Unlock()
		return
	}
	t.lastErrorSent[key] = time.Now()
	t.dedupMu.Unlock()
	t.enqueue("🚨 ERROR: " + msg)
}

// enqueue is a non-blocking send. If the channel is full, the message is
// dropped — better that than blocking the scanner.
func (t *telegramImpl) enqueue(msg string) {
	select {
	case t.events <- msg:
	default:
	}
}

// --- noopTG: zero-overhead implementation when Telegram is disabled ---

type noopTG struct{}

func (noopTG) TradeOpened(strategy.TradeOpenedEvent)         {}
func (noopTG) TPHit(strategy.TPHitEvent)                     {}
func (noopTG) BEMove(strategy.BEMoveEvent)                   {}
func (noopTG) TradeClosed(strategy.TradeClosedEvent)         {}
func (noopTG) RiskStateChange(strategy.RiskStateChangeEvent) {}
func (noopTG) DailySummary(strategy.DailySummaryEvent)       {}
func (noopTG) Errorf(string, ...any)                         {}
func (noopTG) Stop()                                         {}
