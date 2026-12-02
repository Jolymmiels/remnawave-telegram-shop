package platega

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"remnawave-tg-shop-bot/internal/database"
)

type fakePurchaseStore struct {
	purchases map[int64]*database.Purchase
	updates   map[int64]map[string]interface{}
}

func (f *fakePurchaseStore) FindById(_ context.Context, id int64) (*database.Purchase, error) {
	if p, ok := f.purchases[id]; ok {
		return p, nil
	}
	return nil, fmt.Errorf("purchase %d: %w", id, database.ErrNotFound)
}

func (f *fakePurchaseStore) UpdateFields(_ context.Context, id int64, updates map[string]interface{}) error {
	if f.updates == nil {
		f.updates = make(map[int64]map[string]interface{})
	}
	f.updates[id] = updates
	return nil
}

type fakeProcessor struct {
	processed []int64
}

func (p *fakeProcessor) ProcessPurchaseById(_ context.Context, purchaseId int64) error {
	p.processed = append(p.processed, purchaseId)
	return nil
}

func TestWebhookConstantTimeAuthAndProcessing(t *testing.T) {
	const (
		merchantID = "merchant-12345"
		secret     = "platega-top-secret-value"
		validBody  = `{"id":"tx-1","amount":100,"currency":"RUB","status":"CONFIRMED","paymentMethod":1,"payload":"purchaseId=42"}`
	)

	newStore := func() *fakePurchaseStore {
		return &fakePurchaseStore{
			purchases: map[int64]*database.Purchase{
				42: {
					ID:          42,
					Amount:      100,
					Currency:    "RUB",
					Status:      database.PurchaseStatusPending,
					InvoiceType: database.InvoiceTypePlatega,
				},
			},
		}
	}

	t.Run("valid credentials process confirmed payment", func(t *testing.T) {
		processor := &fakeProcessor{}
		handler := NewWebhookHandler(newStore(), processor, merchantID, secret)

		req := httptest.NewRequest(http.MethodPost, "/webhook/platega", strings.NewReader(validBody))
		req.Header.Set("X-MerchantId", merchantID)
		req.Header.Set("X-Secret", secret)
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		if len(processor.processed) != 1 || processor.processed[0] != 42 {
			t.Fatalf("expected purchase 42 processed once, got %v", processor.processed)
		}
	})

	rejectCases := map[string]struct {
		merchant string
		secret   string
	}{
		"missing both":          {"", ""},
		"missing merchant":      {"", secret},
		"missing secret":        {merchantID, ""},
		"wrong merchant":        {"merchant-12346", secret},
		"wrong secret same len": {merchantID, "platega-top-secret-valuX"},
		"wrong secret prefix":   {merchantID, "platega-top-secret"},
		"wrong secret longer":   {merchantID, secret + "extra"},
	}

	for name, tc := range rejectCases {
		t.Run("rejects "+name, func(t *testing.T) {
			var logBuf bytes.Buffer
			origSlog := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug})))
			t.Cleanup(func() { slog.SetDefault(origSlog) })

			processor := &fakeProcessor{}
			handler := NewWebhookHandler(newStore(), processor, merchantID, secret)

			req := httptest.NewRequest(http.MethodPost, "/webhook/platega", strings.NewReader(validBody))
			if tc.merchant != "" {
				req.Header.Set("X-MerchantId", tc.merchant)
			}
			if tc.secret != "" {
				req.Header.Set("X-Secret", tc.secret)
			}
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("expected 401, got %d", rec.Code)
			}
			if len(processor.processed) != 0 {
				t.Fatalf("unauthorized webhook must not process purchases, got %v", processor.processed)
			}
			if strings.Contains(logBuf.String(), secret) {
				t.Fatalf("logs leaked Platega secret: %s", logBuf.String())
			}
		})
	}

	t.Run("unconfigured handler returns 503", func(t *testing.T) {
		processor := &fakeProcessor{}
		handler := NewWebhookHandler(newStore(), processor, "", "")

		req := httptest.NewRequest(http.MethodPost, "/webhook/platega", strings.NewReader(validBody))
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("expected 503, got %d", rec.Code)
		}
		if len(processor.processed) != 0 {
			t.Fatalf("unconfigured handler must not process purchases, got %v", processor.processed)
		}
	})
}
