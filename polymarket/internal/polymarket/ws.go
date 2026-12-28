package polymarket

import (
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"example.com/trading-bots/polymarket/internal/logger"
	"github.com/gorilla/websocket"
)

const (
	WSMarketURL = "wss://ws-subscriptions-clob.polymarket.com/ws/market"
	WSUserURL   = "wss://ws-subscriptions-clob.polymarket.com/ws/user"

	pingInterval   = 30 * time.Second
	reconnectDelay = 1 * time.Second
	maxReconnect   = 30 * time.Second
)

// WSHandler is called for each received message
type WSHandler func(eventType string, data json.RawMessage)

// WSClient manages a WebSocket connection with auto-reconnect
type WSClient struct {
	mu           sync.Mutex
	conn         *websocket.Conn
	url          string
	auth         *Auth
	log          *logger.Logger
	handler      WSHandler
	assetIDs     []string
	marketIDs    []string
	channelType  string // "market" or "user"
	done         chan struct{}
	reconnecting bool
}

// NewMarketWSClient creates a WebSocket client for market data (public)
func NewMarketWSClient(log *logger.Logger, assetIDs []string, handler WSHandler) *WSClient {
	return &WSClient{
		url:         WSMarketURL,
		log:         log,
		handler:     handler,
		assetIDs:    assetIDs,
		channelType: "market",
		done:        make(chan struct{}),
	}
}

// NewUserWSClient creates a WebSocket client for user events (authenticated)
func NewUserWSClient(auth *Auth, log *logger.Logger, marketIDs []string, handler WSHandler) *WSClient {
	return &WSClient{
		url:         WSUserURL,
		auth:        auth,
		log:         log,
		handler:     handler,
		marketIDs:   marketIDs,
		channelType: "user",
		done:        make(chan struct{}),
	}
}

// Connect establishes the WebSocket connection
func (ws *WSClient) Connect() error {
	ws.mu.Lock()
	defer ws.mu.Unlock()

	conn, _, err := websocket.DefaultDialer.Dial(ws.url, nil)
	if err != nil {
		return fmt.Errorf("ws dial %s: %w", ws.url, err)
	}
	ws.conn = conn

	// Send subscription message
	sub := map[string]interface{}{
		"type": ws.channelType,
	}

	if ws.channelType == "market" && len(ws.assetIDs) > 0 {
		sub["assets_ids"] = ws.assetIDs
	}

	if ws.channelType == "user" {
		if ws.auth != nil {
			sub["auth"] = ws.auth.WSAuthPayload()
		}
		if len(ws.marketIDs) > 0 {
			sub["markets"] = ws.marketIDs
		}
	}

	if err := conn.WriteJSON(sub); err != nil {
		conn.Close()
		return fmt.Errorf("ws subscribe: %w", err)
	}

	ws.log.Info("WebSocket connected: %s (%s channel)", ws.url, ws.channelType)

	go ws.readLoop()
	go ws.pingLoop()

	return nil
}

// Subscribe adds more asset IDs to the subscription
func (ws *WSClient) Subscribe(assetIDs []string) error {
	ws.mu.Lock()
	defer ws.mu.Unlock()

	if ws.conn == nil {
		return fmt.Errorf("not connected")
	}

	msg := map[string]interface{}{
		"assets_ids": assetIDs,
		"operation":  "subscribe",
	}

	ws.assetIDs = append(ws.assetIDs, assetIDs...)
	return ws.conn.WriteJSON(msg)
}

// Unsubscribe removes asset IDs from the subscription
func (ws *WSClient) Unsubscribe(assetIDs []string) error {
	ws.mu.Lock()
	defer ws.mu.Unlock()

	if ws.conn == nil {
		return fmt.Errorf("not connected")
	}

	msg := map[string]interface{}{
		"assets_ids": assetIDs,
		"operation":  "unsubscribe",
	}

	return ws.conn.WriteJSON(msg)
}

// Close shuts down the WebSocket connection
func (ws *WSClient) Close() {
	close(ws.done)
	ws.mu.Lock()
	defer ws.mu.Unlock()
	if ws.conn != nil {
		ws.conn.Close()
	}
}

func (ws *WSClient) readLoop() {
	for {
		select {
		case <-ws.done:
			return
		default:
		}

		ws.mu.Lock()
		conn := ws.conn
		ws.mu.Unlock()

		if conn == nil {
			return
		}

		_, message, err := conn.ReadMessage()
		if err != nil {
			select {
			case <-ws.done:
				return
			default:
			}
			ws.log.Warn("ws read error: %v — reconnecting", err)
			ws.reconnect()
			return
		}

		// Parse the message
		var msg struct {
			EventType string          `json:"event_type"`
			Data      json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(message, &msg); err != nil {
			// Try raw array or other format
			ws.handler("raw", message)
			continue
		}

		if ws.handler != nil {
			ws.handler(msg.EventType, msg.Data)
		}
	}
}

func (ws *WSClient) pingLoop() {
	ticker := time.NewTicker(pingInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ws.done:
			return
		case <-ticker.C:
			ws.mu.Lock()
			if ws.conn != nil {
				ws.conn.WriteMessage(websocket.PingMessage, nil)
			}
			ws.mu.Unlock()
		}
	}
}

func (ws *WSClient) reconnect() {
	ws.mu.Lock()
	if ws.reconnecting {
		ws.mu.Unlock()
		return
	}
	ws.reconnecting = true
	ws.mu.Unlock()

	defer func() {
		ws.mu.Lock()
		ws.reconnecting = false
		ws.mu.Unlock()
	}()

	delay := reconnectDelay
	for {
		select {
		case <-ws.done:
			return
		default:
		}

		ws.log.Info("reconnecting in %v...", delay)
		time.Sleep(delay)

		if err := ws.Connect(); err != nil {
			ws.log.Error("reconnect failed: %v", err)
			delay = delay * 2
			if delay > maxReconnect {
				delay = maxReconnect
			}
			continue
		}

		ws.log.Info("reconnected successfully")
		return
	}
}
