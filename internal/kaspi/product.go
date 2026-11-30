package kaspi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Product is the subset of the product page data the bot needs.
type Product struct {
	SKU             string
	Title           string
	CardPrice       float64 // price shown on the card; use MinPrice for the real minimum
	Rating          float64
	ReviewsQuantity int
	ShopLink        string // relative, e.g. /p/<slug>-<sku>/
	Images          []Image
}

// Image holds the CDN variants of one gallery picture.
type Image struct {
	Small    string // ~13 KB, good for Telegram thumbnails
	Medium   string
	Large    string
	Original string // full-size, no format parameter; send this to image search
}

// MainImage returns the first gallery image.
func (p Product) MainImage() (Image, bool) {
	if len(p.Images) == 0 {
		return Image{}, false
	}
	return p.Images[0], true
}

// ErrProductNotFound is returned when the page does not describe a product.
var ErrProductNotFound = errors.New("kaspi product not found")

const itemMarker = "BACKEND.components.item = "

var ogImageRe = regexp.MustCompile(`<meta\s+property="og:image"\s+content="([^"]+)"`)

type pageItem struct {
	Card struct {
		ID              string  `json:"id"`
		Title           string  `json:"title"`
		ShopLink        string  `json:"shopLink"`
		Price           float64 `json:"price"`
		Rating          float64 `json:"rating"`
		ReviewsQuantity int     `json:"reviewsQuantity"`
	} `json:"card"`
	GalleryImages []struct {
		Small  string `json:"small"`
		Medium string `json:"medium"`
		Large  string `json:"large"`
	} `json:"galleryImages"`
}

// ParseProductPage extracts product data from the HTML of a Kaspi product page.
func ParseProductPage(html []byte) (Product, error) {
	raw, err := extractJSONObject(html, itemMarker)
	if err != nil {
		return Product{}, fmt.Errorf("%w: %v", ErrProductNotFound, err)
	}
	var item pageItem
	if err := json.Unmarshal(raw, &item); err != nil {
		return Product{}, fmt.Errorf("kaspi product page: decode item json: %w", err)
	}
	if item.Card.ID == "" {
		return Product{}, fmt.Errorf("%w: empty card", ErrProductNotFound)
	}

	p := Product{
		SKU:             item.Card.ID,
		Title:           strings.TrimSpace(item.Card.Title),
		CardPrice:       item.Card.Price,
		Rating:          item.Card.Rating,
		ReviewsQuantity: item.Card.ReviewsQuantity,
		ShopLink:        item.Card.ShopLink,
	}
	for _, g := range item.GalleryImages {
		if g.Large == "" && g.Small == "" {
			continue
		}
		p.Images = append(p.Images, Image{
			Small:    g.Small,
			Medium:   g.Medium,
			Large:    g.Large,
			Original: stripQuery(firstNonEmpty(g.Large, g.Medium, g.Small)),
		})
	}
	if len(p.Images) == 0 {
		if m := ogImageRe.FindSubmatch(html); m != nil {
			large := htmlUnescape(string(m[1]))
			orig := stripQuery(large)
			p.Images = append(p.Images, Image{
				Small:    orig + "?format=gallery-small",
				Medium:   orig + "?format=gallery-medium",
				Large:    large,
				Original: orig,
			})
		}
	}
	return p, nil
}

// extractJSONObject finds marker in data and returns the balanced JSON object
// that starts right after it. Braces inside JSON strings are ignored.
func extractJSONObject(data []byte, marker string) ([]byte, error) {
	start := bytes.Index(data, []byte(marker))
	if start < 0 {
		return nil, fmt.Errorf("marker %q not found", strings.TrimSpace(marker))
	}
	start += len(marker)
	if start >= len(data) || data[start] != '{' {
		return nil, errors.New("marker is not followed by a JSON object")
	}
	depth := 0
	inString, escaped := false, false
	for i := start; i < len(data); i++ {
		c := data[i]
		if inString {
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return data[start : i+1], nil
			}
		}
	}
	return nil, errors.New("unterminated JSON object")
}

func stripQuery(u string) string {
	if i := strings.IndexByte(u, '?'); i >= 0 {
		return u[:i]
	}
	return u
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func htmlUnescape(s string) string {
	return strings.NewReplacer("&amp;", "&", "&quot;", `"`, "&#39;", "'").Replace(s)
}
