package midtrans

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
)

// The notification signature is the security boundary of webhook handling, so it
// is pinned here directly: the exact field order and encoding, the constant-time
// rejection of a bad or absent signature, and the redaction whitelist.

const testSignatureSecret = "SB-Mid-server-unit-test-secret"

func unitClient() *Client {
	return &Client{signatureSecret: testSignatureSecret}
}

func TestSignatureKeyFollowsMidtransFormula(t *testing.T) {
	c := unitClient()
	orderID, statusCode, gross := "b6f4e8d0-1c2a-4f6e-9a0b-2c3d4e5f6a7b", "200", "789000.00"

	// SHA512(order_id + status_code + gross_amount + Signature Secret), lowercase hex.
	sum := sha512.Sum512([]byte(orderID + statusCode + gross + testSignatureSecret))
	want := hex.EncodeToString(sum[:])

	if got := c.SignatureKey(orderID, statusCode, gross); got != want {
		t.Fatalf("SignatureKey = %q, want %q", got, want)
	}
	if len(want) != 128 {
		t.Fatalf("signature length = %d, want 128 hex characters for SHA512", len(want))
	}
}

func TestVerifyNotification(t *testing.T) {
	c := unitClient()
	base := Notification{
		OrderID:           "b6f4e8d0-1c2a-4f6e-9a0b-2c3d4e5f6a7b",
		StatusCode:        "200",
		GrossAmount:       "789000.00",
		TransactionID:     "txn-1",
		TransactionStatus: "settlement",
		PaymentType:       "qris",
		Currency:          "IDR",
	}

	signed := base
	signed.SignatureKey = c.SignatureKey(base.OrderID, base.StatusCode, base.GrossAmount)

	t.Run("a valid signature verifies", func(t *testing.T) {
		if !c.VerifyNotification(signed) {
			t.Fatal("VerifyNotification = false, want true for a correctly signed notification")
		}
	})

	t.Run("an upper-cased signature still verifies", func(t *testing.T) {
		upper := signed
		upper.SignatureKey = strings.ToUpper(signed.SignatureKey)
		if !c.VerifyNotification(upper) {
			t.Fatal("VerifyNotification = false, want true: the comparison is case-insensitive on hex")
		}
	})

	t.Run("a missing signature is rejected", func(t *testing.T) {
		if c.VerifyNotification(base) {
			t.Fatal("VerifyNotification = true, want false for a missing signature")
		}
	})

	t.Run("a tampered gross amount is rejected", func(t *testing.T) {
		tampered := signed
		tampered.GrossAmount = "1.00"
		if c.VerifyNotification(tampered) {
			t.Fatal("VerifyNotification = true, want false: the signature no longer matches the raw amount")
		}
	})

	t.Run("a signature from another secret is rejected", func(t *testing.T) {
		other := &Client{signatureSecret: "a-different-secret"}
		forged := base
		forged.SignatureKey = other.SignatureKey(base.OrderID, base.StatusCode, base.GrossAmount)
		if c.VerifyNotification(forged) {
			t.Fatal("VerifyNotification = true, want false for a signature made with another secret")
		}
	})
}

func TestParseNotificationRequiresSignatureFields(t *testing.T) {
	c := unitClient()
	valid := signedBody(t, c, "settlement")

	if _, err := ParseNotification(valid); err != nil {
		t.Fatalf("ParseNotification(valid) = %v, want nil", err)
	}

	for name, body := range map[string][]byte{
		"not json":            []byte("{oops"),
		"missing order id":    []byte(`{"status_code":"200","gross_amount":"1.00","transaction_status":"settlement"}`),
		"missing status code": []byte(`{"order_id":"x","gross_amount":"1.00","transaction_status":"settlement"}`),
		"missing gross":       []byte(`{"order_id":"x","status_code":"200","transaction_status":"settlement"}`),
		"missing status":      []byte(`{"order_id":"x","status_code":"200","gross_amount":"1.00"}`),
	} {
		if _, err := ParseNotification(body); err == nil {
			t.Errorf("ParseNotification(%s) = nil, want an error", name)
		}
	}
}

func TestNotificationRedactedOmitsSecrets(t *testing.T) {
	c := unitClient()
	n, err := ParseNotification(signedBody(t, c, "settlement"))
	if err != nil {
		t.Fatalf("ParseNotification: %v", err)
	}

	redacted := n.Redacted()
	for _, secret := range []string{"signature_key", testSignatureSecret, n.SignatureKey} {
		if strings.Contains(string(redacted), secret) {
			t.Errorf("redacted payload contains %q", secret)
		}
	}

	var fields map[string]string
	if err := json.Unmarshal(redacted, &fields); err != nil {
		t.Fatalf("redacted payload is not JSON: %v", err)
	}
	if fields["transaction_status"] != "settlement" {
		t.Errorf("redacted status = %q, want settlement", fields["transaction_status"])
	}
}

// signedBody builds a signed settlement notification as the raw JSON Midtrans
// would send.
func signedBody(t *testing.T, c *Client, status string) []byte {
	t.Helper()

	n := Notification{
		OrderID:           "b6f4e8d0-1c2a-4f6e-9a0b-2c3d4e5f6a7b",
		StatusCode:        "200",
		GrossAmount:       "789000.00",
		TransactionID:     "txn-1",
		TransactionStatus: status,
		PaymentType:       "qris",
		FraudStatus:       "accept",
		Currency:          "IDR",
		SignatureKey:      c.SignatureKey("b6f4e8d0-1c2a-4f6e-9a0b-2c3d4e5f6a7b", "200", "789000.00"),
	}
	body, err := json.Marshal(n)
	if err != nil {
		t.Fatalf("marshal notification: %v", err)
	}
	return body
}

// --- BI-SNAP notifications --------------------------------------------------
//
// The BI-SNAP callback is verified asymmetrically: Midtrans signs the raw body
// with its own private key, so only the public half is ever configured here. The
// tests generate a throwaway pair to produce a genuine signature and pin the
// string-to-sign, the rejection paths, and the redaction whitelist.

const testSnapTimestamp = "2024-03-19T14:30:00+07:00"

// snapNotificationClient stands in for a configured SNAP client holding
// Midtrans' notification public key, and returns the matching signing key.
func snapNotificationClient(t *testing.T) (*rsa.PrivateKey, *Client) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rsa key: %v", err)
	}
	return key, &Client{snap: &snapClient{notificationPublicKey: &key.PublicKey}}
}

// signSnapNotification produces the X-SIGNATURE Midtrans would send over body.
func signSnapNotification(t *testing.T, key *rsa.PrivateKey, timestamp string, body []byte) string {
	t.Helper()
	digest := sha256.Sum256([]byte(snapNotificationStringToSign(timestamp, body)))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatalf("sign notification: %v", err)
	}
	return base64.StdEncoding.EncodeToString(signature)
}

func TestSnapNotificationStringToSign(t *testing.T) {
	// "{}" hashes to a well-known SHA-256 digest, so the expected string is fixed.
	got := snapNotificationStringToSign(testSnapTimestamp, []byte("{}"))
	const want = "POST:/v1.0/qr/qr-mpm-notify:44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a:2024-03-19T14:30:00+07:00"
	if got != want {
		t.Errorf("stringToSign = %q, want %q", got, want)
	}
}

func TestVerifySnapNotification(t *testing.T) {
	key, c := snapNotificationClient(t)
	body := []byte(`{"originalReferenceNo":"ref-1","originalPartnerReferenceNo":"b6f4e8d0-1c2a-4f6e-9a0b-2c3d4e5f6a7b","latestTransactionStatus":"00","amount":{"value":"789000.00","currency":"IDR"}}`)
	signature := signSnapNotification(t, key, testSnapTimestamp, body)

	t.Run("a valid signature verifies", func(t *testing.T) {
		if !c.VerifySnapNotification(testSnapTimestamp, signature, body) {
			t.Fatal("VerifySnapNotification = false, want true for a correctly signed notification")
		}
	})

	t.Run("a missing signature is rejected", func(t *testing.T) {
		if c.VerifySnapNotification(testSnapTimestamp, "", body) {
			t.Fatal("VerifySnapNotification = true, want false for a missing signature")
		}
	})

	t.Run("a missing timestamp is rejected", func(t *testing.T) {
		if c.VerifySnapNotification("", signature, body) {
			t.Fatal("VerifySnapNotification = true, want false for a missing timestamp")
		}
	})

	t.Run("a tampered body is rejected", func(t *testing.T) {
		tampered := []byte(strings.Replace(string(body), "789000.00", "1.00", 1))
		if c.VerifySnapNotification(testSnapTimestamp, signature, tampered) {
			t.Fatal("VerifySnapNotification = true, want false: the signature no longer matches the raw body")
		}
	})

	t.Run("a signature over another timestamp is rejected", func(t *testing.T) {
		other := signSnapNotification(t, key, "2024-03-19T15:30:00+07:00", body)
		if c.VerifySnapNotification(testSnapTimestamp, other, body) {
			t.Fatal("VerifySnapNotification = true, want false: the timestamp participates in the string-to-sign")
		}
	})

	t.Run("an unconfigured key is never assumed", func(t *testing.T) {
		bare := &Client{snap: &snapClient{}}
		if bare.VerifySnapNotification(testSnapTimestamp, signature, body) {
			t.Fatal("VerifySnapNotification = true, want false when no notification public key is configured")
		}
	})
}

func TestParseSnapNotificationRequiresSignatureFields(t *testing.T) {
	valid := []byte(`{"originalPartnerReferenceNo":"b6f4e8d0-1c2a-4f6e-9a0b-2c3d4e5f6a7b","latestTransactionStatus":"00"}`)
	if _, err := ParseSnapNotification(valid); err != nil {
		t.Fatalf("ParseSnapNotification(valid) = %v, want nil", err)
	}

	for name, body := range map[string][]byte{
		"not json":            []byte("{oops"),
		"missing partner ref": []byte(`{"latestTransactionStatus":"00"}`),
		"missing status":      []byte(`{"originalPartnerReferenceNo":"x"}`),
	} {
		if _, err := ParseSnapNotification(body); err == nil {
			t.Errorf("ParseSnapNotification(%s) = nil, want an error", name)
		}
	}
}

func TestSnapNotificationRedacted(t *testing.T) {
	n, err := ParseSnapNotification([]byte(`{"originalReferenceNo":"ref-1","originalPartnerReferenceNo":"p-1","latestTransactionStatus":"00","transactionStatusDesc":"Success"}`))
	if err != nil {
		t.Fatalf("ParseSnapNotification: %v", err)
	}

	var fields map[string]string
	if err := json.Unmarshal(n.Redacted(), &fields); err != nil {
		t.Fatalf("redacted payload is not JSON: %v", err)
	}
	if fields["latest_transaction_status"] != "00" || fields["original_partner_reference_no"] != "p-1" {
		t.Errorf("redacted fields = %v, want the whitelisted values", fields)
	}
}
