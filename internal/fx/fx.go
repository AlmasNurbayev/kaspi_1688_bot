// Package fx provides official KZT exchange rates for USD and CNY.
//
// The primary source is the National Bank of Kazakhstan RSS feed, the
// fallback is the keyless open.er-api.com. Rates are cached in memory.
// The bank markup (FX_MARKUP_PCT) is not applied here: see compare.Costs.
package fx

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	DefaultNBKBaseURL   = "https://nationalbank.kz"
	DefaultERAPIBaseURL = "https://open.er-api.com"
	DefaultTTL          = 12 * time.Hour
	DefaultUserAgent    = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Safari/537.36"

	// SourceNBK and SourceERAPI are shown to users in the table caption.
	SourceNBK   = "НБ РК"
	SourceERAPI = "open.er-api.com"

	// maxDaysBack is how many days before today the NBK feed is probed when
	// it has no rates yet (weekend, holiday, not published).
	maxDaysBack = 7

	maxBodySize = 4 << 20

	nbkDateLayout = "02.01.2006"
)

// Plausible ranges of KZT per one unit. They only guard against parser
// bugs and garbage responses, not against real market moves.
const (
	minUSD, maxUSD = 100, 5000
	minCNY, maxCNY = 5, 1000
)

// Rates are official rates in tenge per one unit of the currency.
type Rates struct {
	USD    float64   // KZT per 1 USD
	CNY    float64   // KZT per 1 CNY, 0 if unknown
	Date   time.Time // date the rates are for (Asia/Almaty, midnight)
	Source string    // SourceNBK or SourceERAPI
}

// Client fetches and caches rates. The zero value is not usable; use New.
// It is safe for concurrent use.
type Client struct {
	log        *slog.Logger
	nbkURL     string
	erapiURL   string
	userAgent  string
	http       *http.Client
	ttl        time.Duration
	now        func() time.Time
	retries    int
	retryDelay time.Duration
	loc        *time.Location

	mu        sync.Mutex // also held while fetching, so a cold cache is filled once
	cached    Rates
	fetchedAt time.Time
	hasCache  bool
}

// Option customises a Client.
type Option func(*Client)

// WithNBKBaseURL points the primary source to another host (used in tests).
func WithNBKBaseURL(u string) Option { return func(c *Client) { c.nbkURL = strings.TrimRight(u, "/") } }

// WithERAPIBaseURL points the fallback source to another host (used in tests).
func WithERAPIBaseURL(u string) Option {
	return func(c *Client) { c.erapiURL = strings.TrimRight(u, "/") }
}

// WithHTTPClient replaces the underlying HTTP client.
func WithHTTPClient(h *http.Client) Option { return func(c *Client) { c.http = h } }

// WithTTL sets how long fetched rates are served from memory.
func WithTTL(d time.Duration) Option { return func(c *Client) { c.ttl = d } }

// WithClock replaces time.Now (used in tests).
func WithClock(now func() time.Time) Option { return func(c *Client) { c.now = now } }

// WithRetries sets how many times a failed request is retried and the base delay.
func WithRetries(n int, delay time.Duration) Option {
	return func(c *Client) { c.retries, c.retryDelay = n, delay }
}

// New creates a client with sane defaults: 10 s HTTP timeout, 12 h cache,
// one retry per request.
func New(logger *slog.Logger, opts ...Option) *Client {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	c := &Client{
		log:        logger,
		nbkURL:     DefaultNBKBaseURL,
		erapiURL:   DefaultERAPIBaseURL,
		userAgent:  DefaultUserAgent,
		http:       &http.Client{Timeout: 10 * time.Second},
		ttl:        DefaultTTL,
		now:        time.Now,
		retries:    1,
		retryDelay: 500 * time.Millisecond,
		loc:        almatyLocation(),
	}
	for _, o := range opts {
		o(c)
	}
	return c
}

// almatyLocation loads Asia/Almaty and falls back to a fixed UTC+5 zone
// (Kazakhstan has no DST) when the tz database is unavailable.
func almatyLocation() *time.Location {
	if loc, err := time.LoadLocation("Asia/Almaty"); err == nil {
		return loc
	}
	return time.FixedZone("Asia/Almaty", 5*60*60)
}

// Rates returns the current rates: from the cache while it is fresh,
// otherwise from NBK, otherwise from open.er-api.com. When both sources
// fail, a stale cached value is returned if there is one.
func (c *Client) Rates(ctx context.Context) (Rates, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.now()
	if c.hasCache && now.Sub(c.fetchedAt) < c.ttl {
		return c.cached, nil
	}

	start := time.Now()
	r, err := c.fetch(ctx, now)
	if err != nil {
		if c.hasCache {
			c.log.Warn("fx: all sources failed, serving stale rates",
				slog.Any("error", err),
				slog.String("source", c.cached.Source),
				slog.Time("rates_date", c.cached.Date),
				slog.Duration("age", now.Sub(c.fetchedAt)))
			return c.cached, nil
		}
		return Rates{}, err
	}
	c.cached, c.fetchedAt, c.hasCache = r, now, true
	c.log.Info("fx: rates updated",
		slog.String("source", r.Source),
		slog.Time("rates_date", r.Date),
		slog.Float64("usd", r.USD),
		slog.Float64("cny", r.CNY),
		slog.Duration("duration", time.Since(start)))
	return r, nil
}

func (c *Client) fetch(ctx context.Context, now time.Time) (Rates, error) {
	r, nbkErr := c.fetchNBK(ctx, now)
	if nbkErr == nil {
		return r, nil
	}
	c.log.Warn("fx: primary source failed, using fallback",
		slog.String("source", SourceNBK), slog.Any("error", nbkErr))

	r, erErr := c.fetchERAPI(ctx, now)
	if erErr == nil {
		return r, nil
	}
	return Rates{}, fmt.Errorf("fx: no rates available: %w", errors.Join(nbkErr, erErr))
}

// --- National Bank of Kazakhstan ---

type nbkFeed struct {
	Date  string `xml:"date"`
	Items []struct {
		Title       string `xml:"title"`
		Description string `xml:"description"`
		Quant       string `xml:"quant"`
	} `xml:"item"`
}

// errNoUSD means the feed was fine but has no USD rate (nothing published yet).
var errNoUSD = errors.New("no USD rate in feed")

func (c *Client) fetchNBK(ctx context.Context, now time.Time) (Rates, error) {
	day := now.In(c.loc)
	var lastErr error
	for back := 0; back <= maxDaysBack; back++ {
		d := day.AddDate(0, 0, -back)
		fdate := d.Format(nbkDateLayout)
		body, err := c.get(ctx, c.nbkURL+"/rss/get_rates.cfm?fdate="+fdate)
		if err != nil {
			return Rates{}, fmt.Errorf("fx nbk %s: %w", fdate, err)
		}
		r, err := parseNBK(body, d, c.loc)
		if err == nil {
			return r, nil
		}
		if !errors.Is(err, errNoUSD) {
			return Rates{}, fmt.Errorf("fx nbk %s: %w", fdate, err)
		}
		lastErr = fmt.Errorf("fx nbk %s: %w", fdate, err)
		c.log.Debug("fx: nbk has no rates for date", slog.String("fdate", fdate))
	}
	return Rates{}, fmt.Errorf("fx nbk: no rates in the last %d days: %w", maxDaysBack+1, lastErr)
}

// parseNBK extracts USD and CNY from the NBK RSS XML. The rate per unit is
// description / quant. requested is used when the XML carries no valid date.
func parseNBK(body []byte, requested time.Time, loc *time.Location) (Rates, error) {
	var feed nbkFeed
	dec := xml.NewDecoder(bytes.NewReader(body))
	// Only ASCII fields are read, so any declared charset is safe to pass through.
	dec.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil }
	if err := dec.Decode(&feed); err != nil {
		return Rates{}, fmt.Errorf("decode xml: %w", err)
	}

	perUnit := func(code string) (float64, bool, error) {
		for _, it := range feed.Items {
			if !strings.EqualFold(strings.TrimSpace(it.Title), code) {
				continue
			}
			v, err := parseNumber(it.Description)
			if err != nil {
				return 0, false, fmt.Errorf("%s rate %q: %w", code, it.Description, err)
			}
			quant := 1.0
			if q := strings.TrimSpace(it.Quant); q != "" {
				if quant, err = parseNumber(q); err != nil {
					return 0, false, fmt.Errorf("%s quant %q: %w", code, it.Quant, err)
				}
			}
			if quant <= 0 {
				return 0, false, fmt.Errorf("%s quant %q must be positive", code, it.Quant)
			}
			return v / quant, true, nil
		}
		return 0, false, nil
	}

	usd, ok, err := perUnit("USD")
	if err != nil {
		return Rates{}, err
	}
	if !ok {
		return Rates{}, errNoUSD
	}
	if err := checkRange("USD", usd, minUSD, maxUSD); err != nil {
		return Rates{}, err
	}
	cny, ok, err := perUnit("CNY")
	if err != nil || !ok || checkRange("CNY", cny, minCNY, maxCNY) != nil {
		cny = 0 // CNY is only a fallback currency: unknown is acceptable
	}

	date := requested
	if d, err := time.ParseInLocation(nbkDateLayout, strings.TrimSpace(feed.Date), loc); err == nil {
		date = d
	}
	return Rates{USD: usd, CNY: cny, Date: dayStart(date, loc), Source: SourceNBK}, nil
}

// --- open.er-api.com ---

type erapiResponse struct {
	Result         string             `json:"result"`
	ErrorType      string             `json:"error-type"`
	TimeLastUpdate string             `json:"time_last_update_utc"`
	Rates          map[string]float64 `json:"rates"`
}

func (c *Client) fetchERAPI(ctx context.Context, now time.Time) (Rates, error) {
	body, err := c.get(ctx, c.erapiURL+"/v6/latest/USD")
	if err != nil {
		return Rates{}, fmt.Errorf("fx erapi: %w", err)
	}
	r, err := parseERAPI(body, now, c.loc)
	if err != nil {
		return Rates{}, fmt.Errorf("fx erapi: %w", err)
	}
	return r, nil
}

// parseERAPI converts USD-based rates into KZT per USD and KZT per CNY.
func parseERAPI(body []byte, now time.Time, loc *time.Location) (Rates, error) {
	var resp erapiResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return Rates{}, fmt.Errorf("decode json: %w", err)
	}
	if resp.Result != "success" {
		return Rates{}, fmt.Errorf("result %q (%s)", resp.Result, resp.ErrorType)
	}
	usd := resp.Rates["KZT"]
	if err := checkRange("USD", usd, minUSD, maxUSD); err != nil {
		return Rates{}, err
	}
	var cny float64
	if cnyPerUSD := resp.Rates["CNY"]; cnyPerUSD > 0 {
		cny = usd / cnyPerUSD
		if checkRange("CNY", cny, minCNY, maxCNY) != nil {
			cny = 0
		}
	}
	date := now
	if t, err := time.Parse(time.RFC1123Z, resp.TimeLastUpdate); err == nil {
		date = t
	}
	return Rates{USD: usd, CNY: cny, Date: dayStart(date, loc), Source: SourceERAPI}, nil
}

// --- helpers ---

func dayStart(t time.Time, loc *time.Location) time.Time {
	y, m, d := t.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, loc)
}

// parseNumber parses a decimal that may use a comma as the separator.
func parseNumber(s string) (float64, error) {
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", ".")
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, err
	}
	return v, nil
}

func checkRange(name string, v, lo, hi float64) error {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < lo || v > hi {
		return fmt.Errorf("implausible %s rate %v (expected %v..%v)", name, v, lo, hi)
	}
	return nil
}

// HTTPStatusError is returned for non-2xx responses.
type HTTPStatusError struct {
	StatusCode int
	URL        string
}

func (e *HTTPStatusError) Error() string {
	return fmt.Sprintf("unexpected status %d from %s", e.StatusCode, e.URL)
}

// get performs a GET with retries on network errors, 429 and 5xx.
func (c *Client) get(ctx context.Context, url string) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt <= c.retries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(c.retryDelay * time.Duration(attempt)):
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", c.userAgent)
		req.Header.Set("Accept", "application/xml, application/json, text/xml, */*")

		resp, err := c.http.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			lastErr = err
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxBodySize))
		resp.Body.Close()

		switch {
		case resp.StatusCode >= 200 && resp.StatusCode < 300:
			if readErr != nil {
				lastErr = readErr
				continue
			}
			return body, nil
		case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
			lastErr = &HTTPStatusError{StatusCode: resp.StatusCode, URL: req.URL.String()}
		default:
			return nil, &HTTPStatusError{StatusCode: resp.StatusCode, URL: req.URL.String()}
		}
	}
	return nil, lastErr
}
