package tribute

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func computeHMAC(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func TestWebhookBadSignatureDoesNotLogExpectedHMAC(t *testing.T) {
	const secret = "tribute-super-secret-key"
	body := []byte(`{"name":"new_subscription","payload":{"telegram_user_id":123456}}`)
	expectedHMAC := computeHMAC(secret, body)

	var stdLogBuf, slogBuf bytes.Buffer
	origStdLogWriter := log.Writer()
	log.SetOutput(&stdLogBuf)
	t.Cleanup(func() { log.SetOutput(origStdLogWriter) })

	origSlog := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&slogBuf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(origSlog) })

	client := &Client{getAPIKey: func() string { return secret }}
	req := httptest.NewRequest(http.MethodPost, "/webhook/tribute", bytes.NewReader(body))
	req.Header.Set("trbt-signature", "0000000000000000000000000000000000000000000000000000000000000000")
	req.Header.Set("X-Request-Id", "req-tribute-42")
	rec := httptest.NewRecorder()

	client.WebHookHandler().ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}

	combinedLogs := stdLogBuf.String() + "\n" + slogBuf.String()
	if strings.Contains(combinedLogs, expectedHMAC) {
		t.Fatalf("logs leaked expected HMAC signature: %s", combinedLogs)
	}
	if strings.Contains(combinedLogs, secret) {
		t.Fatalf("logs leaked Tribute API secret: %s", combinedLogs)
	}
	if !strings.Contains(slogBuf.String(), "signature mismatch") || !strings.Contains(slogBuf.String(), "req-tribute-42") {
		t.Fatalf("expected non-secret mismatch context in slog output, got: %s", slogBuf.String())
	}
}

func TestWebhookRejectsMissingSignatureAndMissingKey(t *testing.T) {
	body := []byte(`{"name":""}`)

	t.Run("missing signature", func(t *testing.T) {
		client := &Client{getAPIKey: func() string { return "secret" }}
		req := httptest.NewRequest(http.MethodPost, "/webhook/tribute", bytes.NewReader(body))
		rec := httptest.NewRecorder()
		client.WebHookHandler().ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401, got %d", rec.Code)
		}
	})

	t.Run("missing api key", func(t *testing.T) {
		client := &Client{getAPIKey: func() string { return "" }}
		req := httptest.NewRequest(http.MethodPost, "/webhook/tribute", bytes.NewReader(body))
		req.Header.Set("trbt-signature", computeHMAC("", body))
		rec := httptest.NewRecorder()
		client.WebHookHandler().ServeHTTP(rec, req)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("expected 503 when Tribute API key is empty, got %d", rec.Code)
		}
	})
}

func TestWebhookAcceptsValidSignatureForTestHook(t *testing.T) {
	const secret = "tribute-super-secret-key"
	body := []byte(`{"name":""}`)

	client := &Client{getAPIKey: func() string { return secret }}
	req := httptest.NewRequest(http.MethodPost, "/webhook/tribute", bytes.NewReader(body))
	req.Header.Set("trbt-signature", computeHMAC(secret, body))
	rec := httptest.NewRecorder()

	client.WebHookHandler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid test hook, got %d", rec.Code)
	}
}
