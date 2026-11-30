package kaspi

import (
	"errors"
	"testing"
)

func TestParseURL(t *testing.T) {
	const def = "710000000"
	tests := []struct {
		name    string
		raw     string
		want    Link
		wantErr bool
	}{
		{
			name: "shared link from README",
			raw:  "https://kaspi.kz/shop/p/lotok-dlja-bumag-chernyi-hoz-empire-or-05-bl-182357521/?c=710000000&sr=6&qid=e213bb5fa3a36b144344211ef2e2461f&ref=shared_link",
			want: Link{SKU: "182357521", CityID: "710000000"},
		},
		{
			name: "almaty city",
			raw:  "https://kaspi.kz/shop/p/some-product-106183439/?c=750000000",
			want: Link{SKU: "106183439", CityID: "750000000"},
		},
		{
			name: "no city uses default",
			raw:  "https://kaspi.kz/shop/p/some-product-106183439/",
			want: Link{SKU: "106183439", CityID: def},
		},
		{
			name: "invalid city uses default",
			raw:  "https://kaspi.kz/shop/p/x-106183439?c=abc",
			want: Link{SKU: "106183439", CityID: def},
		},
		{
			name: "without slug",
			raw:  "https://kaspi.kz/shop/p/-182357521/",
			want: Link{SKU: "182357521", CityID: def},
		},
		{
			name: "bare sku without trailing slash",
			raw:  "http://www.kaspi.kz/shop/p/182357521",
			want: Link{SKU: "182357521", CityID: def},
		},
		{
			name: "reviews tab",
			raw:  "https://kaspi.kz/shop/p/x-182357521/?c=750000000&v=reviews",
			want: Link{SKU: "182357521", CityID: "750000000"},
		},
		{name: "other host", raw: "https://example.com/shop/p/x-182357521/", wantErr: true},
		{name: "lookalike host", raw: "https://kaspi.kz.evil.com/shop/p/x-182357521/", wantErr: true},
		{name: "category page", raw: "https://kaspi.kz/shop/c/office%20supplies/", wantErr: true},
		{name: "no sku", raw: "https://kaspi.kz/shop/p/some-product/", wantErr: true},
		{name: "garbage", raw: "::not a url", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseURL(tt.raw, def)
			if tt.wantErr {
				if !errors.Is(err, ErrNotProductLink) {
					t.Fatalf("want ErrNotProductLink, got %v (link %+v)", err, got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestFindURL(t *testing.T) {
	tests := []struct {
		text string
		want string
		ok   bool
	}{
		{
			text: "Посмотри на Kaspi: https://kaspi.kz/shop/p/x-182357521/?c=710000000.",
			want: "https://kaspi.kz/shop/p/x-182357521/?c=710000000",
			ok:   true,
		},
		{
			text: "https://example.com/a и https://kaspi.kz/shop/p/x-1234567/",
			want: "https://kaspi.kz/shop/p/x-1234567/",
			ok:   true,
		},
		{text: "просто текст", ok: false},
		{text: "https://example.com/shop/p/x-182357521/", ok: false},
	}
	for _, tt := range tests {
		got, ok := FindURL(tt.text)
		if ok != tt.ok || got != tt.want {
			t.Errorf("FindURL(%q) = %q, %v; want %q, %v", tt.text, got, ok, tt.want, tt.ok)
		}
	}
}

func TestProductPageURL(t *testing.T) {
	got := ProductPageURL("https://kaspi.kz", Link{SKU: "182357521", CityID: "710000000"})
	if want := "https://kaspi.kz/shop/p/-182357521/?c=710000000"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
