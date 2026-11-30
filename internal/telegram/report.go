package telegram

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/compare"
)

const (
	// titleRunes is how many characters of a 1688 title go to a table cell.
	titleRunes = 40
	// maxTableRows keeps the message below Telegram's 500-block limit (every
	// table row counts as a block). Apify returns at most 100 offers anyway.
	maxTableRows = 400
	// thumbSuffix asks the alicdn resizer for a small real JPEG; plain
	// img.alicdn.com URLs are served as webp, which sendRichMessage may refuse.
	thumbSuffix = "_220x220.jpg"
)

// Report is everything the reply needs: the Kaspi product and the comparison.
// It is rendered either as a rich message (BuildRichMessage) or, as a
// fallback, as HTML text (RenderHTML).
type Report struct {
	Title         string // Kaspi product title
	ProductURL    string // Kaspi product page
	KaspiImageURL string // Kaspi picture shown next to the 1688 one; may be empty
	KaspiSellers  int    // number of Kaspi sellers, 0 when unknown
	Result        compare.Result
}

// displayRow is one table row already formatted as text.
type displayRow struct {
	Num   string
	Title string
	URL   string
	Price string
	Lot   string
	Gross string
	Net   string // empty column is dropped by the renderers when !ShowNet
}

func (r Report) kaspiTitle() string {
	if t := truncateRunes(r.Title, 200); t != "" {
		return t
	}
	return "Товар Kaspi"
}

// header returns the column titles.
func (r Report) header() []string {
	h := []string{"№", "Товар", "Цена 1688, ₸", "Мин. партия", "Рентабельность"}
	if r.Result.ShowNet() {
		h = append(h, "Чистая рентабельность")
	}
	return h
}

// cells returns the row as a slice that matches header().
func (r Report) cells(d displayRow) []string {
	c := []string{d.Num, d.Title, d.Price, d.Lot, d.Gross}
	if r.Result.ShowNet() {
		c = append(c, d.Net)
	}
	return c
}

// rows returns the Kaspi row followed by the 1688 offers in result order.
func (r Report) rows() []displayRow {
	res := r.Result
	kaspi := displayRow{Num: "K", Title: "Kaspi", URL: r.ProductURL, Lot: dash, Gross: dash, Net: dash}
	if res.KaspiPriceKnown() {
		kaspi.Price = formatKZT(res.KaspiMinKZT)
	} else {
		kaspi.Price = "нет в наличии"
	}
	out := []displayRow{kaspi}

	for i, row := range res.Rows {
		if i >= maxTableRows {
			break
		}
		title := truncateRunes(row.Title, titleRunes)
		if title == "" {
			title = "Предложение 1688"
		}
		d := displayRow{
			Num:   fmt.Sprint(i + 1),
			Title: title,
			URL:   row.URL,
			Price: dash,
			Lot:   dash,
			Gross: dash,
			Net:   dash,
		}
		if row.PriceKZT > 0 {
			d.Price = formatKZT(row.PriceKZT)
		}
		if row.MinQty > 0 {
			d.Lot = fmt.Sprintf("%s %s", formatInt(float64(row.MinQty)), unitOrDefault(row.Unit))
		}
		if row.HasProfit {
			d.Gross = formatSignedPct(row.Profit.GrossPct)
			d.Net = formatSignedPct(row.Profit.NetPct)
		}
		out = append(out, d)
	}
	return out
}

func unitOrDefault(u string) string {
	if u == "" {
		return "шт."
	}
	return u
}

// kaspiCaption is the caption of the Kaspi photo.
func (r Report) kaspiCaption() string {
	if !r.Result.KaspiPriceKnown() {
		return "Kaspi: нет в наличии"
	}
	s := "Kaspi: от " + formatTenge(r.Result.KaspiMinKZT)
	if r.KaspiSellers > 0 {
		s += fmt.Sprintf(" · продавцов: %d", r.KaspiSellers)
	}
	return s
}

// offerCaption is the caption of the 1688 photo (offer №1).
func (r Report) offerCaption() string {
	if len(r.Result.Rows) == 0 {
		return ""
	}
	first := r.Result.Rows[0]
	if first.PriceKZT <= 0 {
		return "№1 на 1688: цена не указана"
	}
	s := "№1 на 1688: " + formatTenge(first.PriceKZT)
	if first.MinQty > 0 {
		s += fmt.Sprintf(" · партия от %s %s", formatInt(float64(first.MinQty)), unitOrDefault(first.Unit))
	}
	return s
}

// ratesCaption describes the exchange rates used for the 1688 prices.
func (r Report) ratesCaption() string {
	res := r.Result
	rates := res.Rates
	fee := ""
	if m := res.Costs.FXMarkupPct; m > 0 {
		fee = fmt.Sprintf(" (+%s банк)", formatPlainPct(m))
	}

	usedUSD := false
	for _, row := range res.Rows {
		if row.Source == compare.PriceFromUSD {
			usedUSD = true
			break
		}
	}

	var s string
	switch {
	case rates.CNY > 0:
		s = fmt.Sprintf("1 CNY = %s%s%s%s", formatDecimal(rates.CNY, 2), nbsp, tenge, fee)
		if usedUSD && rates.USD > 0 {
			s += fmt.Sprintf(", часть цен через USD: 1 USD = %s%s%s", formatDecimal(rates.USD, 2), nbsp, tenge)
		}
	case rates.USD > 0:
		s = fmt.Sprintf("1 USD = %s%s%s%s", formatDecimal(rates.USD, 2), nbsp, tenge, fee)
	default:
		return ""
	}
	if rates.Source != "" {
		s += ", " + rates.Source
	}
	if !rates.Date.IsZero() {
		s += ", " + rates.Date.Format("02.01.2006")
	}
	return s
}

// costsCaption lists the configured expenses; empty when there are none.
func (r Report) costsCaption() string {
	c := r.Result.Costs
	var parts []string
	if c.KaspiCommissionPct > 0 {
		parts = append(parts, "комиссия Kaspi "+formatPlainPct(c.KaspiCommissionPct))
	}
	var cargo []string
	if c.CargoPct > 0 {
		cargo = append(cargo, "+"+formatPlainPct(c.CargoPct))
	}
	if c.CargoKZTPerUnit > 0 {
		cargo = append(cargo, formatDecimal(c.CargoKZTPerUnit, -1)+nbsp+tenge+"/шт.")
	}
	if len(cargo) > 0 {
		parts = append(parts, "карго "+strings.Join(cargo, " и "))
	}
	return strings.Join(parts, ", ")
}

// tableCaption is the caption under the table: rates, expenses and a note
// when profitability could not be computed.
func (r Report) tableCaption() string {
	var parts []string
	if s := r.ratesCaption(); s != "" {
		parts = append(parts, s)
	}
	if s := r.costsCaption(); s != "" {
		parts = append(parts, "Расходы: "+s)
	}
	if !r.Result.KaspiPriceKnown() {
		parts = append(parts, "Цена Kaspi неизвестна, рентабельность не считается")
	}
	return strings.Join(parts, ". ")
}

// noPricesNote explains a table whose offers all lack a price.
const noPricesNote = "У найденных предложений на 1688 не указана цена, рентабельность не рассчитана."

// noOffersNote replaces the table when Apify found nothing.
const noOffersNote = "На 1688 ничего не найдено."

var sizeSuffixRe = regexp.MustCompile(`_\d+x\d+(?:q\d+)?(?:\.(?:jpe?g|png|webp))?$`)

// thumbnailURL returns a small JPEG variant of an alicdn picture. Other hosts,
// URLs with a query and URLs that already carry a size suffix stay unchanged.
func thumbnailURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.RawQuery != "" || !strings.HasSuffix(strings.ToLower(u.Hostname()), "alicdn.com") {
		return raw
	}
	if sizeSuffixRe.MatchString(u.Path) {
		return raw
	}
	return raw + thumbSuffix
}

// isHTTPURL reports whether s is an absolute http(s) URL fit for a link.
func isHTTPURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}
