package telegram

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/apify"
	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/compare"
)

func TestRenderHTMLSample(t *testing.T) {
	r := testReport(t, 7999, compare.Costs{KaspiCommissionPct: 10, FXMarkupPct: 0.5})
	parts := RenderHTML(r)
	if len(parts) != 3 {
		t.Fatalf("got %d messages, want summary + table + links", len(parts))
	}

	top := parts[0]
	for _, want := range []string{
		`<b><a href="https://kaspi.kz/shop/p/-182357521/?c=710000000">Лоток для бумаг черный</a></b>`,
		"Kaspi: от 7" + nbsp + "999" + nbsp + "₸ · продавцов: 3",
		"№1 на 1688: 2" + nbsp + "138" + nbsp + "₸",
		"1 CNY = 68,85",
		"комиссия Kaspi 10%",
	} {
		if !strings.Contains(top, want) {
			t.Errorf("summary lacks %q:\n%s", want, top)
		}
	}

	table := parts[1]
	if !strings.HasPrefix(table, "<pre>") || !strings.HasSuffix(table, "</pre>") {
		t.Fatalf("table is not a <pre> block:\n%s", table)
	}
	lines := strings.Split(strings.TrimSuffix(strings.TrimPrefix(table, "<pre>"), "</pre>"), "\n")
	if len(lines) != 2+len(r.Result.Rows) {
		t.Fatalf("table has %d lines, want header + Kaspi + %d offers", len(lines), len(r.Result.Rows))
	}
	if !strings.Contains(lines[0], "Чистая") || !strings.Contains(lines[0], "Рент.") {
		t.Errorf("header = %q", lines[0])
	}
	// Columns line up: every line has the same width in characters.
	w := utf8.RuneCountInString(lines[0])
	for i, l := range lines {
		if got := utf8.RuneCountInString(l); got != w {
			t.Errorf("line %d is %d chars wide, want %d: %q", i, got, w, l)
		}
	}
	if !strings.HasPrefix(lines[1], "K") || !strings.Contains(lines[2], "+274%") {
		t.Errorf("rows: %q / %q", lines[1], lines[2])
	}

	links := parts[2]
	for _, want := range []string{
		"<b>Ссылки</b>",
		`K. <a href="https://kaspi.kz/shop/p/-182357521/?c=710000000">Kaspi</a>`,
		`1. <a href="https://detail.1688.com/offer/1085118761944.html">`,
	} {
		if !strings.Contains(links, want) {
			t.Errorf("links lack %q:\n%s", want, links)
		}
	}
}

func TestRenderHTMLEscapes(t *testing.T) {
	items := []apify.Item{{
		URL:   "https://detail.1688.com/offer/1.html?a=1&b=2",
		Title: `<script>alert("x")</script> & co`,
		Price: 10,
	}}
	r := Report{
		Title:      `Товар <b>&</b>`,
		ProductURL: "https://kaspi.kz/shop/p/-1/?c=710000000&x=1",
		Result:     compare.Build(7999, items, testRates, compare.Costs{}),
	}
	joined := strings.Join(RenderHTML(r), "\n")
	for _, bad := range []string{"<script>", "<b>&</b>"} {
		if strings.Contains(joined, bad) {
			t.Errorf("unescaped %q in:\n%s", bad, joined)
		}
	}
	for _, want := range []string{"&lt;script&gt;", `href="https://detail.1688.com/offer/1.html?a=1&amp;b=2"`, "&amp; co"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in:\n%s", want, joined)
		}
	}
}

func TestRenderHTMLSplitsLongTables(t *testing.T) {
	items := make([]apify.Item, 100)
	for i := range items {
		items[i] = apify.Item{
			URL:   fmt.Sprintf("https://detail.1688.com/offer/%d.html", 1000000+i),
			Title: strings.Repeat("длинное название товара ", 5),
			Price: float64(10 + i),
		}
	}
	r := Report{
		Title:      "Товар",
		ProductURL: "https://kaspi.kz/shop/p/-1/?c=710000000",
		Result:     compare.Build(7999, items, testRates, compare.Costs{CargoPct: 10, FXMarkupPct: 0.5}),
	}
	parts := RenderHTML(r)
	if len(parts) < 4 {
		t.Fatalf("expected the table and links to be split, got %d messages", len(parts))
	}
	rows, linkLines := 0, 0
	for i, p := range parts {
		if n := utf8.RuneCountInString(p); n > 4096 {
			t.Errorf("message %d has %d chars, over the Telegram limit", i, n)
		}
		if strings.HasPrefix(p, "<pre>") {
			if !strings.Contains(p, "Чистая") {
				t.Errorf("table part %d has no header row", i)
			}
			rows += strings.Count(p, "\n") // header + rows - 1 newlines
			rows--
		}
		if strings.HasPrefix(p, "<b>Ссылки</b>") {
			linkLines += strings.Count(p, "\n")
		}
	}
	if rows < 100 || linkLines < 100 {
		t.Errorf("rows kept: table %d, links %d; want >= 100 each", rows, linkLines)
	}
	if strings.Count(strings.Join(parts, "\n"), "detail.1688.com/offer/") != 100 {
		t.Error("not every offer link is present exactly once")
	}
}

func TestRenderHTMLNoOffers(t *testing.T) {
	r := Report{
		Title:      "Товар",
		ProductURL: "https://kaspi.kz/shop/p/-1/?c=710000000",
		Result:     compare.Build(0, nil, testRates, compare.Costs{}),
	}
	parts := RenderHTML(r)
	if len(parts) != 1 {
		t.Fatalf("got %d messages, want 1", len(parts))
	}
	for _, want := range []string{"Kaspi: нет в наличии", "На 1688 ничего не найдено."} {
		if !strings.Contains(parts[0], want) {
			t.Errorf("message lacks %q:\n%s", want, parts[0])
		}
	}
	if strings.Contains(parts[0], "<pre>") {
		t.Error("no table expected")
	}
}
