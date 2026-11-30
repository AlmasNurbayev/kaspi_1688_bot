// Package kaspi talks to the unofficial public endpoints of kaspi.kz:
// the product page (title, images) and the offers list (prices).
// See docs/kaspi_public_api.md.
package kaspi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

const (
	DefaultBaseURL = "https://kaspi.kz"
	// Kaspi resets connections from non-browser user agents.
	DefaultUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Safari/537.36"

	maxPageSize = 4 << 20 // product pages are ~350 KB
)

// ErrNoOffers means nobody sells the product in the requested city.
var ErrNoOffers = errors.New("kaspi: no offers in this city")

// Client is a Kaspi HTTP client. The zero value is not usable; use New.
type Client struct {
	baseURL    string
	userAgent  string
	http       *http.Client
	retries    int
	retryDelay time.Duration
}

// Option customises a Client.
type Option func(*Client)

// WithBaseURL points the client to another host (used in tests).
func WithBaseURL(u string) Option { return func(c *Client) { c.baseURL = u } }

// WithHTTPClient replaces the underlying HTTP client.
func WithHTTPClient(h *http.Client) Option { return func(c *Client) { c.http = h } }

// WithRetries sets how many times a failed request is retried and the base delay.
func WithRetries(n int, delay time.Duration) Option {
	return func(c *Client) { c.retries, c.retryDelay = n, delay }
}

// New creates a client with sane defaults: 15 s timeout, 2 retries.
func New(opts ...Option) *Client {
	c := &Client{
		baseURL:    DefaultBaseURL,
		userAgent:  DefaultUserAgent,
		http:       &http.Client{Timeout: 15 * time.Second},
		retries:    2,
		retryDelay: time.Second,
	}
	for _, o := range opts {
		o(c)
	}
	return c
}

// GetProduct loads the product page and parses title and images.
func (c *Client) GetProduct(ctx context.Context, l Link) (Product, error) {
	pageURL := ProductPageURL(c.baseURL, l)
	body, status, err := c.do(ctx, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "text/html,application/xhtml+xml")
		return req, nil
	})
	if status == http.StatusNotFound {
		return Product{}, fmt.Errorf("%w: sku %s", ErrProductNotFound, l.SKU)
	}
	if err != nil {
		return Product{}, fmt.Errorf("kaspi product page: %w", err)
	}
	p, err := ParseProductPage(body)
	if err != nil {
		return Product{}, fmt.Errorf("kaspi product page sku %s: %w", l.SKU, err)
	}
	return p, nil
}

// Offer is one merchant's offer for a product.
type Offer struct {
	MerchantID   string  `json:"merchantId"`
	MerchantName string  `json:"merchantName"`
	Title        string  `json:"title"`
	Price        float64 `json:"price"`
}

// MinPrice is the cheapest offer and the total number of sellers.
type MinPrice struct {
	Offer
	OffersCount int
}

type offersRequest struct {
	CityID     string `json:"cityId"`
	ID         string `json:"id"`
	Limit      int    `json:"limit"`
	Page       int    `json:"page"`
	SortOption string `json:"sortOption"`
}

type offersResponse struct {
	Offers      []Offer `json:"offers"`
	Total       int     `json:"total"`
	OffersCount int     `json:"offersCount"`
}

// GetMinPrice returns the cheapest offer in the city. Kaspi already sorts
// offers by price; a few are requested and the minimum is taken anyway.
func (c *Client) GetMinPrice(ctx context.Context, l Link) (MinPrice, error) {
	payload, err := json.Marshal(offersRequest{CityID: l.CityID, ID: l.SKU, Limit: 5, SortOption: "PRICE"})
	if err != nil {
		return MinPrice{}, err
	}
	offersURL := fmt.Sprintf("%s/yml/offer-view/offers/%s", c.baseURL, l.SKU)
	body, _, err := c.do(ctx, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, offersURL, bytes.NewReader(payload))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		// Without a Referer the endpoint answers 403.
		req.Header.Set("Referer", ProductPageURL(DefaultBaseURL, l))
		return req, nil
	})
	if err != nil {
		return MinPrice{}, fmt.Errorf("kaspi offers: %w", err)
	}
	return parseOffers(body)
}

func parseOffers(body []byte) (MinPrice, error) {
	var resp offersResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return MinPrice{}, fmt.Errorf("kaspi offers: decode: %w", err)
	}
	var best *Offer
	for i := range resp.Offers {
		o := &resp.Offers[i]
		if o.Price <= 0 {
			continue
		}
		if best == nil || o.Price < best.Price {
			best = o
		}
	}
	if best == nil {
		return MinPrice{}, ErrNoOffers
	}
	count := resp.OffersCount
	if count == 0 {
		count = max(resp.Total, len(resp.Offers))
	}
	return MinPrice{Offer: *best, OffersCount: count}, nil
}

// HTTPStatusError is returned for non-2xx responses.
type HTTPStatusError struct {
	StatusCode int
	URL        string
}

func (e *HTTPStatusError) Error() string {
	return fmt.Sprintf("unexpected status %d from %s", e.StatusCode, e.URL)
}

// do executes a request with retries on network errors, 403 (anti-bot),
// 429 and 5xx. It returns the body, the last HTTP status and an error.
func (c *Client) do(ctx context.Context, newReq func() (*http.Request, error)) ([]byte, int, error) {
	var lastErr error
	lastStatus := 0
	for attempt := 0; attempt <= c.retries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, lastStatus, ctx.Err()
			case <-time.After(c.retryDelay * time.Duration(attempt)):
			}
		}
		req, err := newReq()
		if err != nil {
			return nil, 0, err
		}
		req.Header.Set("User-Agent", c.userAgent)
		req.Header.Set("Accept-Language", "ru-RU,ru;q=0.9")

		resp, err := c.http.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, 0, ctx.Err()
			}
			lastErr = err
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxPageSize))
		resp.Body.Close()
		lastStatus = resp.StatusCode

		switch {
		case resp.StatusCode >= 200 && resp.StatusCode < 300:
			if readErr != nil {
				lastErr = readErr
				continue
			}
			return body, resp.StatusCode, nil
		case retryable(resp.StatusCode):
			lastErr = &HTTPStatusError{StatusCode: resp.StatusCode, URL: req.URL.String()}
			continue
		default:
			return nil, resp.StatusCode, &HTTPStatusError{StatusCode: resp.StatusCode, URL: req.URL.String()}
		}
	}
	return nil, lastStatus, lastErr
}

func retryable(status int) bool {
	return status == http.StatusForbidden || status == http.StatusTooManyRequests || status >= 500
}
