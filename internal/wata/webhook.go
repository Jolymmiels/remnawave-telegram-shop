package wata

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"remnawave-tg-shop-bot/internal/database"
)

// maxWebhookBodyBytes caps the unauthenticated request body; WATA
// notifications are a few hundred bytes.
const maxWebhookBodyBytes = 1 << 20

// keyRefreshInterval limits how often a bad signature can trigger a public key
// re-fetch, so forged webhooks cannot make the bot hammer the WATA API.
const keyRefreshInterval = time.Minute

type PurchaseFinder interface {
	FindById(ctx context.Context, id int64) (*database.Purchase, error)
}

type PurchaseProcessor interface {
	ProcessPurchaseById(ctx context.Context, purchaseId int64) error
}

type WebhookHandler struct {
	client    *Client
	purchases PurchaseFinder
	processor PurchaseProcessor

	mu           sync.Mutex
	publicKey    *rsa.PublicKey
	keyFetchedAt time.Time
}

func NewWebhookHandler(client *Client, purchases PurchaseFinder, processor PurchaseProcessor) *WebhookHandler {
	return &WebhookHandler{
		client:    client,
		purchases: purchases,
		processor: processor,
	}
}

func (h *WebhookHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxWebhookBodyBytes))
	if err != nil {
		slog.Error("wata webhook: read body error", "error", err)
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}

	if err := h.verifySignature(ctx, body, r.Header.Get("X-Signature")); err != nil {
		slog.Warn("wata webhook: invalid signature", "error", err)
		http.Error(w, "invalid signature", http.StatusUnauthorized)
		return
	}

	var payload WebhookPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		slog.Error("wata webhook: unmarshal error", "error", err, "payload", string(body))
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}

	slog.Info("wata webhook received",
		"transaction_id", payload.TransactionID,
		"kind", payload.Kind,
		"status", payload.TransactionStatus,
		"amount", payload.Amount,
		"order_id", payload.OrderID,
	)

	// A declined attempt does not close a payment link: the customer can retry
	// on the same form, so only a paid payment changes the purchase.
	if payload.Kind != KindPayment || payload.TransactionStatus != StatusPaid {
		slog.Debug("wata webhook: event ignored", "kind", payload.Kind, "status", payload.TransactionStatus, "order_id", payload.OrderID)
		w.WriteHeader(http.StatusOK)
		return
	}

	purchaseID, err := strconv.ParseInt(payload.OrderID, 10, 64)
	if err != nil {
		slog.Warn("wata webhook: unknown orderId", "order_id", payload.OrderID, "transaction_id", payload.TransactionID)
		w.WriteHeader(http.StatusOK)
		return
	}

	purchase, err := h.purchases.FindById(ctx, purchaseID)
	if err != nil && !errors.Is(err, database.ErrNotFound) {
		slog.Error("wata webhook: find purchase failed", "purchase_id", purchaseID, "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if err != nil || purchase.InvoiceType != database.InvoiceTypeWata {
		slog.Warn("wata webhook: wata purchase not found", "purchase_id", purchaseID, "transaction_id", payload.TransactionID)
		w.WriteHeader(http.StatusOK)
		return
	}

	if purchase.Status == database.PurchaseStatusPaid {
		slog.Info("wata webhook: purchase already paid", "purchase_id", purchaseID)
		w.WriteHeader(http.StatusOK)
		return
	}

	if !coversPurchase(payload.Amount, payload.Currency, purchase) {
		slog.Error("wata webhook: payment does not cover purchase",
			"purchase_id", purchaseID,
			"amount", payload.Amount, "currency", payload.Currency,
			"expected_amount", purchase.Amount, "expected_currency", purchase.Currency,
		)
		w.WriteHeader(http.StatusOK)
		return
	}

	txID := strings.TrimSpace(payload.TransactionID)
	if txID == "" || txID == "." || txID == ".." {
		slog.Warn("wata webhook: missing or invalid transactionId", "purchase_id", purchaseID)
		w.WriteHeader(http.StatusOK)
		return
	}

	// Re-verify the payment status directly via WATA's HTTPS API rather than
	// relying solely on the RSA-2048 webhook signature.
	tx, err := h.client.GetTransaction(ctx, txID)
	if err != nil {
		slog.Error("wata webhook: verify transaction failed",
			"purchase_id", purchaseID,
			"transaction_id", txID,
			"error", err,
		)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if !strings.EqualFold(tx.ID, txID) {
		slog.Error("wata webhook: verified transaction id mismatch",
			"purchase_id", purchaseID,
			"transaction_id", txID,
			"api_id", tx.ID,
		)
		w.WriteHeader(http.StatusOK)
		return
	}
	if tx.Kind != KindPayment || tx.Status != StatusPaid {
		slog.Warn("wata webhook: verified transaction is not a paid payment",
			"purchase_id", purchaseID,
			"transaction_id", txID,
			"api_kind", tx.Kind,
			"api_status", tx.Status,
		)
		w.WriteHeader(http.StatusOK)
		return
	}
	if tx.OrderID != strconv.FormatInt(purchaseID, 10) {
		slog.Error("wata webhook: verified transaction orderId mismatch",
			"purchase_id", purchaseID,
			"transaction_id", txID,
			"api_order_id", tx.OrderID,
		)
		w.WriteHeader(http.StatusOK)
		return
	}
	if purchase.WataID != nil && *purchase.WataID != "" &&
		tx.PaymentLinkID != nil && *tx.PaymentLinkID != "" &&
		!strings.EqualFold(*tx.PaymentLinkID, *purchase.WataID) {
		slog.Error("wata webhook: verified transaction paymentLinkId mismatch",
			"purchase_id", purchaseID,
			"transaction_id", txID,
			"api_payment_link_id", *tx.PaymentLinkID,
			"expected_payment_link_id", *purchase.WataID,
		)
		w.WriteHeader(http.StatusOK)
		return
	}
	if !coversPurchase(tx.Amount, tx.Currency, purchase) {
		slog.Error("wata webhook: verified transaction does not cover purchase",
			"purchase_id", purchaseID,
			"transaction_id", txID,
			"api_amount", tx.Amount, "api_currency", tx.Currency,
			"expected_amount", purchase.Amount, "expected_currency", purchase.Currency,
		)
		w.WriteHeader(http.StatusOK)
		return
	}

	if err := h.processor.ProcessPurchaseById(ctx, purchaseID); err != nil {
		slog.Error("wata webhook: process purchase failed", "purchase_id", purchaseID, "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
}

func coversPurchase(amount float64, currency string, purchase *database.Purchase) bool {
	return strings.EqualFold(currency, purchase.Currency) && amount+0.005 >= purchase.Amount
}

// verifySignature checks the SHA512withRSA signature WATA puts in X-Signature
// over the raw request body.
func (h *WebhookHandler) verifySignature(ctx context.Context, body []byte, signature string) error {
	if signature == "" {
		return errors.New("missing X-Signature header")
	}
	sig, err := base64.StdEncoding.DecodeString(signature)
	if err != nil {
		return fmt.Errorf("decode signature: %w", err)
	}
	digest := sha512.Sum512(body)

	key, err := h.getPublicKey(ctx, false)
	if err != nil {
		return err
	}
	verifyErr := rsa.VerifyPKCS1v15(key, crypto.SHA512, digest[:], sig)
	if verifyErr == nil {
		return nil
	}

	// WATA may have rotated its key since it was cached.
	refreshed, err := h.getPublicKey(ctx, true)
	if err != nil {
		return err
	}
	if refreshed == key {
		return verifyErr
	}
	return rsa.VerifyPKCS1v15(refreshed, crypto.SHA512, digest[:], sig)
}

func (h *WebhookHandler) getPublicKey(ctx context.Context, refresh bool) (*rsa.PublicKey, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.publicKey != nil && (!refresh || time.Since(h.keyFetchedAt) < keyRefreshInterval) {
		return h.publicKey, nil
	}

	value, err := h.client.GetPublicKey(ctx)
	if err != nil {
		return nil, err
	}
	key, err := parsePublicKey(value)
	if err != nil {
		return nil, err
	}
	h.publicKey = key
	h.keyFetchedAt = time.Now()
	return key, nil
}

func parsePublicKey(value string) (*rsa.PublicKey, error) {
	block, _ := pem.Decode([]byte(value))
	if block == nil {
		return nil, errors.New("wata public key: no PEM block")
	}
	if key, err := x509.ParsePKCS1PublicKey(block.Bytes); err == nil {
		return key, nil
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("wata public key: %w", err)
	}
	key, ok := parsed.(*rsa.PublicKey)
	if !ok {
		return nil, fmt.Errorf("wata public key: unexpected key type %T", parsed)
	}
	return key, nil
}
