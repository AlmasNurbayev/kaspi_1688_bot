package fx

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var testLoc = time.FixedZone("Asia/Almaty", 5*60*60)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("../../testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func testLogger() *slog.Logger { return slog.New(slog.DiscardHandler) }

// fakeClock is a manually advanced clock.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (f *fakeClock) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.t
}

func (f *fakeClock) Advance(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.t = f.t.Add(d)
}

func newClock() *fakeClock {
	return &fakeClock{t: time.Date(2026, 11, 30, 12, 0, 0, 0, testLoc)}
}

func newTestClient(nbk, erapi *httptest.Server, clock *fakeClock, extra ...Option) *Client {
	opts := []Option{
		WithNBKBaseURL(nbk.URL),
		WithERAPIBaseURL(erapi.URL),
		WithHTTPClient(nbk.Client()),
		WithRetries(0, time.Millisecond),
		WithClock(clock.Now),
	}
	return New(testLogger(), append(opts, extra...)...)
}

func nbkXML(date, usdQuant string, usd string) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?><rates><date>%s</date>
<item><title>USD</title><description>%s</description><quant>%s</quant></item></rates>`, date, usd, usdQuant)
}

const emptyNBK = `<?xml version="1.0" encoding="utf-8"?><rates><date>01.01.2026</date></rates>`

func failServer(t *testing.T, name string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request to %s: %s", name, r.URL)
		http.Error(w, "unexpected", http.StatusInternalServerError)
	}))
}

func downServer() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
}

func TestParseNBKFixture(t *testing.T) {
	r, err := parseNBK(readFixture(t, "nbk_rates.xml"), time.Date(2026, 11, 29, 0, 0, 0, 0, testLoc), testLoc)
	if err != nil {
		t.Fatal(err)
	}
	if r.USD != 458.13 || r.CNY != 68.85 {
		t.Errorf("USD=%v CNY=%v, want 458.13 and 68.85", r.USD, r.CNY)
	}
	if r.Source != SourceNBK {
		t.Errorf("source = %q", r.Source)
	}
	// The date comes from the XML, not from the requested one.
	if want := time.Date(2026, 11, 30, 0, 0, 0, 0, testLoc); !r.Date.Equal(want) {
		t.Errorf("date = %v, want %v", r.Date, want)
	}
}

func TestParseNBKQuant(t *testing.T) {
	body := `<rates><date>30.11.2026</date>
<item><title>USD</title><description>45813</description><quant>100</quant></item>
<item><title>CNY</title><description>6885,5</description><quant>100</quant></item></rates>`
	r, err := parseNBK([]byte(body), time.Now(), testLoc)
	if err != nil {
		t.Fatal(err)
	}
	if r.USD != 458.13 {
		t.Errorf("USD = %v, want 458.13", r.USD)
	}
	if r.CNY != 68.855 {
		t.Errorf("CNY = %v, want 68.855 (comma decimal, quant 100)", r.CNY)
	}
}

func TestParseNBKRejectsBadValues(t *testing.T) {
	cases := map[string]string{
		"zero":       nbkXML("30.11.2026", "1", "0"),
		"negative":   nbkXML("30.11.2026", "1", "-458"),
		"too small":  nbkXML("30.11.2026", "1", "4.58"),
		"too big":    nbkXML("30.11.2026", "1", "45800"),
		"NaN":        nbkXML("30.11.2026", "1", "NaN"),
		"Inf":        nbkXML("30.11.2026", "1", "Inf"),
		"text":       nbkXML("30.11.2026", "1", "abc"),
		"zero quant": nbkXML("30.11.2026", "0", "458.13"),
		"not xml":    "<html>blocked",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if r, err := parseNBK([]byte(body), time.Now(), testLoc); err == nil {
				t.Errorf("want error, got %+v", r)
			}
		})
	}
}

func TestParseNBKImplausibleCNYIsDropped(t *testing.T) {
	body := `<rates><date>30.11.2026</date>
<item><title>USD</title><description>458.13</description><quant>1</quant></item>
<item><title>CNY</title><description>0.01</description><quant>1</quant></item></rates>`
	r, err := parseNBK([]byte(body), time.Now(), testLoc)
	if err != nil {
		t.Fatal(err)
	}
	if r.USD != 458.13 || r.CNY != 0 {
		t.Errorf("USD=%v CNY=%v, want 458.13 and 0", r.USD, r.CNY)
	}
}

func TestParseERAPIFixture(t *testing.T) {
	r, err := parseERAPI(readFixture(t, "erapi_latest_usd.json"), time.Now(), testLoc)
	if err != nil {
		t.Fatal(err)
	}
	if r.USD != 458.146495 {
		t.Errorf("USD = %v", r.USD)
	}
	if want := 458.146495 / 6.663913; math.Abs(r.CNY-want) > 1e-9 {
		t.Errorf("CNY = %v, want KZT/CNY = %v", r.CNY, want)
	}
	if r.Source != SourceERAPI {
		t.Errorf("source = %q", r.Source)
	}
	if want := time.Date(2026, 11, 30, 0, 0, 0, 0, testLoc); !r.Date.Equal(want) {
		t.Errorf("date = %v, want %v", r.Date, want)
	}
}

func TestParseERAPIRejects(t *testing.T) {
	cases := map[string]string{
		"error result": `{"result":"error","error-type":"quota-reached"}`,
		"no KZT":       `{"result":"success","rates":{"CNY":6.66}}`,
		"zero KZT":     `{"result":"success","rates":{"KZT":0,"CNY":6.66}}`,
		"huge KZT":     `{"result":"success","rates":{"KZT":1e9}}`,
		"not json":     `<html>`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if r, err := parseERAPI([]byte(body), time.Now(), testLoc); err == nil {
				t.Errorf("want error, got %+v", r)
			}
		})
	}
}

func TestRatesFromNBK(t *testing.T) {
	xmlBody := readFixture(t, "nbk_rates.xml")
	var gotFdate, gotUA string
	nbk := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rss/get_rates.cfm" {
			http.NotFound(w, r)
			return
		}
		gotFdate, gotUA = r.URL.Query().Get("fdate"), r.UserAgent()
		_, _ = w.Write(xmlBody)
	}))
	defer nbk.Close()
	erapi := failServer(t, "erapi")
	defer erapi.Close()

	c := newTestClient(nbk, erapi, newClock())
	r, err := c.Rates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if r.USD != 458.13 || r.CNY != 68.85 || r.Source != SourceNBK {
		t.Errorf("unexpected rates %+v", r)
	}
	if gotFdate != "30.11.2026" {
		t.Errorf("fdate = %q, want 30.11.2026", gotFdate)
	}
	if !strings.Contains(gotUA, "Mozilla") {
		t.Errorf("browser user agent expected, got %q", gotUA)
	}
}

func TestRatesUsesAlmatyDate(t *testing.T) {
	// 22:00 UTC on 29 Nov is already 03:00 on 30 Nov in Almaty.
	clock := &fakeClock{t: time.Date(2026, 11, 29, 22, 0, 0, 0, time.UTC)}
	var fdates []string
	nbk := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fdates = append(fdates, r.URL.Query().Get("fdate"))
		_, _ = w.Write([]byte(nbkXML("30.11.2026", "1", "458.13")))
	}))
	defer nbk.Close()
	erapi := failServer(t, "erapi")
	defer erapi.Close()

	c := newTestClient(nbk, erapi, clock, func(c *Client) { c.loc = testLoc })
	if _, err := c.Rates(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(fdates) != 1 || fdates[0] != "30.11.2026" {
		t.Errorf("fdates = %v, want [30.11.2026]", fdates)
	}
}

func TestNBKWalksBackDays(t *testing.T) {
	var mu sync.Mutex
	var fdates []string
	nbk := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fd := r.URL.Query().Get("fdate")
		mu.Lock()
		fdates = append(fdates, fd)
		mu.Unlock()
		if fd == "28.11.2026" {
			_, _ = w.Write([]byte(nbkXML("28.11.2026", "1", "457.50")))
			return
		}
		_, _ = w.Write([]byte(emptyNBK))
	}))
	defer nbk.Close()
	erapi := failServer(t, "erapi")
	defer erapi.Close()

	c := newTestClient(nbk, erapi, newClock())
	r, err := c.Rates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"30.11.2026", "29.11.2026", "28.11.2026"}
	if strings.Join(fdates, ",") != strings.Join(want, ",") {
		t.Errorf("requested fdates %v, want %v", fdates, want)
	}
	if r.USD != 457.5 || r.Source != SourceNBK {
		t.Errorf("unexpected rates %+v", r)
	}
	if wantDate := time.Date(2026, 11, 28, 0, 0, 0, 0, testLoc); !r.Date.Equal(wantDate) {
		t.Errorf("date = %v, want %v", r.Date, wantDate)
	}
}

func TestNBKEmptyForAWeekFallsBack(t *testing.T) {
	var nbkCalls atomic.Int32
	nbk := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nbkCalls.Add(1)
		_, _ = w.Write([]byte(emptyNBK))
	}))
	defer nbk.Close()
	erapi := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(readFixture(t, "erapi_latest_usd.json"))
	}))
	defer erapi.Close()

	r, err := newTestClient(nbk, erapi, newClock()).Rates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := nbkCalls.Load(); got != maxDaysBack+1 {
		t.Errorf("NBK requests = %d, want %d (today + %d days back)", got, maxDaysBack+1, maxDaysBack)
	}
	if r.Source != SourceERAPI {
		t.Errorf("source = %q, want fallback", r.Source)
	}
}

func TestFallbackWhenNBKDown(t *testing.T) {
	nbk := downServer()
	defer nbk.Close()
	var gotUA string
	erapi := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v6/latest/USD" {
			http.NotFound(w, r)
			return
		}
		gotUA = r.UserAgent()
		_, _ = w.Write(readFixture(t, "erapi_latest_usd.json"))
	}))
	defer erapi.Close()

	r, err := newTestClient(nbk, erapi, newClock()).Rates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if r.Source != SourceERAPI || r.USD != 458.146495 {
		t.Errorf("unexpected rates %+v", r)
	}
	if want := 458.146495 / 6.663913; math.Abs(r.CNY-want) > 1e-9 {
		t.Errorf("CNY = %v, want %v", r.CNY, want)
	}
	if gotUA == "" {
		t.Error("user agent must be set")
	}
}

func TestFallbackWhenNBKReturnsGarbage(t *testing.T) {
	nbk := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(nbkXML("30.11.2026", "1", "4580000")))
	}))
	defer nbk.Close()
	erapi := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(readFixture(t, "erapi_latest_usd.json"))
	}))
	defer erapi.Close()

	r, err := newTestClient(nbk, erapi, newClock()).Rates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if r.Source != SourceERAPI {
		t.Errorf("implausible NBK value must trigger fallback, got %+v", r)
	}
}

func TestRetryOnServerError(t *testing.T) {
	var calls atomic.Int32
	nbk := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			http.Error(w, "boom", http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(nbkXML("30.11.2026", "1", "458.13")))
	}))
	defer nbk.Close()
	erapi := failServer(t, "erapi")
	defer erapi.Close()

	c := newTestClient(nbk, erapi, newClock(), WithRetries(1, time.Millisecond))
	r, err := c.Rates(context.Background())
	if err != nil || r.Source != SourceNBK {
		t.Fatalf("rates %+v, err %v", r, err)
	}
	if calls.Load() != 2 {
		t.Errorf("calls = %d, want 2", calls.Load())
	}
}

func TestBothDownCold(t *testing.T) {
	nbk, erapi := downServer(), downServer()
	defer nbk.Close()
	defer erapi.Close()
	_, err := newTestClient(nbk, erapi, newClock()).Rates(context.Background())
	if err == nil {
		t.Fatal("want error when both sources are down and cache is cold")
	}
}

func TestBothDownServesStale(t *testing.T) {
	var down atomic.Bool
	nbk := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(nbkXML("30.11.2026", "1", "458.13")))
	}))
	defer nbk.Close()
	erapi := downServer()
	defer erapi.Close()

	clock := newClock()
	c := newTestClient(nbk, erapi, clock, WithTTL(time.Hour))
	first, err := c.Rates(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	down.Store(true)
	clock.Advance(2 * time.Hour) // cache is now stale
	got, err := c.Rates(context.Background())
	if err != nil {
		t.Fatalf("stale value expected, got error %v", err)
	}
	if got != first {
		t.Errorf("stale = %+v, want %+v", got, first)
	}
}

func TestCacheTTL(t *testing.T) {
	var calls atomic.Int32
	nbk := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte(nbkXML("30.11.2026", "1", "458.13")))
	}))
	defer nbk.Close()
	erapi := failServer(t, "erapi")
	defer erapi.Close()

	clock := newClock()
	c := newTestClient(nbk, erapi, clock, WithTTL(time.Hour))
	ctx := context.Background()

	for range 3 {
		if _, err := c.Rates(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("calls within TTL = %d, want 1", calls.Load())
	}

	clock.Advance(59 * time.Minute)
	if _, err := c.Rates(ctx); err != nil || calls.Load() != 1 {
		t.Fatalf("still within TTL: calls = %d, err %v", calls.Load(), err)
	}

	clock.Advance(2 * time.Minute)
	if _, err := c.Rates(ctx); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Errorf("calls after TTL = %d, want 2", calls.Load())
	}
}

func TestConcurrentColdCacheFetchesOnce(t *testing.T) {
	var calls atomic.Int32
	nbk := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		time.Sleep(20 * time.Millisecond)
		_, _ = w.Write([]byte(nbkXML("30.11.2026", "1", "458.13")))
	}))
	defer nbk.Close()
	erapi := failServer(t, "erapi")
	defer erapi.Close()

	c := newTestClient(nbk, erapi, newClock())
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if r, err := c.Rates(context.Background()); err != nil || r.USD != 458.13 {
				t.Errorf("rates %+v, err %v", r, err)
			}
		}()
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Errorf("network calls = %d, want 1", calls.Load())
	}
}

func TestContextCancelled(t *testing.T) {
	nbk := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer nbk.Close()
	erapi := downServer()
	defer erapi.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := newTestClient(nbk, erapi, newClock()).Rates(ctx); err == nil {
		t.Fatal("want error for cancelled context")
	}
}
