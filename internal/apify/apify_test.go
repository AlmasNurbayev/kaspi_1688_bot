package apify

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const testToken = "apify_api_SECRET_test_token_123"

const testImage = "https://resources.cdn-kaspi.kz/img/m/p/p87/pf0/198260931.jpg"

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func newTestClient(t *testing.T, h http.HandlerFunc) (*Client, *int32) {
	t.Helper()
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	return New(testToken, nil, WithBaseURL(srv.URL)), &calls
}

func serveJSON(status int, body []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write(body)
	}
}

func TestSearchRequestShape(t *testing.T) {
	var gotMethod, gotPath, gotAuth, gotCT string
	var gotBody map[string]any
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		gotAuth, gotCT = r.Header.Get("Authorization"), r.Header.Get("Content-Type")
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &gotBody); err != nil {
			t.Errorf("body is not JSON: %v", err)
		}
		w.WriteHeader(http.StatusCreated) // Apify answers 201 for run-sync
		_, _ = w.Write([]byte("[]"))
	})

	items, err := c.Search(context.Background(), testImage, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 {
		t.Errorf("items = %d, want 0", len(items))
	}
	if gotMethod != http.MethodPost {
		t.Errorf("method = %s", gotMethod)
	}
	if want := "/v2/acts/unitbytes~1688-image-search-scraper/run-sync-get-dataset-items"; gotPath != want {
		t.Errorf("path = %q, want %q", gotPath, want)
	}
	if gotAuth != "Bearer "+testToken {
		t.Errorf("Authorization header = %q", gotAuth)
	}
	if gotCT != "application/json" {
		t.Errorf("Content-Type = %q", gotCT)
	}
	urls, _ := gotBody["imageUrls"].([]any)
	if len(urls) != 1 || urls[0] != testImage {
		t.Errorf("imageUrls = %v", gotBody["imageUrls"])
	}
	if gotBody["maxItems"] != float64(7) {
		t.Errorf("maxItems = %v", gotBody["maxItems"])
	}
	if gotBody["detailLevel"] != "full" {
		t.Errorf("detailLevel = %v", gotBody["detailLevel"])
	}
	proxy, _ := gotBody["proxyConfiguration"].(map[string]any)
	if proxy["useApifyProxy"] != true {
		t.Errorf("proxyConfiguration = %v", gotBody["proxyConfiguration"])
	}
}

func TestSearchDecodesSample(t *testing.T) {
	c, _ := newTestClient(t, serveJSON(http.StatusCreated, fixture(t, "apify_search_sample.json")))
	items, err := c.Search(context.Background(), testImage, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("items = %d, want 1", len(items))
	}
	it := items[0]
	if it.ID != "1085118761944" || it.OfferID != "1085118761944" {
		t.Errorf("ids = %q %q", it.ID, it.OfferID)
	}
	if it.URL != "https://detail.1688.com/offer/1085118761944.html" {
		t.Errorf("url = %q", it.URL)
	}
	if it.Title != "金属网格文件架 桌面 A4 文件收纳架 办公多层资料架带提手稳固文" {
		t.Errorf("title = %q", it.Title)
	}
	if it.Price != 30.9 || it.Currency != "CNY" || it.PriceLabel != "批发价" || it.MinOrderQuantity != 1 {
		t.Errorf("price fields: %+v", it)
	}
	if len(it.TieredPrices) != 1 {
		t.Fatalf("tiers = %d", len(it.TieredPrices))
	}
	tier := it.TieredPrices[0]
	if tier.MinQuantity != 1 || tier.MaxQuantity != nil || tier.Price != 30.9 || tier.Unit != "件" || tier.PriceUSD != 4.2797 {
		t.Errorf("tier = %+v", tier)
	}
	if !strings.HasSuffix(it.PictureURL, "O1CN01qEmAbFS70AI2XrKe_!!953246614-0-cib.jpg") {
		t.Errorf("pictureUrl = %q", it.PictureURL)
	}
	if len(it.Images) != 20 || it.Images[0] != it.PictureURL {
		t.Errorf("images = %d, first %q", len(it.Images), it.Images[0])
	}
	if it.SupplierName != "杭州恒纳工艺品有限公司" || it.Supplier() != it.SupplierName || it.ShopURL != "https://hzhngyp.1688.com" {
		t.Errorf("supplier fields: %q %q", it.SupplierName, it.ShopURL)
	}
}

func TestSearchDecodesEdgeCases(t *testing.T) {
	c, _ := newTestClient(t, serveJSON(http.StatusOK, fixture(t, "apify_search_edge.json")))
	items, err := c.Search(context.Background(), testImage, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 7 {
		t.Fatalf("items = %d, want 7", len(items))
	}
	for _, it := range items {
		if !strings.HasPrefix(it.Title, "SYNTHETIC") {
			t.Errorf("not a synthetic item: %q", it.Title)
		}
	}

	if tier := items[0].TieredPrices[0]; tier.PriceUSD != 0 || tier.Price != 12.5 {
		t.Errorf("no priceUsd: tier = %+v", tier)
	}
	if len(items[1].TieredPrices) != 3 || items[1].TieredPrices[0].MinQuantity != 100 {
		t.Errorf("unsorted tiers must keep the source order: %+v", items[1].TieredPrices)
	}
	if mq := items[1].TieredPrices[1].MaxQuantity; mq == nil || *mq != 99 {
		t.Errorf("maxQuantity = %v, want 99", mq)
	}
	if items[1].TieredPrices[0].MaxQuantity != nil {
		t.Error("null maxQuantity must decode to nil")
	}
	if items[2].TieredPrices != nil || items[2].Price != 20 || items[2].MinOrderQuantity != 5 {
		t.Errorf("no tieredPrices: %+v", items[2])
	}
	if items[3].PictureURL != "" || len(items[3].Images) != 2 {
		t.Errorf("no pictureUrl: %+v", items[3])
	}
	if items[4].Price != 0 || items[4].TieredPrices[0].Price != 0 {
		t.Errorf("zero price: %+v", items[4])
	}
	if items[5].ID != "" || items[5].OfferID != "900000000006" || items[5].Price != 0 {
		t.Errorf("missing price: %+v", items[5])
	}
	if items[1].Supplier() != "SYNTHETIC company 2" {
		t.Errorf("Supplier() = %q, want the company name fallback", items[1].Supplier())
	}
}

func TestDecodeItemsLenient(t *testing.T) {
	body := []byte(`[
		{"id": 12345, "offerId": null, "price": 1.5, "unknownField": {"a": 1}},
		{"id": "x", "price": "not-a-number"},
		{"id": "y", "tieredPrices": [{"minQuantity": 1, "priceUsd": 2}]}
	]`)
	items, skipped, err := decodeItems(body)
	if err != nil {
		t.Fatal(err)
	}
	if skipped != 1 || len(items) != 2 {
		t.Fatalf("items = %d, skipped = %d", len(items), skipped)
	}
	if items[0].ID != "12345" || items[0].Price != 1.5 {
		t.Errorf("numeric id: %+v", items[0])
	}
	if items[1].TieredPrices[0].PriceUSD != 2 {
		t.Errorf("tier: %+v", items[1].TieredPrices)
	}
	if _, _, err := decodeItems([]byte(`{"not":"an array"}`)); err == nil {
		t.Error("non-array body must be an error")
	}
}

func TestSearchErrorStatuses(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    string
		wantTyp string
		wantMsg string
	}{
		{"unauthorized", 401, `{"error":{"type":"user-or-token-not-found","message":"User was not found or authentication token is not valid"}}`,
			"user-or-token-not-found", "authentication token is not valid"},
		{"payment required", 402, `{"error":{"type":"not-enough-usage-to-run-paid-actor","message":"By launching this job you will exceed the limit"}}`,
			"not-enough-usage-to-run-paid-actor", "exceed the limit"},
		{"run-sync timeout", 408, `{"error":{"type":"run-timeout-exceeded","message":"The run did not finish in 300 seconds"}}`,
			"run-timeout-exceeded", "300 seconds"},
		{"server error with plain body", 500, `<html>Internal Server Error</html>`, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, calls := newTestClient(t, serveJSON(tt.status, []byte(tt.body)))
			_, err := c.Search(context.Background(), testImage, 5)
			var se *HTTPStatusError
			if !errors.As(err, &se) {
				t.Fatalf("error %v is not *HTTPStatusError", err)
			}
			if se.StatusCode != tt.status || se.Type != tt.wantTyp || !strings.Contains(se.Message, tt.wantMsg) {
				t.Errorf("got %+v", se)
			}
			if tt.wantTyp != "" && !strings.Contains(err.Error(), tt.wantTyp) {
				t.Errorf("error text %q lacks the Apify error type", err)
			}
			if tt.wantMsg != "" && !strings.Contains(err.Error(), tt.wantMsg) {
				t.Errorf("error text %q lacks the Apify error message", err)
			}
			if n := atomic.LoadInt32(calls); n != 1 {
				t.Errorf("requests = %d, a paid call must never be retried", n)
			}
		})
	}
}

func TestSearchTokenNeverInErrors(t *testing.T) {
	t.Run("server echoes token", func(t *testing.T) {
		body := `{"error":{"type":"bad-token-` + testToken + `","message":"token ` + testToken + ` is invalid"}}`
		c, _ := newTestClient(t, serveJSON(http.StatusUnauthorized, []byte(body)))
		_, err := c.Search(context.Background(), testImage, 5)
		if err == nil || strings.Contains(err.Error(), testToken) {
			t.Fatalf("error must exist and not contain the token: %v", err)
		}
	})
	t.Run("transport error", func(t *testing.T) {
		srv := httptest.NewServer(http.NotFoundHandler())
		url := srv.URL
		srv.Close() // connection refused
		c := New(testToken, nil, WithBaseURL(url))
		_, err := c.Search(context.Background(), testImage, 5)
		if err == nil || strings.Contains(err.Error(), testToken) {
			t.Fatalf("error must exist and not contain the token: %v", err)
		}
	})
	t.Run("bad json", func(t *testing.T) {
		c, _ := newTestClient(t, serveJSON(http.StatusOK, []byte("garbage")))
		_, err := c.Search(context.Background(), testImage, 5)
		if err == nil || strings.Contains(err.Error(), testToken) {
			t.Fatalf("error must exist and not contain the token: %v", err)
		}
	})
}

func TestSearchContextCancel(t *testing.T) {
	release := make(chan struct{})
	c, _ := newTestClient(t, func(http.ResponseWriter, *http.Request) {
		select {
		case <-release:
		case <-time.After(5 * time.Second):
		}
	})
	t.Cleanup(func() { close(release) })

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := c.Search(ctx, testImage, 5)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context deadline exceeded", err)
	}
	if time.Since(start) > 3*time.Second {
		t.Error("Search did not return promptly after the context expired")
	}

	ctx, cancel = context.WithCancel(context.Background())
	cancel()
	if _, err := c.Search(ctx, testImage, 5); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context canceled", err)
	}
}

func TestSearchValidation(t *testing.T) {
	tests := []struct {
		name     string
		token    string
		imageURL string
		maxItems int
	}{
		{"empty token", "  ", testImage, 5},
		{"empty url", testToken, "", 5},
		{"relative url", testToken, "/img/1.jpg", 5},
		{"bad scheme", testToken, "ftp://example.com/1.jpg", 5},
		{"max items zero", testToken, testImage, 0},
		{"max items negative", testToken, testImage, -1},
		{"max items too large", testToken, testImage, 101},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var calls int32
			srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				atomic.AddInt32(&calls, 1)
			}))
			defer srv.Close()
			c := New(tt.token, nil, WithBaseURL(srv.URL))
			if _, err := c.Search(context.Background(), tt.imageURL, tt.maxItems); err == nil {
				t.Fatal("expected an error")
			}
			if atomic.LoadInt32(&calls) != 0 {
				t.Error("an invalid call must not reach the network")
			}
		})
	}
	// Boundaries are valid.
	c, _ := newTestClient(t, serveJSON(http.StatusOK, []byte("[]")))
	for _, n := range []int{1, 100} {
		if _, err := c.Search(context.Background(), testImage, n); err != nil {
			t.Errorf("maxItems %d: %v", n, err)
		}
	}
}

func TestHTTPStatusErrorText(t *testing.T) {
	e := &HTTPStatusError{StatusCode: 402, Type: "t", Message: "m"}
	if got, want := e.Error(), "unexpected status 402 (t): m"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got, want := (&HTTPStatusError{StatusCode: 500}).Error(), "unexpected status 500"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
