package kaspi

import (
	"errors"
	"os"
	"testing"
)

func TestParseProductPageFixture(t *testing.T) {
	html, err := os.ReadFile("../../testdata/kaspi_product_182357521.html")
	if err != nil {
		t.Fatal(err)
	}
	p, err := ParseProductPage(html)
	if err != nil {
		t.Fatal(err)
	}
	if p.SKU != "182357521" {
		t.Errorf("SKU = %q", p.SKU)
	}
	if p.Title != "Лоток для бумаг черный, HOZ EMPIRE Or-05 bl" {
		t.Errorf("Title = %q", p.Title)
	}
	if p.CardPrice != 7999 {
		t.Errorf("CardPrice = %v", p.CardPrice)
	}
	if len(p.Images) < 2 {
		t.Fatalf("expected several images, got %d", len(p.Images))
	}
	img, ok := p.MainImage()
	if !ok {
		t.Fatal("no main image")
	}
	want := Image{
		Small:    "https://resources.cdn-kaspi.kz/img/m/p/p87/pf0/198260931.jpg?format=gallery-small",
		Medium:   "https://resources.cdn-kaspi.kz/img/m/p/p87/pf0/198260931.jpg?format=gallery-medium",
		Large:    "https://resources.cdn-kaspi.kz/img/m/p/p87/pf0/198260931.jpg?format=gallery-large",
		Original: "https://resources.cdn-kaspi.kz/img/m/p/p87/pf0/198260931.jpg",
	}
	if img != want {
		t.Errorf("MainImage = %+v, want %+v", img, want)
	}
}

func TestParseProductPageOgImageFallback(t *testing.T) {
	html := []byte(`<html><head><meta property="og:image" content="https://resources.cdn-kaspi.kz/img/m/p/a/b/1.jpg?format=gallery-large"></head>
<script>BACKEND.components.item = {"card":{"id":"42","title":" Тест { } \" "},"galleryImages":[]};</script></html>`)
	p, err := ParseProductPage(html)
	if err != nil {
		t.Fatal(err)
	}
	if p.Title != `Тест { } "` {
		t.Errorf("Title = %q", p.Title)
	}
	img, ok := p.MainImage()
	if !ok || img.Original != "https://resources.cdn-kaspi.kz/img/m/p/a/b/1.jpg" ||
		img.Small != "https://resources.cdn-kaspi.kz/img/m/p/a/b/1.jpg?format=gallery-small" {
		t.Errorf("fallback image = %+v, %v", img, ok)
	}
}

func TestParseProductPageNotFound(t *testing.T) {
	for name, html := range map[string]string{
		"no marker":    "<html>404</html>",
		"empty card":   `BACKEND.components.item = {"card":{}};`,
		"unterminated": `BACKEND.components.item = {"card":{"id":"1"`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseProductPage([]byte(html)); !errors.Is(err, ErrProductNotFound) {
				t.Errorf("want ErrProductNotFound, got %v", err)
			}
		})
	}
}
