package kaspi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// maxShortLinkHops limits the redirect chain of a short link.
const maxShortLinkHops = 5

// ResolveLink turns any Kaspi product link into a Link. Full product links
// (kaspi.kz/shop/p/...) are parsed without network access. Short links from
// the mobile app (e.g. https://l.kaspi.kz/shop/Fo8hHtMwWVXY8aj) are resolved
// by reading their redirects without downloading the target page; the chain
// may only stay on kaspi.kz hosts. Anything else yields ErrNotProductLink.
func (c *Client) ResolveLink(ctx context.Context, raw, defaultCity string) (Link, error) {
	l, err := ParseURL(raw, defaultCity)
	if err == nil || !errors.Is(err, ErrNotProductLink) {
		return l, err
	}
	u, perr := url.Parse(strings.TrimSpace(raw))
	if perr != nil || !isShortLinkHost(u.Hostname()) {
		return Link{}, err
	}

	noFollow := *c.http
	noFollow.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	current := u
	for range maxShortLinkHops {
		next, err := c.redirectTarget(ctx, &noFollow, current)
		if err != nil {
			return Link{}, err
		}
		if !isKaspiHost(next.Hostname()) {
			return Link{}, fmt.Errorf("%w: short link leads outside kaspi.kz (%s)", ErrNotProductLink, next.Hostname())
		}
		if l, err := ParseURL(next.String(), defaultCity); err == nil {
			return l, nil
		}
		if !isShortLinkHost(next.Hostname()) {
			return Link{}, fmt.Errorf("%w: short link leads to %s", ErrNotProductLink, next.Redacted())
		}
		current = next
	}
	return Link{}, fmt.Errorf("%w: too many redirects in short link", ErrNotProductLink)
}

// redirectTarget requests u without following redirects and returns the
// Location it points to.
func (c *Client) redirectTarget(ctx context.Context, h *http.Client, u *url.URL) (*url.URL, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("kaspi short link: %w", err)
	}
	req.Header.Set("User-Agent", c.userAgent)
	resp, err := h.Do(req)
	if err != nil {
		return nil, fmt.Errorf("kaspi short link: %w", err)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	_ = resp.Body.Close()

	if resp.StatusCode < 300 || resp.StatusCode >= 400 {
		if resp.StatusCode >= 500 {
			return nil, fmt.Errorf("kaspi short link: %w", &HTTPStatusError{StatusCode: resp.StatusCode, URL: u.Redacted()})
		}
		return nil, fmt.Errorf("%w: short link answered %d without a redirect", ErrNotProductLink, resp.StatusCode)
	}
	loc := resp.Header.Get("Location")
	if loc == "" {
		return nil, fmt.Errorf("%w: redirect without Location", ErrNotProductLink)
	}
	next, err := u.Parse(loc) // relative locations are resolved against u
	if err != nil {
		return nil, fmt.Errorf("%w: bad redirect location: %w", ErrNotProductLink, err)
	}
	return next, nil
}

// isShortLinkHost reports a kaspi.kz subdomain other than the main site,
// such as l.kaspi.kz used by the app's "share" button.
func isShortLinkHost(host string) bool {
	host = strings.ToLower(host)
	return isKaspiHost(host) && host != "kaspi.kz" && host != "www.kaspi.kz"
}
