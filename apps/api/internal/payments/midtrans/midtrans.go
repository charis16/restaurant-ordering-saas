// Package midtrans is a minimal Midtrans Core API client used to create QRIS
// charges (ADR-047) and to verify the signed notifications Midtrans sends back.
// It talks to the Core API over net/http: no SDK, and no dependency the API does
// not already use.
//
// Only what a QRIS charge and its notification need is implemented. The Server
// Key is used solely for HTTP Basic authentication and is never logged,
// returned, or exposed to a client; the Signature Secret is used solely to
// verify an inbound notification and is never logged either.
package midtrans

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/restaurant-saas/api/internal/config"
)

const (
	// Sandbox and production Core API base URLs (ADR-047). The environment is
	// chosen by config, which pairs the server key's prefix with the environment,
	// so a sandbox credential can never reach production (and the reverse).
	sandboxBaseURL    = "https://api.sandbox.midtrans.com"
	productionBaseURL = "https://api.midtrans.com"
	chargePath        = "/v2/charge"

	// chargeTimeout bounds one charge call. It is shorter than the API's own
	// request timeout so a slow provider surfaces as a clean, retryable error
	// instead of a killed request.
	chargeTimeout = 15 * time.Second

	// maxResponseBytes caps how much of a provider response is read, so a
	// misbehaving provider cannot exhaust memory.
	maxResponseBytes = 1 << 20

	// maxIdempotencyKeyLength is Midtrans' documented Idempotency-Key limit.
	maxIdempotencyKeyLength = 36

	// maxItemNameLength is Midtrans' documented item name limit. A longer name
	// is truncated rather than rejected by the provider.
	maxItemNameLength = 50

	// qrImageAction is the Midtrans action whose url is the hosted QR image the
	// customer is shown and the sandbox simulator takes. The action's url is used
	// exactly as returned and is never reconstructed.
	qrImageAction = "generate-qr-code"

	// maxQRImageBytes caps a fetched QR image, so a misbehaving provider cannot
	// exhaust memory.
	maxQRImageBytes = 2 << 20

	// notificationOverrideHeader pins the webhook Midtrans calls for a charge,
	// overriding the account's dashboard-configured notification URL for that
	// transaction only. It is sent only when one is configured.
	notificationOverrideHeader = "X-Override-Notification"
)

// Error is a provider failure. Transient reports whether the same charge may be
// retried and still succeed (network, timeout, or provider 5xx); a non-transient
// error is a definitive rejection and the charge must not be reused.
type Error struct {
	Transient bool
	Status    int
	Message   string
}

func (e *Error) Error() string {
	if e.Status != 0 {
		return fmt.Sprintf("midtrans: charge failed (status %d): %s", e.Status, e.Message)
	}
	return "midtrans: charge failed: " + e.Message
}

// ChargeRequest is one QRIS charge. OrderID is the caller's stable reference: it
// is sent as both the Midtrans order_id and the Idempotency-Key, so a retry of
// the same reference returns the original charge instead of creating a second.
type ChargeRequest struct {
	OrderID string
	// Amount is the server-derived gross amount in whole rupiah.
	Amount int32
	// Customer is the contact captured at checkout. It is only shown on the
	// Midtrans dashboard, so every field is optional.
	Customer Customer
	// Items are the order's line snapshots. Midtrans requires their totals to
	// equal Amount exactly, and Prices to be whole rupiah with no decimals.
	Items []Item
}

// Customer is the checkout contact recorded on the transaction. It is never
// used for authentication or routing: it exists so the Midtrans dashboard shows
// who the order belongs to.
type Customer struct {
	Name  string
	Phone string
	Email string
}

// Item is one order line as snapshotted at checkout. Price is the unit price in
// whole rupiah; the caller keeps Price × Quantity in step with the charged
// amount.
type Item struct {
	ID       string
	Name     string
	Price    int32
	Quantity int32
}

// Charge is the parsed, validated provider result of a QRIS charge: the
// provider transaction id and the scannable QR payload. They are persisted as
// the payment's provider reference and QR string.
type Charge struct {
	TransactionID string
	QRString      string
	// QRImageURL is the provider's own hosted QR image, taken from the charge
	// response's `generate-qr-code` action. It is used exactly as returned — the
	// frontend shows it directly and the sandbox simulator takes it — and is
	// never fabricated. It is empty when the action is absent or malformed.
	QRImageURL string
}

// Client is a Midtrans Core API client.
type Client struct {
	serverKey string
	// signatureSecret verifies inbound notifications. On existing Midtrans
	// accounts it is the same value as the Server Key.
	signatureSecret string
	baseURL         string
	// notificationURL, when set, is sent on every charge as
	// X-Override-Notification so Midtrans delivers that transaction's
	// notifications to it instead of the dashboard's configured URL. Empty
	// leaves delivery to the dashboard setting.
	notificationURL string
	// snap, when set, routes QRIS charges through BI-SNAP instead of the Core
	// API (ADR-047). It is nil unless the BI-SNAP credentials are configured.
	snap *snapClient
	http *http.Client
}

// New builds a client from configuration. It returns (nil, nil) when Midtrans is
// not configured, in which case online payments are unavailable. When the
// BI-SNAP credentials are present they must be usable: a bad private key is
// reported rather than silently falling back to the Core API.
func New(cfg config.MidtransConfig) (*Client, error) {
	if !cfg.Enabled() {
		return nil, nil
	}

	baseURL := strings.TrimRight(cfg.BaseURL, "/")
	if baseURL == "" {
		baseURL = sandboxBaseURL
		if cfg.Env == "production" {
			baseURL = productionBaseURL
		}
	}

	// The Signature Secret signs notifications; it falls back to the Server Key
	// (their value is the same on existing Midtrans accounts) so a half
	// configured account still verifies consistently.
	signatureSecret := cfg.SignatureSecret
	if signatureSecret == "" {
		signatureSecret = cfg.ServerKey
	}

	// BI-SNAP is opt-in: only a merchant Midtrans activated for it carries the
	// credentials. Present but unusable credentials are an error rather than a
	// quiet fallback to the Core API.
	var snap *snapClient
	if cfg.Snap.Configured() {
		built, err := newSnapClient(cfg.Snap, cfg.Env)
		if err != nil {
			return nil, err
		}
		snap = built
	}

	return &Client{
		serverKey:       cfg.ServerKey,
		signatureSecret: signatureSecret,
		baseURL:         baseURL,
		// Trimmed of a trailing slash so a configured override cannot land on a
		// path that 404s at the edge; empty keeps the dashboard's URL.
		notificationURL: strings.TrimRight(strings.TrimSpace(cfg.NotificationURL), "/"),
		snap:            snap,
		http:            &http.Client{Timeout: chargeTimeout},
	}, nil
}

// actionURL returns the url of the first action with the given name, exactly as
// the provider sent it. A missing, blank, or non-http(s) url yields "": a
// malformed action is never exposed and no url is ever fabricated from the
// transaction id or any other field.
func actionURL(actions []chargeAction, name string) string {
	for _, action := range actions {
		if action.Name != name {
			continue
		}
		if !isWebURL(action.URL) {
			return ""
		}
		return action.URL
	}
	return ""
}

// isWebURL reports whether raw is an absolute http(s) url. It is a shape check
// only — the original string is returned untouched by the caller — so a blank,
// relative, or non-web value can never be surfaced.
func isWebURL(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil {
		return false
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return false
	}
	return parsed.Host != ""
}

// chargePayload is the subset of the Core API charge request this integration
// sends. Gross amount is a string, as the Core API expects. Customer and item
// details are optional: they are recorded on the transaction and shown on the
// Midtrans dashboard, and are omitted entirely when the order carries none.
type chargePayload struct {
	PaymentType        string             `json:"payment_type"`
	TransactionDetails transactionDetails `json:"transaction_details"`
	CustomerDetails    *customerDetails   `json:"customer_details,omitempty"`
	ItemDetails        []itemDetails      `json:"item_details,omitempty"`
}

type transactionDetails struct {
	OrderID     string `json:"order_id"`
	GrossAmount string `json:"gross_amount"`
}

type customerDetails struct {
	FirstName string `json:"first_name,omitempty"`
	Phone     string `json:"phone,omitempty"`
	Email     string `json:"email,omitempty"`
}

type itemDetails struct {
	ID       string `json:"id,omitempty"`
	Name     string `json:"name"`
	Price    int32  `json:"price"`
	Quantity int32  `json:"quantity"`
}

// chargeResponse decodes only the verified QRIS fields this integration reads.
// Midtrans returns more fields; an unlisted one is ignored rather than trusted.
type chargeResponse struct {
	StatusCode        string `json:"status_code"`
	StatusMessage     string `json:"status_message"`
	TransactionID     string `json:"transaction_id"`
	OrderID           string `json:"order_id"`
	GrossAmount       string `json:"gross_amount"`
	Currency          string `json:"currency"`
	PaymentType       string `json:"payment_type"`
	TransactionStatus string `json:"transaction_status"`
	QRString          string `json:"qr_string"`
	// Actions are the customer affordances Midtrans returns, e.g. the hosted QR
	// image. Only the fields the integration reads are decoded.
	Actions []chargeAction `json:"actions"`
}

// chargeAction is one entry of the charge response's `actions[]`.
type chargeAction struct {
	Name   string `json:"name"`
	Method string `json:"method"`
	URL    string `json:"url"`
}

// ChargeQRIS creates one QRIS charge. On success the transaction is returned
// still PENDING at Midtrans; a QRIS payment only becomes PAID once a later
// notification confirms it. Failures are reported as *Error so the caller can
// tell a retryable failure from a definitive rejection.
func (c *Client) ChargeQRIS(ctx context.Context, req ChargeRequest) (Charge, error) {
	if req.OrderID == "" || len(req.OrderID) > maxIdempotencyKeyLength {
		return Charge{}, &Error{Message: "invalid order reference"}
	}

	// BI-SNAP carries the QRIS charge when it is configured (ADR-047); the Core
	// API is the default otherwise.
	if c.snap != nil {
		return c.snap.chargeQRIS(ctx, req)
	}

	payload, err := json.Marshal(chargePayload{
		PaymentType: "qris",
		TransactionDetails: transactionDetails{
			OrderID:     req.OrderID,
			GrossAmount: grossAmount(req.Amount),
		},
		CustomerDetails: customerDetailsFor(req.Customer),
		ItemDetails:     itemDetailsFor(req.Items),
	})
	if err != nil {
		return Charge{}, &Error{Message: "encode request"}
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+chargePath, bytes.NewReader(payload))
	if err != nil {
		return Charge{}, &Error{Message: "build request"}
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("Authorization", "Basic "+basicAuth(c.serverKey))
	// Idempotency-Key (≤36 characters) makes a retry of the same reference return
	// the original charge within the provider's retention window.
	httpReq.Header.Set("Idempotency-Key", req.OrderID)
	// X-Override-Notification pins this charge's notification webhook, so its
	// callback does not depend on the account's dashboard setting. Absent when
	// no override is configured.
	if c.notificationURL != "" {
		httpReq.Header.Set(notificationOverrideHeader, c.notificationURL)
	}

	resp, err := c.http.Do(httpReq)
	if err != nil {
		// Network or timeout: the charge may or may not have been created, so it
		// is retryable and the caller keeps its reservation.
		return Charge{}, &Error{Transient: true, Message: "provider unreachable"}
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return Charge{}, &Error{Transient: true, Message: "read response"}
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// 5xx is the provider failing, and 409 is Midtrans reporting that a
		// request with this Idempotency-Key is still in flight: both leave the
		// charge's existence uncertain, so both are retryable. Any other 4xx is
		// a definitive rejection.
		transient := resp.StatusCode >= 500 || resp.StatusCode == http.StatusConflict
		return Charge{}, &Error{
			Transient: transient,
			Status:    resp.StatusCode,
			Message:   providerMessage(body),
		}
	}

	var parsed chargeResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		// A 2xx reply we cannot parse is ambiguous: treat it as retryable so the
		// same idempotency key is reused rather than a second charge created.
		return Charge{}, &Error{Transient: true, Message: "malformed response"}
	}

	charge, err := validate(parsed, req)
	if err != nil {
		return Charge{}, err
	}
	// The provider's hosted QR image is the customer's QRIS display source and
	// the sandbox simulator's input. It is read from the `generate-qr-code`
	// action, used exactly as returned, and left empty when the action is absent
	// or malformed — the charge itself still succeeds.
	charge.QRImageURL = actionURL(parsed.Actions, qrImageAction)
	return charge, nil
}

// FetchQRImage downloads the provider's hosted QR image at imageURL — a url the
// provider returned with the charge — and returns its bytes and content type.
// The image is fetched server-side so a browser is not blocked by the provider's
// missing CORS header. Only an absolute http(s) url is followed, and only an
// image/* reply is returned, so an error page is never handed back as an image.
//
// shortcut: any absolute http(s) url is followed; no provider-host allowlist,
// upgrade if a stored url could ever originate from untrusted input.
func (c *Client) FetchQRImage(ctx context.Context, imageURL string) ([]byte, string, error) {
	if !isWebURL(imageURL) {
		return nil, "", &Error{Message: "invalid qr image url"}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, imageURL, nil)
	if err != nil {
		return nil, "", &Error{Message: "build request"}
	}
	req.Header.Set("Authorization", "Basic "+basicAuth(c.serverKey))

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, "", &Error{Transient: true, Message: "provider unreachable"}
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, "", &Error{Status: resp.StatusCode, Message: "qr image unavailable"}
	}
	contentType := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(contentType, "image/") {
		return nil, "", &Error{Message: "unexpected qr image type"}
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxQRImageBytes))
	if err != nil {
		return nil, "", &Error{Transient: true, Message: "read response"}
	}
	return body, contentType, nil
}

// validate checks the provider's reply against the verified QRIS contract before
// it is trusted: a 2xx reply is not enough if its contents do not describe a
// pending QRIS charge for this exact order and amount.
func validate(resp chargeResponse, req ChargeRequest) (Charge, error) {
	switch resp.StatusCode {
	case "200", "201":
	default:
		return Charge{}, &Error{Status: 0, Message: providerText(resp.StatusMessage)}
	}
	if resp.PaymentType != "qris" {
		return Charge{}, &Error{Message: "unexpected payment type"}
	}
	if resp.OrderID != req.OrderID {
		return Charge{}, &Error{Message: "order id mismatch"}
	}
	if amount, err := strconv.ParseFloat(resp.GrossAmount, 64); err != nil || amount != float64(req.Amount) {
		return Charge{}, &Error{Message: "amount mismatch"}
	}
	if resp.TransactionStatus != "pending" {
		return Charge{}, &Error{Message: "charge not pending"}
	}
	if resp.TransactionID == "" || resp.QRString == "" {
		return Charge{}, &Error{Message: "incomplete charge"}
	}

	return Charge{
		TransactionID: resp.TransactionID,
		QRString:      resp.QRString,
	}, nil
}

// grossAmount formats whole rupiah the way the Core API expects ("789000.00").
func grossAmount(amount int32) string {
	return strconv.FormatInt(int64(amount), 10) + ".00"
}

// customerDetailsFor maps the order's checkout contact. Nothing captured means
// no object at all, so the provider never records an empty customer.
func customerDetailsFor(customer Customer) *customerDetails {
	if customer.Name == "" && customer.Phone == "" && customer.Email == "" {
		return nil
	}
	return &customerDetails{
		FirstName: customer.Name,
		Phone:     customer.Phone,
		Email:     customer.Email,
	}
}

// itemDetailsFor maps the order's lines. Names are capped at the provider's
// limit; truncating keeps the charge alive where a long menu name would
// otherwise be rejected.
func itemDetailsFor(items []Item) []itemDetails {
	if len(items) == 0 {
		return nil
	}

	details := make([]itemDetails, 0, len(items))
	for _, item := range items {
		details = append(details, itemDetails{
			ID:       item.ID,
			Name:     truncateRunes(item.Name, maxItemNameLength),
			Price:    item.Price,
			Quantity: item.Quantity,
		})
	}
	return details
}

// truncateRunes caps s at max characters — not bytes — so a multi-byte name is
// never cut mid-character.
func truncateRunes(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}

// basicAuth is the Core API's Basic credential: the Server Key as the username
// with an empty password.
func basicAuth(serverKey string) string {
	return base64.StdEncoding.EncodeToString([]byte(serverKey + ":"))
}

// providerMessage extracts only Midtrans' own status_message from an error body,
// so a raw provider payload is never surfaced. Callers map it to a generic
// client message; it is never returned to a customer as-is.
func providerMessage(body []byte) string {
	var parsed struct {
		StatusMessage string `json:"status_message"`
	}
	if err := json.Unmarshal(body, &parsed); err == nil && parsed.StatusMessage != "" {
		return parsed.StatusMessage
	}
	return "provider rejected the request"
}

func providerText(message string) string {
	if message == "" {
		return "provider rejected the request"
	}
	return message
}
