package polymarket

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strconv"
	"time"
)

// Auth handles Polymarket CLOB API authentication (L2 - HMAC)
type Auth struct {
	address    string
	apiKey     string
	apiSecret  string
	passphrase string
}

// NewAuth creates an L2 authenticator
func NewAuth(address, apiKey, apiSecret, passphrase string) *Auth {
	return &Auth{
		address:    address,
		apiKey:     apiKey,
		apiSecret:  apiSecret,
		passphrase: passphrase,
	}
}

// SignRequest adds L2 authentication headers to an HTTP request
func (a *Auth) SignRequest(req *http.Request, body string) {
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	method := req.Method
	path := req.URL.Path

	// HMAC-SHA256: timestamp + method + path + body
	message := timestamp + method + path + body

	mac := hmac.New(sha256.New, []byte(a.apiSecret))
	mac.Write([]byte(message))
	signature := hex.EncodeToString(mac.Sum(nil))

	req.Header.Set("POLY_ADDRESS", a.address)
	req.Header.Set("POLY_SIGNATURE", signature)
	req.Header.Set("POLY_TIMESTAMP", timestamp)
	req.Header.Set("POLY_API_KEY", a.apiKey)
	req.Header.Set("POLY_PASSPHRASE", a.passphrase)
	req.Header.Set("Content-Type", "application/json")
}

// WSAuthPayload returns the auth payload for WebSocket user channel
func (a *Auth) WSAuthPayload() map[string]string {
	return map[string]string{
		"apiKey":     a.apiKey,
		"secret":     a.apiSecret,
		"passphrase": a.passphrase,
	}
}

// Address returns the signer address
func (a *Auth) Address() string {
	return a.address
}

// String returns a safe representation (no secrets)
func (a *Auth) String() string {
	return fmt.Sprintf("Auth{address=%s, apiKey=%s...}", a.address, a.apiKey[:8])
}
