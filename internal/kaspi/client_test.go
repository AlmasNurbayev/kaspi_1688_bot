package kaspi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("../../testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func newTestClient(srv *httptest.Server) *Client {
	return New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()), WithRetries(2, time.Millisecond))
}

func TestGetProduct(t *testing.T) {
	page := readFixture(t, "kaspi_product_182357521.html")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/shop/p/-182357521/" || r.URL.Query().Get("c") != "710000000" {
			http.NotFound(w, r)
			return
		}
		if !strings.Contains(r.UserAgent(), "Mozilla") {
			t.Errorf("browser user agent expected, got %q", r.UserAgent())
		}
		_, _ = w.Write(page)
	}))
	defer srv.Close()

	c := newTestClient(srv)
	p, err := c.GetProduct(context.Background(), Link{SKU: "182357521", CityID: "710000000"})
	if err != nil {
		t.Fatal(err)
	}
	if p.SKU != "182357521" || len(p.Images) == 0 {
		t.Errorf("unexpected product %+v", p)
	}

	_, err = c.GetProduct(context.Background(), Link{SKU: "1", CityID: "710000000"})
	if !errors.Is(err, ErrProductNotFound) {
		t.Errorf("want ErrProductNotFound for 404, got %v", err)
	}
}

func TestGetMinPrice(t *testing.T) {
	fixtures := map[string][]byte{
		"182357521": readFixture(t, "kaspi_offers_182357521.json"),
		"106183439": readFixture(t, "kaspi_offers_106183439.json"),
		"1":         []byte(`{"offers":[],"total":0,"offersCount":0}`),
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sku := strings.TrimPrefix(r.URL.Path, "/yml/offer-view/offers/")
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		if !strings.Contains(r.Header.Get("Referer"), "/shop/p/-"+sku+"/") {
			t.Errorf("Referer = %q", r.Header.Get("Referer"))
		}
		var req offersRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID != sku || req.CityID != "710000000" {
			t.Errorf("bad request body %+v, %v", req, err)
		}
		_, _ = w.Write(fixtures[sku])
	}))
	defer srv.Close()
	c := newTestClient(srv)
	ctx := context.Background()

	got, err := c.GetMinPrice(ctx, Link{SKU: "182357521", CityID: "710000000"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Price != 7999 || got.MerchantName != "HOZ EMPIRE" || got.OffersCount != 1 {
		t.Errorf("182357521: %+v", got)
	}

	got, err = c.GetMinPrice(ctx, Link{SKU: "106183439", CityID: "710000000"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Price != 10 || got.OffersCount != 111 {
		t.Errorf("106183439: %+v", got)
	}

	if _, err := c.GetMinPrice(ctx, Link{SKU: "1", CityID: "710000000"}); !errors.Is(err, ErrNoOffers) {
		t.Errorf("want ErrNoOffers, got %v", err)
	}
}

func TestParseOffersPicksMinimum(t *testing.T) {
	got, err := parseOffers([]byte(`{"offers":[{"merchantName":"B","price":300},{"merchantName":"zero","price":0},{"merchantName":"A","price":200}],"total":3}`))
	if err != nil {
		t.Fatal(err)
	}
	if got.MerchantName != "A" || got.Price != 200 || got.OffersCount != 3 {
		t.Errorf("got %+v", got)
	}
}

func TestRetries(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) < 3 {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte(`{"offers":[{"price":5}],"offersCount":1}`))
	}))
	defer srv.Close()

	got, err := newTestClient(srv).GetMinPrice(context.Background(), Link{SKU: "7", CityID: "710000000"})
	if err != nil || got.Price != 5 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if calls.Load() != 3 {
		t.Errorf("calls = %d, want 3", calls.Load())
	}
}

func TestRetriesExhausted(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()

	_, err := newTestClient(srv).GetMinPrice(context.Background(), Link{SKU: "7", CityID: "710000000"})
	var se *HTTPStatusError
	if !errors.As(err, &se) || se.StatusCode != http.StatusBadGateway {
		t.Fatalf("want HTTPStatusError 502, got %v", err)
	}
	if calls.Load() != 3 {
		t.Errorf("calls = %d, want 3 (1 + 2 retries)", calls.Load())
	}
}

func TestNoRetryOnClientError(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer srv.Close()

	if _, err := newTestClient(srv).GetMinPrice(context.Background(), Link{SKU: "7", CityID: "710000000"}); err == nil {
		t.Fatal("expected error")
	}
	if calls.Load() != 1 {
		t.Errorf("calls = %d, want 1", calls.Load())
	}
}
