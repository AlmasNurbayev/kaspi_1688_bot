package telegram

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/apify"
	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/compare"
)

func blockTypes(m models.InputRichMessage) []models.RichBlockType {
	out := make([]models.RichBlockType, len(m.Blocks))
	for i, b := range m.Blocks {
		out[i] = b.Type
	}
	return out
}

func wantTypes(t *testing.T, m models.InputRichMessage, want ...models.RichBlockType) {
	t.Helper()
	got := blockTypes(m)
	if len(got) != len(want) {
		t.Fatalf("block types = %v, want %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("block types = %v, want %v", got, want)
		}
	}
}

// tableOf returns the first table block.
func tableOf(t *testing.T, m models.InputRichMessage) *models.InputRichBlockTable {
	t.Helper()
	for _, b := range m.Blocks {
		if b.Type == models.RichBlockTypeTable {
			return b.InputRichBlockTable
		}
	}
	t.Fatal("no table block")
	return nil
}

func rowTexts(row []models.RichBlockTableCell) []string {
	out := make([]string, len(row))
	for i, c := range row {
		out[i] = plainText(*c.Text)
	}
	return out
}

func TestBuildRichMessageSample(t *testing.T) {
	r := testReport(t, 7999, compare.Costs{FXMarkupPct: 0.5})
	m := BuildRichMessage(r, true)

	wantTypes(t, m, models.RichBlockTypeSectionHeading, models.RichBlockTypeCollage, models.RichBlockTypeTable)

	// Heading: Kaspi title as a link to the product page.
	h := m.Blocks[0].InputRichBlockSectionHeading
	if h.Text.Type != models.RichTextTypeURL || h.Text.RichTextURL.URL != r.ProductURL {
		t.Errorf("heading is not a link to the product page: %+v", h.Text)
	}
	if got := plainText(h.Text); got != "Лоток для бумаг черный" {
		t.Errorf("heading text = %q", got)
	}

	// Collage: Kaspi photo, then offer №1 with an alicdn thumbnail.
	photos := m.Blocks[1].InputRichBlockCollage.Blocks
	if len(photos) != 2 {
		t.Fatalf("collage has %d photos, want 2", len(photos))
	}
	for _, p := range photos {
		if p.Type != models.RichBlockTypePhoto {
			t.Errorf("collage child type = %q", p.Type)
		}
	}
	kaspiPhoto, offerPhoto := photos[0].InputRichBlockPhoto, photos[1].InputRichBlockPhoto
	if kaspiPhoto.Photo.Media != r.KaspiImageURL {
		t.Errorf("kaspi photo = %q", kaspiPhoto.Photo.Media)
	}
	if got, want := plainText(kaspiPhoto.Caption.Text), "Kaspi: от 7"+nbsp+"999"+nbsp+"₸ · продавцов: 3"; got != want {
		t.Errorf("kaspi caption = %q, want %q", got, want)
	}
	wantImg := "https://img.alicdn.com/img/ibank/O1CN01qEmAbFS70AI2XrKe_!!953246614-0-cib.jpg_220x220.jpg"
	if offerPhoto.Photo.Media != wantImg {
		t.Errorf("offer photo = %q, want %q", offerPhoto.Photo.Media, wantImg)
	}
	if got, want := plainText(offerPhoto.Caption.Text), "№1 на 1688: 2"+nbsp+"138"+nbsp+"₸ · партия от 1 шт."; got != want {
		t.Errorf("offer caption = %q, want %q", got, want)
	}

	// Table.
	tbl := tableOf(t, m)
	if !tbl.IsBordered || !tbl.IsStriped || !tbl.IsCompact {
		t.Errorf("table flags: %+v", tbl)
	}
	if len(tbl.Cells) < 3 {
		t.Fatalf("table has %d rows", len(tbl.Cells))
	}
	header := rowTexts(tbl.Cells[0])
	wantHeader := []string{"№", "Товар", "Цена 1688, ₸", "Мин. партия", "Рентабельность"}
	if strings.Join(header, "|") != strings.Join(wantHeader, "|") {
		t.Errorf("header = %v, want %v", header, wantHeader)
	}
	for _, c := range tbl.Cells[0] {
		if !c.IsHeader {
			t.Error("header cell without IsHeader")
		}
	}
	if len(tbl.Cells) != 1+1+len(r.Result.Rows) {
		t.Errorf("table rows = %d, want header + Kaspi + %d offers", len(tbl.Cells), len(r.Result.Rows))
	}

	kaspiRow := rowTexts(tbl.Cells[1])
	wantKaspi := []string{"K", "Kaspi", "7" + nbsp + "999", dash, dash}
	if strings.Join(kaspiRow, "|") != strings.Join(wantKaspi, "|") {
		t.Errorf("kaspi row = %v, want %v", kaspiRow, wantKaspi)
	}
	if u := tbl.Cells[1][1].Text.RichTextURL; u == nil || u.URL != r.ProductURL {
		t.Errorf("kaspi cell is not a link to the product: %+v", tbl.Cells[1][1].Text)
	}

	first := rowTexts(tbl.Cells[2])
	wantFirst := []string{"1", "金属网格文件架 桌面 A4 文件收纳架 办公多层资料架带提手稳固文", "2" + nbsp + "138", "1 шт.", "+274%"}
	// The long title is cut to 40 runes.
	if len([]rune(first[1])) > titleRunes {
		t.Errorf("title not truncated: %q", first[1])
	}
	wantFirst[1] = first[1]
	if strings.Join(first, "|") != strings.Join(wantFirst, "|") {
		t.Errorf("first row = %v, want %v", first, wantFirst)
	}
	if u := tbl.Cells[2][1].Text.RichTextURL; u == nil || u.URL != "https://detail.1688.com/offer/1085118761944.html" {
		t.Errorf("offer cell is not a link: %+v", tbl.Cells[2][1].Text)
	}

	// Caption: rates, no expenses.
	wantCaption := "1 CNY = 68,85" + nbsp + "₸ (+0,5% банк), НБ РК, 30.11.2026"
	if got := plainText(*tbl.Caption); got != wantCaption {
		t.Errorf("caption = %q, want %q", got, wantCaption)
	}

	// Every row has the same number of cells as the header.
	for i, row := range tbl.Cells {
		if len(row) != len(header) {
			t.Errorf("row %d has %d cells, want %d", i, len(row), len(header))
		}
	}

	// The message must serialise.
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"type":"collage"`, `"type":"table"`, `"is_bordered":true`, `"type":"url"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("json lacks %s", want)
		}
	}
}

func TestBuildRichMessageNetColumn(t *testing.T) {
	costs := compare.Costs{KaspiCommissionPct: 10, CargoPct: 20, CargoKZTPerUnit: 300, FXMarkupPct: 0.5}
	r := testReport(t, 7999, costs)
	tbl := tableOf(t, BuildRichMessage(r, true))

	header := rowTexts(tbl.Cells[0])
	if len(header) != 6 || header[5] != "Чистая рентабельность" {
		t.Fatalf("header = %v", header)
	}
	if got := rowTexts(tbl.Cells[1]); got[5] != dash {
		t.Errorf("kaspi row net cell = %q", got[5])
	}
	// landed = 2138.1 * 1.2 + 300 = 2865.7; revenue = 7999 * 0.9 = 7199.1.
	first := rowTexts(tbl.Cells[2])
	if first[4] != "+274%" || first[5] != "+151%" {
		t.Errorf("profit cells = %q / %q, want +274%% / +151%%", first[4], first[5])
	}
	wantCaption := "1 CNY = 68,85" + nbsp + "₸ (+0,5% банк), НБ РК, 30.11.2026. Расходы: комиссия Kaspi 10%, карго +20% и 300" + nbsp + "₸/шт."
	if got := plainText(*tbl.Caption); got != wantCaption {
		t.Errorf("caption = %q, want %q", got, wantCaption)
	}
	for i, row := range tbl.Cells {
		if len(row) != 6 {
			t.Errorf("row %d has %d cells", i, len(row))
		}
	}
}

func TestCostsCaption(t *testing.T) {
	tests := []struct {
		costs compare.Costs
		want  string
	}{
		{compare.Costs{FXMarkupPct: 0.5}, ""},
		{compare.Costs{KaspiCommissionPct: 12.5}, "комиссия Kaspi 12,5%"},
		{compare.Costs{CargoPct: 20}, "карго +20%"},
		{compare.Costs{CargoKZTPerUnit: 300}, "карго 300" + nbsp + "₸/шт."},
		{compare.Costs{KaspiCommissionPct: 10, CargoPct: 20}, "комиссия Kaspi 10%, карго +20%"},
	}
	for _, tt := range tests {
		got := Report{Result: compare.Result{Costs: tt.costs}}.costsCaption()
		if got != tt.want {
			t.Errorf("costsCaption(%+v) = %q, want %q", tt.costs, got, tt.want)
		}
	}
}

func TestBuildRichMessagePhotoVariants(t *testing.T) {
	full := testReport(t, 7999, compare.Costs{})

	noKaspiImg := full
	noKaspiImg.KaspiImageURL = ""

	noOfferImg := full
	noOfferImg.Result = compare.Build(7999, []apify.Item{{
		URL: "https://detail.1688.com/offer/1.html", Title: "x", Price: 10,
	}}, testRates, compare.Costs{})

	none := noOfferImg
	none.KaspiImageURL = ""

	tests := []struct {
		name        string
		r           Report
		withPhotos  bool
		want        []models.RichBlockType
		wantCaption string
	}{
		{"both", full, true, []models.RichBlockType{"heading", "collage", "table"}, ""},
		{"no kaspi image", noKaspiImg, true, []models.RichBlockType{"heading", "photo", "table"}, "№1 на 1688"},
		{"no offer image", noOfferImg, true, []models.RichBlockType{"heading", "photo", "table"}, "Kaspi: от"},
		{"no images at all", none, true, []models.RichBlockType{"heading", "table"}, ""},
		{"photos disabled", full, false, []models.RichBlockType{"heading", "table"}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := BuildRichMessage(tt.r, tt.withPhotos)
			wantTypes(t, m, tt.want...)
			if tt.wantCaption != "" {
				c := plainText(m.Blocks[1].InputRichBlockPhoto.Caption.Text)
				if !strings.HasPrefix(c, tt.wantCaption) {
					t.Errorf("photo caption = %q, want prefix %q", c, tt.wantCaption)
				}
			}
		})
	}

	if !HasPhotos(full) || HasPhotos(none) {
		t.Error("HasPhotos is wrong")
	}
}

func TestBuildRichMessageNoOffers(t *testing.T) {
	r := Report{
		Title:         "Товар",
		ProductURL:    "https://kaspi.kz/shop/p/-1/?c=710000000",
		KaspiImageURL: "https://resources.cdn-kaspi.kz/a.jpg",
		KaspiSellers:  1,
		Result:        compare.Build(7999, nil, testRates, compare.Costs{FXMarkupPct: 0.5}),
	}
	m := BuildRichMessage(r, true)
	// Kaspi photo only, no table, a note instead.
	wantTypes(t, m, models.RichBlockTypeSectionHeading, models.RichBlockTypePhoto, models.RichBlockTypeParagraph)
	if got := plainText(m.Blocks[2].InputRichBlockParagraph.Text); got != "На 1688 ничего не найдено." {
		t.Errorf("note = %q", got)
	}
}

func TestBuildRichMessageNoPrices(t *testing.T) {
	items := []apify.Item{
		{URL: "https://detail.1688.com/offer/1.html", Title: "без цены 1"},
		{URL: "https://detail.1688.com/offer/2.html", Title: "без цены 2"},
	}
	r := Report{
		Title:      "Товар",
		ProductURL: "https://kaspi.kz/shop/p/-1/?c=710000000",
		Result:     compare.Build(7999, items, testRates, compare.Costs{}),
	}
	if !r.Result.NoPrices() {
		t.Fatal("precondition: NoPrices")
	}
	m := BuildRichMessage(r, true)
	wantTypes(t, m, models.RichBlockTypeSectionHeading, models.RichBlockTypeTable, models.RichBlockTypeParagraph)
	tbl := tableOf(t, m)
	for _, row := range tbl.Cells[2:] {
		got := rowTexts(row)
		if got[2] != dash || got[3] != dash || got[4] != dash {
			t.Errorf("row without price = %v", got)
		}
	}
	if got := plainText(m.Blocks[2].InputRichBlockParagraph.Text); got != noPricesNote {
		t.Errorf("note = %q", got)
	}
}

func TestBuildRichMessageKaspiOutOfStock(t *testing.T) {
	r := testReport(t, 0, compare.Costs{KaspiCommissionPct: 10})
	m := BuildRichMessage(r, true)
	photos := m.Blocks[1].InputRichBlockCollage.Blocks
	if got := plainText(photos[0].InputRichBlockPhoto.Caption.Text); got != "Kaspi: нет в наличии" {
		t.Errorf("caption = %q", got)
	}
	tbl := tableOf(t, m)
	kaspiRow := rowTexts(tbl.Cells[1])
	if kaspiRow[2] != "нет в наличии" {
		t.Errorf("kaspi price cell = %q", kaspiRow[2])
	}
	// Prices stay, profitability is unknown.
	first := rowTexts(tbl.Cells[2])
	if first[2] == dash || first[4] != dash || first[5] != dash {
		t.Errorf("first row = %v", first)
	}
	if got := plainText(*tbl.Caption); !strings.Contains(got, "Цена Kaspi неизвестна") {
		t.Errorf("caption lacks the note: %q", got)
	}
}

func TestBuildRichMessageEdgeFixture(t *testing.T) {
	items := loadItems(t, "apify_search_edge.json")
	r := Report{
		Title:         "Edge",
		ProductURL:    "https://kaspi.kz/shop/p/-1/?c=710000000",
		KaspiImageURL: "https://resources.cdn-kaspi.kz/a.jpg",
		Result:        compare.Build(5000, items, testRates, compare.Costs{CargoPct: 10, FXMarkupPct: 0.5}),
	}
	m := BuildRichMessage(r, true)
	tbl := tableOf(t, m)
	if len(tbl.Cells) != 2+len(items) {
		t.Fatalf("rows = %d, want %d", len(tbl.Cells), 2+len(items))
	}
	for i, row := range tbl.Cells {
		if len(row) != 6 {
			t.Fatalf("row %d has %d cells", i, len(row))
		}
	}
	// Offers are in result order; those without a price are last and show dashes.
	seenNoPrice := false
	for i, row := range tbl.Cells[2:] {
		got := rowTexts(row)
		if got[0] != string(rune('1'+i)) {
			t.Errorf("row %d number = %q", i, got[0])
		}
		if got[2] == dash {
			seenNoPrice = true
			if got[4] != dash || got[5] != dash {
				t.Errorf("priceless row has profitability: %v", got)
			}
		} else if seenNoPrice {
			t.Errorf("priced row %v after a priceless one", got)
		}
	}
	if !seenNoPrice {
		t.Error("edge fixture should contain offers without a price")
	}
	if _, err := json.Marshal(m); err != nil {
		t.Fatal(err)
	}
}

func TestRatesCaptionUSDFallback(t *testing.T) {
	// No CNY rate: prices come from priceUsd and the caption says so.
	rates := testRates
	rates.CNY = 0
	items := []apify.Item{{
		URL: "https://detail.1688.com/offer/1.html", Title: "usd only",
		TieredPrices: []apify.Tier{{MinQuantity: 1, PriceUSD: 4.28, Unit: "件"}},
	}}
	r := Report{Result: compare.Build(7999, items, rates, compare.Costs{FXMarkupPct: 0.5})}
	want := "1 USD = 458,13" + nbsp + "₸ (+0,5% банк), НБ РК, 30.11.2026"
	if got := r.ratesCaption(); got != want {
		t.Errorf("caption = %q, want %q", got, want)
	}

	// CNY known but one offer is USD-only: both rates are listed.
	items = append(items, apify.Item{URL: "https://detail.1688.com/offer/2.html", Title: "cny", Price: 10})
	r = Report{Result: compare.Build(7999, items, testRates, compare.Costs{FXMarkupPct: 0.5})}
	if got := r.ratesCaption(); !strings.Contains(got, "1 CNY = 68,85") || !strings.Contains(got, "1 USD = 458,13") {
		t.Errorf("caption = %q", got)
	}
}

// TestRichMessageWireFormat sends the message through the real client to a
// local server and checks what would go to Telegram.
func TestRichMessageWireFormat(t *testing.T) {
	var gotPath, gotField string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		gotPath = req.URL.Path
		if err := req.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("parse form: %v", err)
		}
		gotField = req.FormValue("rich_message")
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":7,"date":0,"chat":{"id":1,"type":"private"}}}`))
	}))
	defer srv.Close()

	b, err := bot.New("123:test", bot.WithServerURL(srv.URL), bot.WithSkipGetMe())
	if err != nil {
		t.Fatal(err)
	}
	r := testReport(t, 7999, compare.Costs{KaspiCommissionPct: 10, FXMarkupPct: 0.5})
	msg, err := b.SendRichMessage(context.Background(), &bot.SendRichMessageParams{
		ChatID:      int64(1),
		RichMessage: BuildRichMessage(r, true),
	})
	if err != nil || msg.ID != 7 {
		t.Fatalf("SendRichMessage = %v, %v", msg, err)
	}
	if gotPath != "/bot123:test/sendRichMessage" {
		t.Errorf("path = %q", gotPath)
	}

	var decoded struct {
		Blocks []struct {
			Type string `json:"type"`
		} `json:"blocks"`
	}
	if err := json.Unmarshal([]byte(gotField), &decoded); err != nil {
		t.Fatalf("rich_message is not JSON: %v\n%s", err, gotField)
	}
	var types []string
	for _, bl := range decoded.Blocks {
		types = append(types, bl.Type)
	}
	if strings.Join(types, ",") != "heading,collage,table" {
		t.Errorf("wire block types = %v", types)
	}
	for _, want := range []string{`"photo":{"type":"photo","media":"https://resources.cdn-kaspi.kz`, `"is_striped":true`, `"is_header":true`, `"align":"right"`} {
		if !strings.Contains(gotField, want) {
			t.Errorf("wire JSON lacks %s:\n%s", want, gotField)
		}
	}
}
