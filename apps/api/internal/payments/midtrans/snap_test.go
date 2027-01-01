package midtrans

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/restaurant-saas/api/internal/config"
)

// BI-SNAP unit tests (ADR-047). The two signature schemes are pinned against the
// worked examples Midtrans publishes, so the crypto is verified without the
// merchant's own key, and the charge flow is exercised against a fake provider.

// snapDocPrivateKey is the sample RSA private key from Midtrans' signature
// documentation, used only to reproduce its worked examples.
const snapDocPrivateKey = `-----BEGIN PRIVATE KEY-----
MIIEvQIBADANBgkqhkiG9w0BAQEFAASCBKcwggSjAgEAAoIBAQCVZu2WHd4z5tbe
fkAWPjbB10Lgvu1CpsuIIVtO/wrrvKeD2LArmYSf5QxeJGG8HYlVYVp8I8/EVqay
JUbcyOd4aMLQFiCambDipecCfI7ecJ0K4+2ZneWOEq9JM91ZnGtwuLVdr1X/4/Nvy
GuNvmLAyfpJkU14yZliAUqJJ656jpM+WfY+hOpcLOzUe2wzx5RV7wYCyMl7/d1iX
33afJc6kbbUaA27yjlPdY6m0+DoZ0NNaRNZS7jzfJFtVXLTg/PgvwMNlMO/5ZywB
WIOfWsD+MHUC6P9QYrHai8ZwEf9r+GivlNsAFs4NTpw9MdPngrexJm29k1Xh4UMHV
//jB1/AgMBAAECggEADcXGyitns/4oOauGyeYjUxw+eIxxP88zfRGiIralMZUbFi7w
Epzc2oaZbMZK0jYg1mOanU4J1a4tQMfp7+l/WRzDNL6Nc+MOKN6lXJfR7dSQzZO0
cBBbvIyhZwymb5/ZUbNdWM0UjvnbE6d0rsTpwp77+TMxYpynDJ9U2S70ySxefGi7
x4rK02/8xmj1fY/Ls+uoYhF4IbGJIkFvrlAdWyFvv6sCGBYxl5sPuitgQxPvYc7d
S7HE+6nZ+wWgoIXjC4CfxHBa9u3dfu3XAnPY3xpnVsbxCAH9OOIrZPY0C/Pqgj+E
ElCBChUzDiedV3XipKUweDA+64sNm5NjqlqU8QKBgQDFf5a9vHVf9r2CTOgmz5wT
rK7aTwKwCNC4zpZUxDR8k7AV2gTelabpPWqUMZyRMUPs2hyBvhEWVNKxx3qs7BAV
pmcttuS5/dLNVdhNPUC2IgZqf3jWH2aS3lkci8DATQCphrEXZ3jrNaIRtrSCkflE
+yY8YP8b7ObktgvHz39JMQKBgQDBqCsMmOsQAveIQk5FGAMxsFU9G7OIBFHoxpwk
KUCjoqGxM+YQqDvcVeXNd/HdLnmR05//eoONemuDyYy8XRoud4tpaRKU/FK706Wd
ljztB5rn2+cdUbmcU0fZiRQk+WuXsopZn3GUNvA/fQOW9qs7B5Rm5W71FeGkZgsv
lAUlrwKBgQCUgFFaLWCcXa01UpqkxCp5aLi5EfvVXWuD6mKDLlzA51PZums66o/sh
O+kqoEtczu91mrk64NxpSof3vxRFdcqUEr4xrLJXx+oocnYmhwUVxU38s1rQ4UfHe
0nV7YBYmUDE3IJRRZY1aUdaKHmI9iok6e2csCfwMwEYRYOkekFoQKBgCyyOa1gpfA
+Hw+N7i64ShRv1FyURi2Agb8uB9+4vbiG0rbpeZIioh5KnQ19P4+DKH/lzinTBwXi
WWpDXH4lJuPOp5ierbFBQ38ibDkg8dLrTG9zK7ZypFpWRmEI6GNYReLvTEs/J6HD
xFOC8Q8ow4COUUwmbCOY90lQXAiRK1b1AoGAScK1db9X5Ct+JtnjYyziGYLwyPhH
CQIVmEDfuvbMs74woQsrBm3dBB3b2vf9pqcSZB4WAbTQ3wCdxCJKg6MN6eXBO1M1
lcIpZjCDyiXXi7PozNmkasRDUyDFwxlnyDLdRHL3FD+dh6do32FwGLBQu256RIyM
B13qIuqrc91Z0hM=
-----END PRIVATE KEY-----
`

// TestSnapAsymmetricSignatureMatchesDocs reproduces Midtrans' access-token
// example: base64(RSA-SHA256("ClientID|timestamp")).
func TestSnapAsymmetricSignatureMatchesDocs(t *testing.T) {
	key, err := parseRSAPrivateKey(snapDocPrivateKey)
	if err != nil {
		t.Fatalf("parseRSAPrivateKey: %v", err)
	}
	c := &snapClient{clientID: "G1234325-SNAP", privateKey: key}

	got, err := c.asymmetricSignature("2023-07-31T07:10:00+07:00")
	if err != nil {
		t.Fatalf("asymmetricSignature: %v", err)
	}
	const want = "iv5YorKVVFOFS59l0HChDvPe+HeoE/jY5CfVgCg5i16nj5/DVnKg49ilkv8PyeU7y38apHhgO+cUrvkfUs5BhDD69yLn7xp8hzN9RcR0UDy5+nCrQ3GGCVSzZJvlEXN+TB0j4Q6pMsjrq4+YRoyDa4mTlsjJTU9aGjLRFBYgY4MyMQ5x11JyLnoFwbS8TJ5e/q4mUozrp49VyHe7OQSFnJNwvMSFrDyAIxoOK0IZQIlY29PaDIFcWoR+RJAY42H2FryjJcPpNfeercbkj9jsBLV3wmEKiNoN6lgFFLk5QicDnAAQzL45s92EYeCqDNuTTJOydaJbUqEo1d/ZPVNBtQ=="
	if got != want {
		t.Errorf("access-token signature = %q, want %q", got, want)
	}
}

// TestSnapSymmetricSignatureMatchesDocs reproduces Midtrans' transactional
// example: base64(HMAC-SHA512(stringToSign, clientSecret)).
func TestSnapSymmetricSignatureMatchesDocs(t *testing.T) {
	const stringToSign = "POST:/v1.0/debit/payment-host-to-host:gp9HjjEj813Y9JGoqwOeOPWbnt4CupvIJbU1Mmu4a11MNDZ7Sg5u9a:56fa5f4999ad8014de49d7898c1d1d53472569db8999de3c1b752a0dd181e98c:2020-01-01T00:00:00+07:00"

	got := snapHMACSignature(stringToSign, "fdppqbF5wq7vVegyvsV1CROMv646nJ7A")
	const want = "FSlidRHe4ow9qppNifGVQNcdv67lBjgCiP0BHylh+IKXo4fs2rHaGsFNUY0N8t0rPlZs4iAHAOCDklnCccwuJw=="
	if got != want {
		t.Errorf("transactional signature = %q, want %q", got, want)
	}
}

// TestSnapStringToSign pins the string-to-sign layout, including the lowercase
// hex SHA-256 of the request body.
func TestSnapStringToSign(t *testing.T) {
	// "{}" hashes to a well-known SHA-256 digest, so the expected string is fixed.
	got := snapStringToSign("POST", snapQRMpmGeneratePath, "TOKEN", []byte("{}"), "2024-03-19T14:30:00+07:00")
	const want = "POST:/v1.0/qr/qr-mpm-generate:TOKEN:44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a:2024-03-19T14:30:00+07:00"
	if got != want {
		t.Errorf("stringToSign = %q, want %q", got, want)
	}
}

func TestParseRSAPrivateKey(t *testing.T) {
	key, err := parseRSAPrivateKey(snapDocPrivateKey)
	if err != nil {
		t.Fatalf("valid PKCS#8 key rejected: %v", err)
	}
	if key.N.BitLen() < 2048 {
		t.Errorf("key size = %d bits, want at least 2048", key.N.BitLen())
	}

	for name, pemData := range map[string]string{
		"empty":       "",
		"not pem":     "hello",
		"wrong block": "-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----\n",
	} {
		if _, err := parseRSAPrivateKey(pemData); err == nil {
			t.Errorf("%s: want an error, got nil", name)
		}
	}
}

func TestSnapTokenTTL(t *testing.T) {
	if got := snapTokenTTL("900"); got != 15*time.Minute {
		t.Errorf("snapTokenTTL(900) = %v, want 15m", got)
	}
	for _, raw := range []string{"", "abc", "0", "-5"} {
		if got := snapTokenTTL(raw); got != snapDefaultTokenTTL {
			t.Errorf("snapTokenTTL(%q) = %v, want the default %v", raw, got, snapDefaultTokenTTL)
		}
	}
	if got := snapTokenTTL("10"); got != snapTokenSkew*2 {
		t.Errorf("snapTokenTTL(10) = %v, want the refresh floor %v", got, snapTokenSkew*2)
	}
}

func TestValidateSnapCharge(t *testing.T) {
	req := ChargeRequest{OrderID: testOrderID, Amount: 1000}

	t.Run("maps a successful reply", func(t *testing.T) {
		raw := []byte(`{"responseCode":"2004700","referenceNo":"ref-1","partnerReferenceNo":"` + testOrderID + `","qrContent":"PAYLOAD","qrUrl":"https://example.test/qr.png"}`)
		charge, err := validateSnapCharge(raw, req)
		if err != nil {
			t.Fatalf("validateSnapCharge: %v", err)
		}
		if charge.TransactionID != "ref-1" || charge.QRString != "PAYLOAD" || charge.QRImageURL != "https://example.test/qr.png" {
			t.Errorf("charge = %+v, want the mapped provider fields", charge)
		}
	})

	t.Run("treats a processing reply as retryable", func(t *testing.T) {
		_, err := validateSnapCharge([]byte(`{"responseCode":"2024700"}`), req)
		var providerErr *Error
		if !errors.As(err, &providerErr) || !providerErr.Transient {
			t.Fatalf("err = %v, want a transient *Error", err)
		}
	})

	t.Run("rejects a failed response code", func(t *testing.T) {
		_, err := validateSnapCharge([]byte(`{"responseCode":"4004702","responseMessage":"Missing mandatory field"}`), req)
		var providerErr *Error
		if !errors.As(err, &providerErr) || providerErr.Transient {
			t.Fatalf("err = %v, want a non-transient *Error", err)
		}
		if providerErr.Message != "Missing mandatory field" {
			t.Errorf("message = %q, want the provider's own responseMessage", providerErr.Message)
		}
	})

	t.Run("rejects an order id mismatch", func(t *testing.T) {
		raw := []byte(`{"responseCode":"2004700","partnerReferenceNo":"someone-else","qrContent":"P"}`)
		if _, err := validateSnapCharge(raw, req); err == nil {
			t.Fatal("want an error for a mismatched partnerReferenceNo")
		}
	})

	t.Run("rejects a reply with no QR payload", func(t *testing.T) {
		raw := []byte(`{"responseCode":"2004700","referenceNo":"ref-1","partnerReferenceNo":"` + testOrderID + `"}`)
		if _, err := validateSnapCharge(raw, req); err == nil {
			t.Fatal("want an error for a missing qrContent")
		}
	})

	t.Run("drops a non-web qr url", func(t *testing.T) {
		raw := []byte(`{"responseCode":"2004700","referenceNo":"ref-1","partnerReferenceNo":"` + testOrderID + `","qrContent":"P","qrUrl":"not-a-url"}`)
		charge, err := validateSnapCharge(raw, req)
		if err != nil {
			t.Fatalf("validateSnapCharge: %v", err)
		}
		if charge.QRImageURL != "" {
			t.Errorf("QRImageURL = %q, want empty for a non-web url", charge.QRImageURL)
		}
	})
}

// TestSnapChargeQRIS drives a whole BI-SNAP charge against a fake provider and
// pins the headers, the signature, and the token cache.
func TestSnapChargeQRIS(t *testing.T) {
	var tokenCalls, chargeCalls int32
	var auth, partner, channel, external, timestamp, signature string
	var body []byte

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case snapAccessTokenPath:
			atomic.AddInt32(&tokenCalls, 1)
			if r.Header.Get("X-CLIENT-KEY") == "" || r.Header.Get("X-SIGNATURE") == "" {
				t.Errorf("access token request is missing its signed headers")
			}
			_, _ = w.Write([]byte(`{"responseCode":"2007300","accessToken":"tok-1","tokenType":"Bearer","expiresIn":"900"}`))
		case snapQRMpmGeneratePath:
			atomic.AddInt32(&chargeCalls, 1)
			auth = r.Header.Get("Authorization")
			partner = r.Header.Get("X-PARTNER-ID")
			channel = r.Header.Get("CHANNEL-ID")
			external = r.Header.Get("X-EXTERNAL-ID")
			timestamp = r.Header.Get("X-TIMESTAMP")
			signature = r.Header.Get("X-SIGNATURE")
			body, _ = io.ReadAll(r.Body)
			_, _ = w.Write([]byte(`{"responseCode":"2004700","referenceNo":"ref-9","partnerReferenceNo":"` + testOrderID + `","qrContent":"QRPAYLOAD","qrUrl":"https://example.test/qr.png"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rsa key: %v", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}
	pemKey := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))

	c, err := newSnapClient(config.SnapConfig{
		ClientID:      "F0CKxnvj-SNAP",
		ClientSecret:  "client-secret",
		PrivateKeyPEM: pemKey,
		PartnerID:     "G249230633",
		MerchantID:    "G249230633",
		ChannelID:     "12345",
		BaseURL:       srv.URL,
	}, "sandbox")
	if err != nil {
		t.Fatalf("newSnapClient: %v", err)
	}

	charge, err := c.chargeQRIS(context.Background(), ChargeRequest{OrderID: testOrderID, Amount: 88500})
	if err != nil {
		t.Fatalf("chargeQRIS: %v", err)
	}
	if charge.TransactionID != "ref-9" || charge.QRString != "QRPAYLOAD" || charge.QRImageURL != "https://example.test/qr.png" {
		t.Errorf("charge = %+v, want the mapped provider fields", charge)
	}

	if auth != "Bearer tok-1" {
		t.Errorf("Authorization = %q, want the minted bearer token", auth)
	}
	if partner != "G249230633" || channel != "12345" || external != testOrderID {
		t.Errorf("headers = (partner %q, channel %q, external %q), want the configured/partner values", partner, channel, external)
	}
	want := snapHMACSignature(snapStringToSign(http.MethodPost, snapQRMpmGeneratePath, "tok-1", body, timestamp), "client-secret")
	if signature != want {
		t.Errorf("X-SIGNATURE = %q, want the signature over the exact body sent", signature)
	}

	// A second charge reuses the cached token instead of minting another.
	if _, err := c.chargeQRIS(context.Background(), ChargeRequest{OrderID: testOrderID, Amount: 88500}); err != nil {
		t.Fatalf("second chargeQRIS: %v", err)
	}
	if got := atomic.LoadInt32(&tokenCalls); got != 1 {
		t.Errorf("access token minted %d times, want 1 (cached)", got)
	}
	if got := atomic.LoadInt32(&chargeCalls); got != 2 {
		t.Errorf("charge calls = %d, want 2", got)
	}
}

func TestNewRoutesToSnapWhenConfigured(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rsa key: %v", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}
	pemKey := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))

	snapCfg := config.SnapConfig{
		ClientID:      "F0CKxnvj-SNAP",
		ClientSecret:  "secret",
		PrivateKeyPEM: pemKey,
		PartnerID:     "G249230633",
		MerchantID:    "G249230633",
		ChannelID:     "12345",
	}

	c, err := New(config.MidtransConfig{ServerKey: "SB-Mid-server-k", Env: "sandbox", Snap: snapCfg})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if c.snap == nil {
		t.Fatal("want BI-SNAP routing when the credentials are configured")
	}
	if c.snap.baseURL != snapSandboxBaseURL {
		t.Errorf("snap baseURL = %q, want the sandbox URL %q", c.snap.baseURL, snapSandboxBaseURL)
	}

	prod, err := New(config.MidtransConfig{ServerKey: "Mid-server-k", Env: "production", Snap: snapCfg})
	if err != nil {
		t.Fatalf("New (production): %v", err)
	}
	if prod.snap.baseURL != snapProductionBaseURL {
		t.Errorf("snap production baseURL = %q, want %q", prod.snap.baseURL, snapProductionBaseURL)
	}

	plain, err := New(config.MidtransConfig{ServerKey: "SB-Mid-server-k", Env: "sandbox"})
	if err != nil {
		t.Fatalf("New (no snap): %v", err)
	}
	if plain.snap != nil {
		t.Error("a client without BI-SNAP credentials must not route to SNAP")
	}
}

func TestNewRejectsUnusableSnapKey(t *testing.T) {
	_, err := New(config.MidtransConfig{
		ServerKey: "SB-Mid-server-k",
		Env:       "sandbox",
		Snap: config.SnapConfig{
			ClientID:      "F0CKxnvj-SNAP",
			ClientSecret:  "secret",
			PrivateKeyPEM: "not-a-pem",
			PartnerID:     "G249230633",
			MerchantID:    "G249230633",
			ChannelID:     "12345",
		},
	})
	if err == nil {
		t.Fatal("want an error for a configured but unusable BI-SNAP private key")
	}
}
