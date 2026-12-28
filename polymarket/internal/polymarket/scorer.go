package polymarket

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"example.com/trading-bots/polymarket/internal/logger"
)

// AIScorer evaluates market questions using a cheap LLM
type AIScorer struct {
	apiKey   string
	model    string
	endpoint string
	log      *logger.Logger
	enabled  bool
}

// ScoreResult contains the AI's probability estimate
type ScoreResult struct {
	Question      string  `json:"question"`
	AIProbability float64 `json:"ai_probability"` // AI's estimate (0-1)
	MarketPrice   float64 `json:"market_price"`   // Current market price
	Edge          float64 `json:"edge"`           // AI prob - market price
	Confidence    string  `json:"confidence"`     // low/medium/high
	Reasoning     string  `json:"reasoning"`
	ShouldBuy     bool    `json:"should_buy"`
}

// NewAIScorer creates an AI market scorer
func NewAIScorer(log *logger.Logger) *AIScorer {
	apiKey := os.Getenv("OPENAI_API_KEY")
	if apiKey == "" {
		log.Info("AI scorer disabled — no OPENAI_API_KEY set")
		return &AIScorer{enabled: false, log: log}
	}

	model := os.Getenv("AI_SCORER_MODEL")
	if model == "" {
		model = "gpt-5.2"
	}

	return &AIScorer{
		apiKey:   apiKey,
		model:    model,
		endpoint: "https://api.openai.com/v1/chat/completions",
		log:      log,
		enabled:  true,
	}
}

// IsEnabled returns whether AI scoring is available
func (s *AIScorer) IsEnabled() bool {
	return s.enabled
}

// ScoreMarket evaluates a market question and returns probability estimate
func (s *AIScorer) ScoreMarket(ctx context.Context, question string, marketPrice float64, endDate string) (*ScoreResult, error) {
	if !s.enabled {
		return nil, fmt.Errorf("AI scorer not enabled")
	}

	prompt := fmt.Sprintf(`You are a prediction market analyst. Evaluate this market:

Question: "%s"
Current market price: $%.3f (implies %.1f%% probability)
Market closes: %s
Current date: %s

Respond ONLY with a JSON object (no markdown, no explanation outside JSON):
{
  "probability": <your estimate 0.0 to 1.0>,
  "confidence": "<low|medium|high>",
  "reasoning": "<one sentence>"
}

Be calibrated. Consider base rates. If uncertain, say so.`,
		question, marketPrice, marketPrice*100, endDate, time.Now().UTC().Format("2006-01-02"))

	reqBody := map[string]interface{}{
		"model": s.model,
		"messages": []map[string]string{
			{"role": "user", "content": prompt},
		},
		"max_tokens":  150,
		"temperature": 0.1, // Low temp = less fantasy, more precise probability estimates
	}

	bodyBytes, _ := json.Marshal(reqBody)

	req, err := http.NewRequestWithContext(ctx, "POST", s.endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+s.apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("AI request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("AI status %d: %s", resp.StatusCode, string(body))
	}

	var result struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("decode AI response: %w", err)
	}

	if len(result.Choices) == 0 {
		return nil, fmt.Errorf("no AI response")
	}

	// Parse the JSON response
	content := strings.TrimSpace(result.Choices[0].Message.Content)
	content = strings.TrimPrefix(content, "```json")
	content = strings.TrimPrefix(content, "```")
	content = strings.TrimSuffix(content, "```")
	content = strings.TrimSpace(content)

	var aiResult struct {
		Probability float64 `json:"probability"`
		Confidence  string  `json:"confidence"`
		Reasoning   string  `json:"reasoning"`
	}
	if err := json.Unmarshal([]byte(content), &aiResult); err != nil {
		// Try to extract probability from text
		return nil, fmt.Errorf("parse AI response: %w (content: %s)", err, content[:min(len(content), 100)])
	}

	edge := aiResult.Probability - marketPrice
	shouldBuy := edge > 0.02 && aiResult.Confidence != "low" // At least 2% edge with medium+ confidence

	return &ScoreResult{
		Question:      question,
		AIProbability: aiResult.Probability,
		MarketPrice:   marketPrice,
		Edge:          edge,
		Confidence:    aiResult.Confidence,
		Reasoning:     aiResult.Reasoning,
		ShouldBuy:     shouldBuy,
	}, nil
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// BatchScore scores multiple markets efficiently
func (s *AIScorer) BatchScore(ctx context.Context, markets []Market, maxPrice float64) []ScoreResult {
	var results []ScoreResult

	for _, m := range markets {
		select {
		case <-ctx.Done():
			return results
		default:
		}

		prices := parsePricesHelper(m.OutcomePrices)
		if len(prices) == 0 {
			continue
		}

		for _, price := range prices {
			if price > maxPrice || price <= 0 {
				continue
			}

			score, err := s.ScoreMarket(ctx, m.Question, price, m.EndDateISO)
			if err != nil {
				s.log.Debug("AI score failed for %s: %v", m.Slug, err)
				continue
			}

			results = append(results, *score)

			// Rate limit — max 1 request per second to be nice
			time.Sleep(1 * time.Second)
		}
	}

	return results
}

func parsePricesHelper(outcomePrices string) []float64 {
	s := strings.Trim(outcomePrices, "[]")
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	var prices []float64
	for _, p := range parts {
		p = strings.Trim(p, "\" ")
		if v, err := strconv.ParseFloat(p, 64); err == nil {
			prices = append(prices, v)
		}
	}
	return prices
}
