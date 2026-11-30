// Package apify is a client for the Apify actor
// unitbytes~1688-image-search-scraper: it finds 1688.com offers by a picture.
// See docs/apify.md.
//
// The actor is run synchronously (run-sync-get-dataset-items): the call blocks
// for tens of seconds, and every call costs money. The client therefore never
// retries a request on its own.
package apify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	DefaultBaseURL = "https://api.apify.com"
	// ActorID is the actor in the API path form (user~name).
	ActorID = "unitbytes~1688-image-search-scraper"
	// DefaultTimeout is a bit above Apify's run-sync limit of 300 s.
	DefaultTimeout = 310 * time.Second

	MinItems = 1
	MaxItems = 100

	// maxBodySize bounds a response: 100 "full" items are about a megabyte.
	maxBodySize = 64 << 20
	// maxErrorMessage bounds an error message taken from a response.
	maxErrorMessage = 300
)

// Client calls the Apify actor. The zero value is not usable; use New.
// It is safe for concurrent use.
type Client struct {
	token   string
	log     *slog.Logger
	baseURL string
	http    *http.Client
}

// Option customises a Client.
type Option func(*Client)

// WithBaseURL points the client to another host (used in tests).
func WithBaseURL(u string) Option { return func(c *Client) { c.baseURL = strings.TrimRight(u, "/") } }

// WithHTTPClient replaces the underlying HTTP client.
func WithHTTPClient(h *http.Client) Option { return func(c *Client) { c.http = h } }

// New creates a client. The token is sent only in the Authorization header
// and is never logged or put into errors. The HTTP timeout is 310 s.
func New(token string, logger *slog.Logger, opts ...Option) *Client {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	c := &Client{
		token:   strings.TrimSpace(token),
		log:     logger,
		baseURL: DefaultBaseURL,
		http:    &http.Client{Timeout: DefaultTimeout},
	}
	for _, o := range opts {
		o(c)
	}
	return c
}

// Tier is one price level of an offer.
type Tier struct {
	MinQuantity int     `json:"minQuantity"`
	MaxQuantity *int    `json:"maxQuantity"` // nil: no upper bound
	Price       float64 `json:"price"`       // CNY
	Unit        string  `json:"unit"`        // e.g. "件"
	PriceUSD    float64 `json:"priceUsd"`    // 0 when Apify did not convert
}

// Item is one 1688 offer. Only the fields the bot needs are decoded; every
// number may be missing (zero).
type Item struct {
	ID               flexString `json:"id"`
	OfferID          flexString `json:"offerId"`
	URL              string     `json:"url"`
	Title            string     `json:"title"`
	Price            float64    `json:"price"` // CNY
	Currency         string     `json:"currency"`
	PriceLabel       string     `json:"priceLabel"`
	MinOrderQuantity int        `json:"minOrderQuantity"`
	TieredPrices     []Tier     `json:"tieredPrices"`
	PictureURL       string     `json:"pictureUrl"`
	Images           []string   `json:"images"`
	SupplierName     string     `json:"supplierName"`
	CompanyName      string     `json:"companyName"`
	ShopURL          string     `json:"shopUrl"`
}

// Supplier returns the supplier name, falling back to the company name.
func (it Item) Supplier() string {
	if it.SupplierName != "" {
		return it.SupplierName
	}
	return it.CompanyName
}

// flexString decodes a JSON string or number into a string.
type flexString string

func (s *flexString) UnmarshalJSON(b []byte) error {
	if bytes.Equal(b, []byte("null")) {
		return nil
	}
	if len(b) > 0 && b[0] == '"' {
		var v string
		if err := json.Unmarshal(b, &v); err != nil {
			return err
		}
		*s = flexString(v)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	*s = flexString(n.String())
	return nil
}

type searchRequest struct {
	ImageURLs          []string `json:"imageUrls"`
	MaxItems           int      `json:"maxItems"`
	DetailLevel        string   `json:"detailLevel"`
	ProxyConfiguration proxyCfg `json:"proxyConfiguration"`
}

type proxyCfg struct {
	UseApifyProxy bool `json:"useApifyProxy"`
}

// HTTPStatusError is returned for non-2xx responses. Callers can tell apart
// 401 (bad token), 402 (not enough credit), 408 (run-sync timeout) and so on.
type HTTPStatusError struct {
	StatusCode int
	Type       string // Apify error type, e.g. "token-not-provided"; may be empty
	Message    string // Apify error message; may be empty
}

func (e *HTTPStatusError) Error() string {
	s := fmt.Sprintf("unexpected status %d", e.StatusCode)
	if e.Type != "" {
		s += " (" + e.Type + ")"
	}
	if e.Message != "" {
		s += ": " + e.Message
	}
	return s
}

// Search finds 1688 offers similar to the picture at imageURL. maxItems
// (1..100) caps the number of results and so the price of the call.
// The call is synchronous, slow and paid; it is not retried.
func (c *Client) Search(ctx context.Context, imageURL string, maxItems int) ([]Item, error) {
	imageURL = strings.TrimSpace(imageURL)
	if c.token == "" {
		return nil, errors.New("apify search: token is empty")
	}
	if u, err := url.Parse(imageURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("apify search: image url must be an absolute http(s) url")
	}
	if maxItems < MinItems || maxItems > MaxItems {
		return nil, fmt.Errorf("apify search: maxItems %d out of range %d..%d", maxItems, MinItems, MaxItems)
	}

	payload, err := json.Marshal(searchRequest{
		ImageURLs:          []string{imageURL},
		MaxItems:           maxItems,
		DetailLevel:        "full",
		ProxyConfiguration: proxyCfg{UseApifyProxy: true},
	})
	if err != nil {
		return nil, fmt.Errorf("apify search: encode request: %w", err)
	}
	endpoint := c.baseURL + "/v2/acts/" + ActorID + "/run-sync-get-dataset-items"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("apify search: build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	c.log.Info("apify search started", slog.Int("max_items", maxItems))
	start := time.Now()

	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		c.log.Warn("apify search failed", slog.Duration("duration", time.Since(start)), slog.Any("error", err))
		return nil, fmt.Errorf("apify search: %w", c.scrub(err))
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodySize))
	if err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		c.log.Warn("apify search failed", slog.Duration("duration", time.Since(start)), slog.Any("error", err))
		return nil, fmt.Errorf("apify search: read response: %w", c.scrub(err))
	}

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		statusErr := c.statusError(resp.StatusCode, body)
		c.log.Warn("apify search failed",
			slog.Duration("duration", time.Since(start)),
			slog.Int("status", statusErr.StatusCode),
			slog.String("apify_error_type", statusErr.Type))
		return nil, fmt.Errorf("apify search: %w", statusErr)
	}

	items, skipped, err := decodeItems(body)
	if err != nil {
		c.log.Warn("apify search failed", slog.Duration("duration", time.Since(start)), slog.Any("error", err))
		return nil, fmt.Errorf("apify search: %w", err)
	}
	c.log.Info("apify search finished",
		slog.Duration("duration", time.Since(start)),
		slog.Int("items", len(items)),
		slog.Int("skipped", skipped))
	return items, nil
}

// decodeItems decodes a JSON array item by item, so one malformed offer does
// not throw away the other (already paid) ones.
func decodeItems(body []byte) (items []Item, skipped int, err error) {
	var raws []json.RawMessage
	if err := json.Unmarshal(body, &raws); err != nil {
		return nil, 0, fmt.Errorf("decode response: %w", err)
	}
	items = make([]Item, 0, len(raws))
	for _, raw := range raws {
		var it Item
		if err := json.Unmarshal(raw, &it); err != nil {
			skipped++
			continue
		}
		items = append(items, it)
	}
	return items, skipped, nil
}

// statusError builds an *HTTPStatusError from the Apify error envelope
// {"error":{"type":"...","message":"..."}}.
func (c *Client) statusError(status int, body []byte) *HTTPStatusError {
	e := &HTTPStatusError{StatusCode: status}
	var env struct {
		Error struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &env); err == nil && (env.Error.Type != "" || env.Error.Message != "") {
		e.Type = c.scrubString(env.Error.Type)
		e.Message = truncate(c.scrubString(env.Error.Message), maxErrorMessage)
	}
	return e
}

// scrub removes the token from an error text, in case a server echoes it.
func (c *Client) scrub(err error) error {
	if c.token == "" || !strings.Contains(err.Error(), c.token) {
		return err
	}
	return errors.New(c.scrubString(err.Error()))
}

func (c *Client) scrubString(s string) string {
	if c.token == "" {
		return s
	}
	return strings.ReplaceAll(s, c.token, "***")
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
