package kaspi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

// rewriteTransport sends every request to the test server, keeping the path,
// so that links on l.kaspi.kz can be served locally.
type rewriteTransport struct {
	target *url.URL
	calls  *atomic.Int32
}

func (t rewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	t.calls.Add(1)
	r := req.Clone(req.Context())
	r.URL.Scheme, r.URL.Host = t.target.Scheme, t.target.Host
	r.Header.Set("X-Original-Host", req.URL.Host)
	return http.DefaultTransport.RoundTrip(r)
}

func newShortLinkClient(t *testing.T, h http.HandlerFunc) (*Client, *atomic.Int32) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	target, _ := url.Parse(srv.URL)
	calls := &atomic.Int32{}
	return New(WithHTTPClient(&http.Client{Transport: rewriteTransport{target: target, calls: calls}})), calls
}

func TestResolveLinkShort(t *testing.T) {
	const product = "https://kaspi.kz/shop/p/knopka-sensornogo-upravlenija-umnyi-vykljuchatel-tuya-2-knopki-chernyi-109552186/?c=750000000&ref=shared_link"
	c, calls := newShortLinkClient(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.UserAgent(), "Mozilla") {
			t.Errorf("browser user agent expected, got %q", r.UserAgent())
		}
		switch {
		case r.Header.Get("X-Original-Host") == "l.kaspi.kz" && r.URL.Path == "/shop/Fo8hHtMwWVXY8aj":
			http.Redirect(w, r, product, http.StatusFound)
		case r.Header.Get("X-Original-Host") == "l.kaspi.kz" && r.URL.Path == "/shop/hop":
			http.Redirect(w, r, "/shop/Fo8hHtMwWVXY8aj", http.StatusMovedPermanently) // relative
		case r.URL.Path == "/shop/evil":
			http.Redirect(w, r, "https://example.com/shop/p/x-109552186/", http.StatusFound)
		case r.URL.Path == "/shop/loop":
			http.Redirect(w, r, "/shop/loop", http.StatusFound)
		case r.URL.Path == "/shop/category":
			http.Redirect(w, r, "https://kaspi.kz/shop/c/categories/", http.StatusFound)
		case r.URL.Path == "/shop/broken":
			w.WriteHeader(http.StatusBadGateway)
		default:
			w.WriteHeader(http.StatusOK) // landing page without redirect
		}
	})
	ctx := context.Background()

	got, err := c.ResolveLink(ctx, "https://l.kaspi.kz/shop/Fo8hHtMwWVXY8aj?sessionId=abc", "710000000")
	if err != nil {
		t.Fatal(err)
	}
	if want := (Link{SKU: "109552186", CityID: "750000000"}); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if calls.Load() != 1 {
		t.Errorf("calls = %d: the product page must not be downloaded", calls.Load())
	}

	if got, err := c.ResolveLink(ctx, "https://l.kaspi.kz/shop/hop", "710000000"); err != nil || got.SKU != "109552186" {
		t.Errorf("two hops with a relative location: %+v, %v", got, err)
	}

	for _, path := range []string{"/shop/evil", "/shop/loop", "/shop/category", "/shop/landing"} {
		if _, err := c.ResolveLink(ctx, "https://l.kaspi.kz"+path, "710000000"); !errors.Is(err, ErrNotProductLink) {
			t.Errorf("%s: want ErrNotProductLink, got %v", path, err)
		}
	}

	_, err = c.ResolveLink(ctx, "https://l.kaspi.kz/shop/broken", "710000000")
	var se *HTTPStatusError
	if !errors.As(err, &se) || se.StatusCode != http.StatusBadGateway || errors.Is(err, ErrNotProductLink) {
		t.Errorf("server error must be a network-type error, got %v", err)
	}
}

func TestResolveLinkWithoutNetwork(t *testing.T) {
	c, calls := newShortLinkClient(t, func(w http.ResponseWriter, _ *http.Request) {
		t.Error("no request expected")
		w.WriteHeader(http.StatusOK)
	})
	ctx := context.Background()

	got, err := c.ResolveLink(ctx, "https://kaspi.kz/shop/p/x-182357521/?c=710000000", "750000000")
	if err != nil || got != (Link{SKU: "182357521", CityID: "710000000"}) {
		t.Errorf("full link: %+v, %v", got, err)
	}
	for _, raw := range []string{
		"https://example.com/shop/Fo8hHtMwWVXY8aj",     // not kaspi
		"https://kaspi.kz/shop/c/categories/",          // main site, not a product
		"https://kaspi.kz.evil.com/shop/Fo8hHtMwWVXY8", // lookalike host
	} {
		if _, err := c.ResolveLink(ctx, raw, "710000000"); !errors.Is(err, ErrNotProductLink) {
			t.Errorf("%s: want ErrNotProductLink, got %v", raw, err)
		}
	}
	if calls.Load() != 0 {
		t.Errorf("calls = %d, want 0", calls.Load())
	}
}
