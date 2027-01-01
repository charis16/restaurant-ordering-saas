package midtrans

// BI-SNAP (Standar Nasional Open API Pembayaran) QRIS MPM client (ADR-047).
// Midtrans activates BI-SNAP per merchant; when the credentials are absent the
// Core API client is used instead (see Client.ChargeQRIS).
//
// The flow is two-step. An access token is minted once and cached, then every QR
// generate is signed with the merchant's client secret. Two signature schemes
// are involved, both fixed by SNAP:
//
//   - Access token (asymmetric): base64(RSA-SHA256("<ClientID>|<timestamp>"))
//     signed with the merchant's own private key.
//   - Transactional (symmetric): base64(HMAC-SHA512(stringToSign, clientSecret))
//     where stringToSign is "<METHOD>:<path>:<accessToken>:<hex SHA-256 of the
//     body>:<timestamp>".
//
// The private key and the client secret are never logged, and the raw provider
// payload is never surfaced — only its own responseMessage is.

import (
	"bytes"
	"context"
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/restaurant-saas/api/internal/config"
)

const (
	// BI-SNAP base URLs. Both the access-token and every transactional call go
	// to the same host; only the account-linking ("Get Auth Code") flow uses a
	// different host, and this integration does not link accounts.
	snapSandboxBaseURL    = "https://merchants.sbx.midtrans.com"
	snapProductionBaseURL = "https://merchants.midtrans.com"
	snapAccessTokenPath   = "/v1.0/access-token/b2b"
	snapQRMpmGeneratePath = "/v1.0/qr/qr-mpm-generate"

	// snapSuccessCode and snapProcessingCode are the BI-SNAP response codes for
	// a generated QR and a QR still being created. Every other code is a
	// rejection.
	snapSuccessCode    = "2004700"
	snapProcessingCode = "2024700"

	// snapTokenSkew refreshes the access token before it expires, so an
	// in-flight request never races the token's own deadline.
	snapTokenSkew = 60 * time.Second
	// snapDefaultTokenTTL applies when the provider omits expiresIn. Midtrans
	// returns 900 seconds; this is a conservative fallback.
	snapDefaultTokenTTL = 15 * time.Minute

	// snapValidityPeriod is how long the generated QR stays payable. It matches
	// the order's QRIS reservation window so the two never disagree.
	snapValidityPeriod = 15 * time.Minute

	// snapDeviceID identifies the API as the caller's device. SNAP requires the
	// field; the API is a server, so a stable identifier is enough.
	snapDeviceID = "restaurant-ordering-api"

	// snapAcquirer is the QRIS acquirer. GOPAY is SNAP's default and produces an
	// interoperable QRIS code any QRIS app can pay.
	snapAcquirer = "gopay"
)

// snapLocation is WIB (UTC+7): Midtrans documents every SNAP timestamp with the
// +07:00 offset, and a fixed zone keeps the format independent of the
// container's tzdata.
var snapLocation = time.FixedZone("WIB", 7*60*60)

// snapClient talks BI-SNAP. It caches one access token for every caller, so the
// token is minted once per lifetime rather than once per charge.
type snapClient struct {
	clientID     string
	clientSecret string
	privateKey   *rsa.PrivateKey
	partnerID    string
	merchantID   string
	channelID    string
	baseURL      string
	http         *http.Client

	// notificationPublicKey verifies the signature Midtrans puts on a BI-SNAP
	// notification. It is Midtrans' key, not the merchant's, and is nil when
	// one is not configured.
	notificationPublicKey *rsa.PublicKey

	// mu guards token: a token fetch is serialised so concurrent charges share
	// one mint instead of stampeding the provider.
	mu    sync.Mutex
	token snapToken
}

// snapToken is a cached B2B access token and the instant it stops being usable.
type snapToken struct {
	value     string
	expiresAt time.Time
}

// newSnapClient builds the BI-SNAP client from configuration. It fails on a
// private key that is not a parsable RSA key, because a merchant who configured
// BI-SNAP must not silently fall back to the Core API and charge the wrong way.
func newSnapClient(cfg config.SnapConfig, env string) (*snapClient, error) {
	key, err := parseRSAPrivateKey(cfg.PrivateKeyPEM)
	if err != nil {
		return nil, err
	}

	// Midtrans' notification public key is optional at this layer: config.Load
	// already rejects a BI-SNAP charge client without one, but the client is
	// also built directly in tests, so an absent key leaves verification
	// unavailable rather than failing the charge.
	var notificationKey *rsa.PublicKey
	if cfg.NotificationPublicKeyPEM != "" {
		parsed, err := parseRSAPublicKey(cfg.NotificationPublicKeyPEM)
		if err != nil {
			return nil, err
		}
		notificationKey = parsed
	}

	baseURL := strings.TrimRight(cfg.BaseURL, "/")
	if baseURL == "" {
		baseURL = snapSandboxBaseURL
		if env == "production" {
			baseURL = snapProductionBaseURL
		}
	}

	return &snapClient{
		clientID:              cfg.ClientID,
		clientSecret:          cfg.ClientSecret,
		privateKey:            key,
		partnerID:             cfg.PartnerID,
		merchantID:            cfg.MerchantID,
		channelID:             cfg.ChannelID,
		baseURL:               baseURL,
		notificationPublicKey: notificationKey,
		http:                  &http.Client{Timeout: chargeTimeout},
	}, nil
}

// parseRSAPrivateKey decodes a PEM RSA private key. PKCS#8 (what
// `openssl genpkey` and `openssl rsa -pubout` produce) is preferred; PKCS#1 is
// accepted too, since older keys use it.
func parseRSAPrivateKey(pemData string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(pemData))
	if block == nil {
		return nil, &Error{Message: "snap private key is not valid PEM"}
	}

	if parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		key, ok := parsed.(*rsa.PrivateKey)
		if !ok {
			return nil, &Error{Message: "snap private key is not RSA"}
		}
		return key, nil
	}
	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return key, nil
	}
	return nil, &Error{Message: "snap private key could not be parsed"}
}

// parseRSAPublicKey decodes a PEM RSA public key. PKIX ("PUBLIC KEY", what
// `openssl rsa -pubout` writes) is preferred; PKCS#1 ("RSA PUBLIC KEY") is
// accepted too.
func parseRSAPublicKey(pemData string) (*rsa.PublicKey, error) {
	block, _ := pem.Decode([]byte(pemData))
	if block == nil {
		return nil, &Error{Message: "snap notification public key is not valid PEM"}
	}

	if parsed, err := x509.ParsePKIXPublicKey(block.Bytes); err == nil {
		key, ok := parsed.(*rsa.PublicKey)
		if !ok {
			return nil, &Error{Message: "snap notification public key is not RSA"}
		}
		return key, nil
	}
	if key, err := x509.ParsePKCS1PublicKey(block.Bytes); err == nil {
		return key, nil
	}
	return nil, &Error{Message: "snap notification public key could not be parsed"}
}

// chargeQRIS creates one QRIS charge through BI-SNAP and maps the reply onto the
// same Charge the Core API path returns, so callers are unchanged. Failures are
// reported as *Error so a retryable failure is told apart from a rejection.
func (c *snapClient) chargeQRIS(ctx context.Context, req ChargeRequest) (Charge, error) {
	token, err := c.accessToken(ctx)
	if err != nil {
		return Charge{}, err
	}

	body, err := json.Marshal(snapQRPayload{
		PartnerReferenceNo: req.OrderID,
		Amount: snapAmount{
			Value:    grossAmount(req.Amount),
			Currency: "IDR",
		},
		MerchantID:     c.merchantID,
		ValidityPeriod: snapTimestamp(time.Now().Add(snapValidityPeriod)),
		AdditionalInfo: &snapAdditionalInfo{Acquirer: snapAcquirer},
	})
	if err != nil {
		return Charge{}, &Error{Message: "encode request"}
	}

	timestamp := snapTimestamp(time.Now())
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+snapQRMpmGeneratePath, bytes.NewReader(body))
	if err != nil {
		return Charge{}, &Error{Message: "build request"}
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+token)
	httpReq.Header.Set("X-TIMESTAMP", timestamp)
	httpReq.Header.Set("X-SIGNATURE", c.symmetricSignature(http.MethodPost, snapQRMpmGeneratePath, token, body, timestamp))
	httpReq.Header.Set("X-PARTNER-ID", c.partnerID)
	httpReq.Header.Set("X-EXTERNAL-ID", req.OrderID)
	httpReq.Header.Set("CHANNEL-ID", c.channelID)
	httpReq.Header.Set("X-DEVICE-ID", snapDeviceID)

	resp, err := c.http.Do(httpReq)
	if err != nil {
		// Network or timeout: the charge may or may not have been created, so it
		// is retryable and the caller keeps its reservation.
		return Charge{}, &Error{Transient: true, Message: "provider unreachable"}
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return Charge{}, &Error{Transient: true, Message: "read response"}
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Charge{}, &Error{
			Transient: resp.StatusCode >= 500,
			Status:    resp.StatusCode,
			Message:   snapMessage(raw),
		}
	}

	return validateSnapCharge(raw, req)
}

// accessToken returns a live access token, minting one when the cache is empty
// or near expiry. A failed mint is returned as *Error and never cached, so the
// next charge retries.
func (c *snapClient) accessToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.token.value != "" && time.Now().Add(snapTokenSkew).Before(c.token.expiresAt) {
		return c.token.value, nil
	}

	token, err := c.mintAccessToken(ctx)
	if err != nil {
		return "", err
	}
	c.token = token
	return token.value, nil
}

// mintAccessToken performs the B2B access-token call: an RSA-SHA256 signature
// over "<ClientID>|<timestamp>" proves the caller holds the private key.
func (c *snapClient) mintAccessToken(ctx context.Context) (snapToken, error) {
	timestamp := snapTimestamp(time.Now())
	signature, err := c.asymmetricSignature(timestamp)
	if err != nil {
		return snapToken{}, err
	}

	body := []byte(`{"grant_type":"client_credentials"}`)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+snapAccessTokenPath, bytes.NewReader(body))
	if err != nil {
		return snapToken{}, &Error{Message: "build request"}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-TIMESTAMP", timestamp)
	req.Header.Set("X-SIGNATURE", signature)
	req.Header.Set("X-CLIENT-KEY", c.clientID)

	resp, err := c.http.Do(req)
	if err != nil {
		return snapToken{}, &Error{Transient: true, Message: "provider unreachable"}
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return snapToken{}, &Error{Transient: true, Message: "read response"}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return snapToken{}, &Error{
			Transient: resp.StatusCode >= 500,
			Status:    resp.StatusCode,
			Message:   snapMessage(raw),
		}
	}

	var parsed struct {
		AccessToken string `json:"accessToken"`
		ExpiresIn   string `json:"expiresIn"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || parsed.AccessToken == "" {
		return snapToken{}, &Error{Transient: true, Message: "malformed response"}
	}

	return snapToken{
		value:     parsed.AccessToken,
		expiresAt: time.Now().Add(snapTokenTTL(parsed.ExpiresIn)),
	}, nil
}

// asymmetricSignature signs "<ClientID>|<timestamp>" with the merchant private
// key (SHA256withRSA) for the access-token request.
func (c *snapClient) asymmetricSignature(timestamp string) (string, error) {
	digest := sha256.Sum256([]byte(c.clientID + "|" + timestamp))
	signature, err := rsa.SignPKCS1v15(rand.Reader, c.privateKey, crypto.SHA256, digest[:])
	if err != nil {
		return "", &Error{Message: "sign access token request"}
	}
	return base64.StdEncoding.EncodeToString(signature), nil
}

// symmetricSignature signs the SNAP string-to-sign for a transactional request
// (HMAC_SHA512, keyed by the client secret).
func (c *snapClient) symmetricSignature(method, path, accessToken string, body []byte, timestamp string) string {
	return snapHMACSignature(snapStringToSign(method, path, accessToken, body, timestamp), c.clientSecret)
}

// snapStringToSign builds the SNAP string-to-sign:
// "<METHOD>:<path>:<accessToken>:<hex SHA-256 of the body>:<timestamp>". The
// hash is over the exact bytes sent, so the body must not be re-marshalled after
// signing.
func snapStringToSign(method, path, accessToken string, body []byte, timestamp string) string {
	digest := sha256.Sum256(body)
	return strings.Join([]string{
		method,
		path,
		accessToken,
		hex.EncodeToString(digest[:]),
		timestamp,
	}, ":")
}

// snapHMACSignature returns base64(HMAC-SHA512(payload, clientSecret)).
func snapHMACSignature(payload, clientSecret string) string {
	mac := hmac.New(sha512.New, []byte(clientSecret))
	mac.Write([]byte(payload))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// snapQRPayload is the QRIS MPM generate request body. Only the fields this
// integration needs are sent; the acquirer picks GOPAY.
type snapQRPayload struct {
	PartnerReferenceNo string              `json:"partnerReferenceNo"`
	Amount             snapAmount          `json:"amount"`
	MerchantID         string              `json:"merchantId,omitempty"`
	ValidityPeriod     string              `json:"validityPeriod,omitempty"`
	AdditionalInfo     *snapAdditionalInfo `json:"additionalInfo,omitempty"`
}

type snapAmount struct {
	Value    string `json:"value"`
	Currency string `json:"currency"`
}

type snapAdditionalInfo struct {
	Acquirer string `json:"acquirer,omitempty"`
}

// snapQRResponse decodes only the fields this integration reads; an unlisted
// one is ignored rather than trusted.
type snapQRResponse struct {
	ResponseCode       string `json:"responseCode"`
	ResponseMessage    string `json:"responseMessage"`
	ReferenceNo        string `json:"referenceNo"`
	PartnerReferenceNo string `json:"partnerReferenceNo"`
	QRContent          string `json:"qrContent"`
	QRURL              string `json:"qrUrl"`
}

// validateSnapCharge checks a 200 reply against the verified QRIS contract: a
// successful responseCode and a QR payload for this exact order. The provider's
// qrUrl is used exactly as returned — the browser shows it and the sandbox
// simulator takes it — and is left empty when it is not an http(s) url.
func validateSnapCharge(raw []byte, req ChargeRequest) (Charge, error) {
	var parsed snapQRResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		// A 2xx reply we cannot parse is ambiguous: treat it as retryable so the
		// same reference is reused rather than a second charge created.
		return Charge{}, &Error{Transient: true, Message: "malformed response"}
	}

	switch parsed.ResponseCode {
	case snapSuccessCode:
	case snapProcessingCode:
		return Charge{}, &Error{Transient: true, Message: "charge not ready"}
	default:
		return Charge{}, &Error{Message: providerText(parsed.ResponseMessage)}
	}

	if parsed.PartnerReferenceNo != "" && parsed.PartnerReferenceNo != req.OrderID {
		return Charge{}, &Error{Message: "order id mismatch"}
	}
	if parsed.QRContent == "" {
		return Charge{}, &Error{Message: "incomplete charge"}
	}

	reference := parsed.ReferenceNo
	if reference == "" {
		reference = parsed.PartnerReferenceNo
	}
	if reference == "" {
		return Charge{}, &Error{Message: "incomplete charge"}
	}

	charge := Charge{
		TransactionID: reference,
		QRString:      parsed.QRContent,
	}
	if isWebURL(parsed.QRURL) {
		charge.QRImageURL = parsed.QRURL
	}
	return charge, nil
}

// snapTimestamp renders t the way SNAP expects: ISO-8601 with a numeric offset,
// in WIB.
func snapTimestamp(t time.Time) string {
	return t.In(snapLocation).Format("2006-01-02T15:04:05-07:00")
}

// snapTokenTTL parses the access token's lifetime in seconds. A missing or
// unparsable value falls back to the documented default, and a lifetime shorter
// than the refresh skew is raised to it so the token is not refetched on every
// call.
func snapTokenTTL(raw string) time.Duration {
	seconds, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || seconds <= 0 {
		return snapDefaultTokenTTL
	}
	ttl := time.Duration(seconds) * time.Second
	if ttl < snapTokenSkew*2 {
		return snapTokenSkew * 2
	}
	return ttl
}

// snapMessage extracts only the provider's own responseMessage from an error
// body, so a raw provider payload is never surfaced.
func snapMessage(body []byte) string {
	var parsed struct {
		ResponseMessage string `json:"responseMessage"`
	}
	if err := json.Unmarshal(body, &parsed); err == nil && parsed.ResponseMessage != "" {
		return parsed.ResponseMessage
	}
	return "provider rejected the request"
}
