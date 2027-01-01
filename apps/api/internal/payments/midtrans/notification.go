package midtrans

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// Notification is the subset of a Midtrans HTTP notification this integration
// verifies and acts on. Midtrans sends more fields; an unlisted one is ignored
// rather than trusted, so the provider contract can widen without breaking us.
//
// Every field is kept as its exact original string: gross_amount in particular
// is never parsed to a number, because the signature is computed over the raw
// text Midtrans sent.
type Notification struct {
	OrderID           string `json:"order_id"`
	StatusCode        string `json:"status_code"`
	GrossAmount       string `json:"gross_amount"`
	SignatureKey      string `json:"signature_key"`
	TransactionID     string `json:"transaction_id"`
	TransactionStatus string `json:"transaction_status"`
	PaymentType       string `json:"payment_type"`
	FraudStatus       string `json:"fraud_status"`
	Currency          string `json:"currency"`
}

// ErrMalformedNotification reports a body that is not a usable notification:
// not JSON, or missing a field the signature and matching rules depend on.
var ErrMalformedNotification = errors.New("midtrans: malformed notification")

// ParseNotification decodes a notification body. Unknown fields are accepted
// (the provider contract is wider than we model); the fields the signature and
// matching rules depend on must be present.
func ParseNotification(body []byte) (Notification, error) {
	var n Notification
	if err := json.Unmarshal(body, &n); err != nil {
		return Notification{}, ErrMalformedNotification
	}
	if n.OrderID == "" || n.StatusCode == "" || n.GrossAmount == "" || n.TransactionStatus == "" {
		return Notification{}, ErrMalformedNotification
	}
	return n, nil
}

// SignatureKey computes a Midtrans notification signature:
// SHA512(order_id + status_code + gross_amount + Signature Secret) as lowercase
// hex. The values are the notification's exact original strings.
func (c *Client) SignatureKey(orderID, statusCode, grossAmount string) string {
	sum := sha512.Sum512([]byte(orderID + statusCode + grossAmount + c.signatureSecret))
	return hex.EncodeToString(sum[:])
}

// VerifyNotification reports whether a notification carries a signature that
// matches this account's secret. An absent signature is never valid, and the
// comparison is constant time so a caller cannot learn the expected signature
// from response timing.
func (c *Client) VerifyNotification(n Notification) bool {
	if n.SignatureKey == "" {
		return false
	}
	expected := c.SignatureKey(n.OrderID, n.StatusCode, n.GrossAmount)
	return subtle.ConstantTimeCompare([]byte(strings.ToLower(n.SignatureKey)), []byte(expected)) == 1
}

// Redacted returns the notification fields safe to persist: a fixed whitelist
// with no signature_key and no credential, so a new provider field can never
// leak into a stored payload by default.
func (n Notification) Redacted() []byte {
	encoded, err := json.Marshal(map[string]string{
		"order_id":           n.OrderID,
		"status_code":        n.StatusCode,
		"gross_amount":       n.GrossAmount,
		"transaction_id":     n.TransactionID,
		"transaction_status": n.TransactionStatus,
		"payment_type":       n.PaymentType,
		"fraud_status":       n.FraudStatus,
		"currency":           n.Currency,
	})
	if err != nil {
		return []byte("{}")
	}
	return encoded
}

// --- BI-SNAP notifications --------------------------------------------------
//
// When charges go through BI-SNAP (ADR-047) Midtrans notifies through the
// SNAP-standard callback instead of the Core API one: a different path, a
// different payload, and an asymmetric signature verified with Midtrans' own
// public key. Both schemes are supported side by side; which one is live
// follows from whether the BI-SNAP credentials are configured.

const (
	// snapNotifyPath is the path Midtrans appends to the merchant's registered
	// notification domain for QRIS MPM. It is part of the string-to-sign, so it
	// must match exactly; the SNAP client is not free to choose a nicer path.
	snapNotifyPath = "/v1.0/qr/qr-mpm-notify"
	// snapNotifyMethod is the HTTP method Midtrans delivers it with.
	snapNotifyMethod = http.MethodPost
)

// SnapNotification is the subset of a BI-SNAP QRIS MPM notification this
// integration verifies and acts on. Unknown fields are ignored rather than
// trusted, and the fields the signature and matching rules depend on are kept
// as their exact original strings.
type SnapNotification struct {
	OriginalReferenceNo        string      `json:"originalReferenceNo"`
	OriginalPartnerReferenceNo string      `json:"originalPartnerReferenceNo"`
	LatestTransactionStatus    string      `json:"latestTransactionStatus"`
	TransactionStatusDesc      string      `json:"transactionStatusDesc"`
	Amount                     *snapAmount `json:"amount"`
}

// SnapEnabled reports whether charges are routed through BI-SNAP, and so whether
// Midtrans notifies through the BI-SNAP callback rather than the Core API one.
func (c *Client) SnapEnabled() bool { return c != nil && c.snap != nil }

// ParseSnapNotification decodes a BI-SNAP notification body. Unknown fields are
// accepted; the ones the signature and matching rules depend on must be present.
func ParseSnapNotification(body []byte) (SnapNotification, error) {
	var n SnapNotification
	if err := json.Unmarshal(body, &n); err != nil {
		return SnapNotification{}, ErrMalformedNotification
	}
	if n.OriginalPartnerReferenceNo == "" || n.LatestTransactionStatus == "" {
		return SnapNotification{}, ErrMalformedNotification
	}
	return n, nil
}

// VerifySnapNotification reports whether a notification's X-SIGNATURE was
// produced by Midtrans over the exact body received. The SNAP string-to-sign is
// "<METHOD>:<path>:<lowercase hex SHA-256 of the body>:<X-TIMESTAMP>", signed
// SHA256withRSA with Midtrans' private key and verified here with the public key
// it issued. The whole payload is signed, so a field Midtrans adds later cannot
// invalidate an otherwise genuine notification.
//
// It returns false — never a partial result — when the key is absent, a header
// is missing, or the signature does not match. config.Load guarantees the key is
// present whenever BI-SNAP charging is enabled.
func (c *Client) VerifySnapNotification(timestamp, signature string, body []byte) bool {
	if c.snap == nil || c.snap.notificationPublicKey == nil || timestamp == "" || signature == "" {
		return false
	}
	decoded, err := base64.StdEncoding.DecodeString(signature)
	if err != nil {
		return false
	}
	digest := sha256.Sum256([]byte(snapNotificationStringToSign(timestamp, body)))
	return rsa.VerifyPKCS1v15(c.snap.notificationPublicKey, crypto.SHA256, digest[:], decoded) == nil
}

// snapNotificationStringToSign builds the SNAP string-to-sign for a
// notification, whose EndpointUrl is the path Midtrans appended to the
// registered notification domain.
func snapNotificationStringToSign(timestamp string, body []byte) string {
	sum := sha256.Sum256(body)
	return strings.Join([]string{
		snapNotifyMethod,
		snapNotifyPath,
		hex.EncodeToString(sum[:]),
		timestamp,
	}, ":")
}

// Redacted returns the BI-SNAP notification fields safe to persist, mirroring
// the Core API notification's fixed whitelist.
func (n SnapNotification) Redacted() []byte {
	encoded, err := json.Marshal(map[string]string{
		"original_reference_no":         n.OriginalReferenceNo,
		"original_partner_reference_no": n.OriginalPartnerReferenceNo,
		"latest_transaction_status":     n.LatestTransactionStatus,
		"transaction_status_desc":       n.TransactionStatusDesc,
	})
	if err != nil {
		return []byte("{}")
	}
	return encoded
}
