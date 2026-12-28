package wallet

import (
	"crypto/ecdsa"
	"encoding/hex"
	"fmt"
	"math/big"
	"os"
	"strings"
	"sync"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/math"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/signer/core/apitypes"

	"example.com/trading-bots/polymarket/internal/logger"
)

const (
	// CLOB Auth domain
	ClobDomainName    = "ClobAuthDomain"
	ClobDomainVersion = "1"

	// Polymarket Exchange domain
	ExchangeDomainName    = "Polymarket CTF Exchange"
	ExchangeDomainVersion = "1"

	// Polygon Chain ID
	PolygonChainID = 137

	// Signature types
	SigTypeEOA        = 0
	SigTypePolyProxy  = 1
	SigTypeGnosisSafe = 2
)

// Wallet manages the private key and signing operations
type Wallet struct {
	mu         sync.Mutex
	privateKey *ecdsa.PrivateKey
	address    common.Address
	sigType    int
	funder     common.Address
	log        *logger.Logger
}

// New creates a wallet from a hex-encoded private key
func New(privateKeyHex string, sigType int, funderAddr string, log *logger.Logger) (*Wallet, error) {
	// Strip 0x prefix
	keyHex := strings.TrimPrefix(privateKeyHex, "0x")

	privateKey, err := crypto.HexToECDSA(keyHex)
	if err != nil {
		return nil, fmt.Errorf("invalid private key: %w", err)
	}

	publicKey := privateKey.Public()
	publicKeyECDSA, ok := publicKey.(*ecdsa.PublicKey)
	if !ok {
		return nil, fmt.Errorf("error casting public key to ECDSA")
	}

	address := crypto.PubkeyToAddress(*publicKeyECDSA)

	var funder common.Address
	if funderAddr != "" {
		funder = common.HexToAddress(funderAddr)
	} else {
		funder = address
	}

	log.Info("wallet loaded (signature type: %d)", sigType)

	return &Wallet{
		privateKey: privateKey,
		address:    address,
		sigType:    sigType,
		funder:     funder,
		log:        log,
	}, nil
}

// Address returns the wallet address
func (w *Wallet) Address() common.Address {
	return w.address
}

// AddressHex returns the wallet address as hex string
func (w *Wallet) AddressHex() string {
	return w.address.Hex()
}

// FunderAddress returns the funder/proxy address
func (w *Wallet) FunderAddress() common.Address {
	return w.funder
}

// SignatureType returns the signature type for orders
func (w *Wallet) SignatureType() int {
	return w.sigType
}

// SignClobAuth signs a CLOB authentication message (L1 auth for deriving API keys)
func (w *Wallet) SignClobAuth(timestamp string, nonce int) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	typedData := apitypes.TypedData{
		Types: apitypes.Types{
			"EIP712Domain": {
				{Name: "name", Type: "string"},
				{Name: "version", Type: "string"},
				{Name: "chainId", Type: "uint256"},
			},
			"ClobAuth": {
				{Name: "address", Type: "address"},
				{Name: "timestamp", Type: "string"},
				{Name: "nonce", Type: "uint256"},
				{Name: "message", Type: "string"},
			},
		},
		PrimaryType: "ClobAuth",
		Domain: apitypes.TypedDataDomain{
			Name:    ClobDomainName,
			Version: ClobDomainVersion,
			ChainId: (*math.HexOrDecimal256)(big.NewInt(PolygonChainID)),
		},
		Message: apitypes.TypedDataMessage{
			"address":   w.address.Hex(),
			"timestamp": timestamp,
			"nonce":     fmt.Sprintf("%d", nonce),
			"message":   "This message attests that I control the given wallet",
		},
	}

	return w.signTypedData(typedData)
}

// OrderParams holds the parameters for signing an order
type OrderParams struct {
	Salt        string
	Maker       string
	Signer      string
	Taker       string
	TokenID     string
	MakerAmount string
	TakerAmount string
	Expiration  string
	Nonce       string
	FeeRateBps  string
	Side        string // "0" = BUY, "1" = SELL
	SigType     int
}

// SignOrder signs an order using EIP-712 for the Polymarket Exchange
func (w *Wallet) SignOrder(params OrderParams) (string, error) {
	contract := os.Getenv("POLY_EXCHANGE_ADDRESS")
	if !common.IsHexAddress(contract) || common.HexToAddress(contract) == (common.Address{}) {
		return "", fmt.Errorf("POLY_EXCHANGE_ADDRESS must be a nonzero contract address")
	}
	w.mu.Lock()
	defer w.mu.Unlock()

	typedData := apitypes.TypedData{
		Types: apitypes.Types{
			"EIP712Domain": {
				{Name: "name", Type: "string"},
				{Name: "version", Type: "string"},
				{Name: "chainId", Type: "uint256"},
				{Name: "verifyingContract", Type: "address"},
			},
			"Order": {
				{Name: "salt", Type: "uint256"},
				{Name: "maker", Type: "address"},
				{Name: "signer", Type: "address"},
				{Name: "taker", Type: "address"},
				{Name: "tokenId", Type: "uint256"},
				{Name: "makerAmount", Type: "uint256"},
				{Name: "takerAmount", Type: "uint256"},
				{Name: "expiration", Type: "uint256"},
				{Name: "nonce", Type: "uint256"},
				{Name: "feeRateBps", Type: "uint256"},
				{Name: "side", Type: "uint8"},
				{Name: "signatureType", Type: "uint8"},
			},
		},
		PrimaryType: "Order",
		Domain: apitypes.TypedDataDomain{
			Name:              ExchangeDomainName,
			Version:           ExchangeDomainVersion,
			ChainId:           (*math.HexOrDecimal256)(big.NewInt(PolygonChainID)),
			VerifyingContract: contract,
		},
		Message: apitypes.TypedDataMessage{
			"salt":          params.Salt,
			"maker":         params.Maker,
			"signer":        params.Signer,
			"taker":         params.Taker,
			"tokenId":       params.TokenID,
			"makerAmount":   params.MakerAmount,
			"takerAmount":   params.TakerAmount,
			"expiration":    params.Expiration,
			"nonce":         params.Nonce,
			"feeRateBps":    params.FeeRateBps,
			"side":          params.Side,
			"signatureType": fmt.Sprintf("%d", params.SigType),
		},
	}

	return w.signTypedData(typedData)
}

// signTypedData signs EIP-712 typed data and returns hex signature
func (w *Wallet) signTypedData(typedData apitypes.TypedData) (string, error) {
	domainSeparator, err := typedData.HashStruct("EIP712Domain", typedData.Domain.Map())
	if err != nil {
		return "", fmt.Errorf("hash domain: %w", err)
	}

	typedDataHash, err := typedData.HashStruct(typedData.PrimaryType, typedData.Message)
	if err != nil {
		return "", fmt.Errorf("hash typed data: %w", err)
	}

	// EIP-712: \x19\x01 + domainSeparator + structHash
	rawData := []byte{0x19, 0x01}
	rawData = append(rawData, domainSeparator...)
	rawData = append(rawData, typedDataHash...)
	hash := crypto.Keccak256(rawData)

	sig, err := crypto.Sign(hash, w.privateKey)
	if err != nil {
		return "", fmt.Errorf("sign: %w", err)
	}

	// Adjust V value (27/28 for Ethereum)
	if sig[64] < 27 {
		sig[64] += 27
	}

	return "0x" + hex.EncodeToString(sig), nil
}

// BuildAndSignOrder creates a complete signed order ready to submit
func (w *Wallet) BuildAndSignOrder(tokenID string, price, size float64, side string, feeRateBps int) (*SignedOrder, error) {
	// Convert price/size to maker/taker amounts (USDC has 6 decimals)
	// BUY: makerAmount = USDC to spend, takerAmount = shares to receive
	// SELL: makerAmount = shares to sell, takerAmount = USDC to receive
	usdcDecimals := big.NewInt(1_000_000) // 10^6

	var makerAmount, takerAmount *big.Int
	var sideNum string

	priceFloat := big.NewFloat(price)
	sizeFloat := big.NewFloat(size)
	costFloat := new(big.Float).Mul(priceFloat, sizeFloat)

	switch side {
	case "BUY":
		sideNum = "0"
		// makerAmount = cost in USDC (6 decimals)
		costUsdc, _ := new(big.Float).Mul(costFloat, new(big.Float).SetInt(usdcDecimals)).Int(nil)
		makerAmount = costUsdc
		// takerAmount = shares (also 6 decimals in Polymarket)
		sharesRaw, _ := new(big.Float).Mul(sizeFloat, new(big.Float).SetInt(usdcDecimals)).Int(nil)
		takerAmount = sharesRaw
	case "SELL":
		sideNum = "1"
		sharesRaw, _ := new(big.Float).Mul(sizeFloat, new(big.Float).SetInt(usdcDecimals)).Int(nil)
		makerAmount = sharesRaw
		costUsdc, _ := new(big.Float).Mul(costFloat, new(big.Float).SetInt(usdcDecimals)).Int(nil)
		takerAmount = costUsdc
	default:
		return nil, fmt.Errorf("invalid side: %s", side)
	}

	// Generate salt (random nonce)
	salt, err := crypto.GenerateKey()
	if err != nil {
		return nil, fmt.Errorf("generate salt: %w", err)
	}
	saltBig := new(big.Int).SetBytes(crypto.Keccak256(crypto.FromECDSAPub(&salt.PublicKey)))

	params := OrderParams{
		Salt:        saltBig.String(),
		Maker:       w.funder.Hex(),
		Signer:      w.address.Hex(),
		Taker:       (common.Address{}).Hex(),
		TokenID:     tokenID,
		MakerAmount: makerAmount.String(),
		TakerAmount: takerAmount.String(),
		Expiration:  "0", // No expiration (GTC)
		Nonce:       "0",
		FeeRateBps:  fmt.Sprintf("%d", feeRateBps),
		Side:        sideNum,
		SigType:     w.sigType,
	}

	signature, err := w.SignOrder(params)
	if err != nil {
		return nil, fmt.Errorf("sign order: %w", err)
	}

	return &SignedOrder{
		Params:    params,
		Signature: signature,
	}, nil
}

// SignedOrder contains a signed order ready for submission
type SignedOrder struct {
	Params    OrderParams
	Signature string
}
