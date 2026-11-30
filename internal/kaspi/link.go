package kaspi

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// Link identifies a Kaspi product in a particular city.
type Link struct {
	SKU    string
	CityID string
}

// ErrNotProductLink is returned when a URL is not a Kaspi product page link.
var ErrNotProductLink = errors.New("not a kaspi product link")

var (
	// Last path segment of /shop/p/<slug>-<sku>/ or /shop/p/<sku>/.
	skuSegmentRe = regexp.MustCompile(`(?:^|-)(\d{4,})$`)
	cityIDRe     = regexp.MustCompile(`^\d{9}$`)
	urlInTextRe  = regexp.MustCompile(`https?://[^\s<>"']+`)
)

// ParseURL extracts the SKU and city from a Kaspi product URL. If the URL has
// no valid "c" query parameter, defaultCity is used.
func ParseURL(raw, defaultCity string) (Link, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return Link{}, fmt.Errorf("%w: %v", ErrNotProductLink, err)
	}
	if !isKaspiHost(u.Hostname()) {
		return Link{}, fmt.Errorf("%w: host %q", ErrNotProductLink, u.Hostname())
	}

	segments := strings.Split(strings.Trim(u.Path, "/"), "/")
	// Expect .../p/<slug>-<sku>; the "shop" prefix is optional.
	pIdx := -1
	for i, s := range segments {
		if s == "p" {
			pIdx = i
		}
	}
	if pIdx < 0 || pIdx+1 >= len(segments) {
		return Link{}, fmt.Errorf("%w: path %q", ErrNotProductLink, u.Path)
	}
	m := skuSegmentRe.FindStringSubmatch(segments[pIdx+1])
	if m == nil {
		return Link{}, fmt.Errorf("%w: no sku in %q", ErrNotProductLink, u.Path)
	}

	city := u.Query().Get("c")
	if !cityIDRe.MatchString(city) {
		city = defaultCity
	}
	return Link{SKU: m[1], CityID: city}, nil
}

// FindURL returns the first Kaspi URL found in free text, e.g. a Telegram
// message that contains a shared link plus a description.
func FindURL(text string) (string, bool) {
	for _, candidate := range urlInTextRe.FindAllString(text, -1) {
		candidate = strings.TrimRight(candidate, ".,;:!?)]}»")
		u, err := url.Parse(candidate)
		if err == nil && isKaspiHost(u.Hostname()) {
			return candidate, true
		}
	}
	return "", false
}

func isKaspiHost(host string) bool {
	host = strings.ToLower(host)
	return host == "kaspi.kz" || strings.HasSuffix(host, ".kaspi.kz")
}

// ProductPageURL is the canonical product page URL; the slug is optional for Kaspi.
func ProductPageURL(baseURL string, l Link) string {
	return fmt.Sprintf("%s/shop/p/-%s/?c=%s", baseURL, url.PathEscape(l.SKU), url.QueryEscape(l.CityID))
}
