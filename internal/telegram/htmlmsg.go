package telegram

import (
	"fmt"
	"html"
	"slices"
	"strings"
	"unicode/utf8"
)

// htmlChunkRunes is how much text one fallback message may hold. Telegram's
// limit is 4096 characters of parsed text; the raw HTML is measured instead,
// which is slightly conservative.
const htmlChunkRunes = 3900

// RenderHTML renders the report as plain HTML messages (parse_mode=HTML) for
// when sendRichMessage cannot be used. The first message has the title,
// the Kaspi / offer №1 summary and the rate caption; then a monospace <pre>
// table (without titles: they do not fit a line) and the list of links.
// Long tables are split into several messages, each below the Telegram limit.
func RenderHTML(r Report) []string {
	res := r.Result
	rows := r.rows()

	var top []string
	top = append(top, "<b>"+htmlLink(r.kaspiTitle(), r.ProductURL)+"</b>")
	top = append(top, html.EscapeString(r.kaspiCaption()))
	if res.NoOffers() {
		top = append(top, html.EscapeString(noOffersNote))
		return []string{strings.Join(top, "\n")}
	}
	if c := r.offerCaption(); c != "" {
		top = append(top, html.EscapeString(c))
	}
	if c := r.tableCaption(); c != "" {
		top = append(top, html.EscapeString(c))
	}
	if res.NoPrices() {
		top = append(top, html.EscapeString(noPricesNote))
	}
	out := []string{strings.Join(top, "\n")}

	// Monospace table: every column but the title.
	header := r.header()
	short := []string{"№", "", "Цена ₸", "Партия", "Рент.", "Чистая"}
	var cols []int // indexes of columns kept in the table
	for i := range header {
		if i != 1 {
			cols = append(cols, i)
		}
	}
	headCells := make([]string, len(header))
	for i := range header {
		headCells[i] = short[i]
	}
	all := make([][]string, 0, len(rows)+1)
	all = append(all, headCells)
	for _, d := range rows {
		all = append(all, r.cells(d))
	}
	widths := make([]int, len(header))
	for _, cells := range all {
		for _, c := range cols {
			widths[c] = max(widths[c], utf8.RuneCountInString(cells[c]))
		}
	}
	padded := func(cells []string) string {
		parts := make([]string, len(cols))
		for j, c := range cols {
			gap := strings.Repeat(" ", widths[c]-utf8.RuneCountInString(cells[c]))
			if j == 0 {
				parts[j] = cells[c] + gap // № is left-aligned
			} else {
				parts[j] = gap + cells[c] // numbers are right-aligned
			}
		}
		return strings.Join(parts, "  ")
	}
	tableHead := []string{html.EscapeString(padded(all[0]))}
	tableLines := make([]string, 0, len(rows))
	for _, cells := range all[1:] {
		tableLines = append(tableLines, html.EscapeString(padded(cells)))
	}
	out = append(out, packLines(tableHead, tableLines, func(body string) string {
		return "<pre>" + body + "</pre>"
	})...)

	// Links, numbered like the table rows.
	linkLines := make([]string, 0, len(rows))
	for _, d := range rows {
		linkLines = append(linkLines, fmt.Sprintf("%s. %s", html.EscapeString(d.Num), htmlLink(d.Title, d.URL)))
	}
	out = append(out, packLines([]string{"<b>Ссылки</b>"}, linkLines, func(body string) string { return body })...)
	return out
}

// htmlLink renders an escaped <a> tag; without a usable URL, escaped text.
func htmlLink(text, href string) string {
	if !isHTTPURL(href) {
		return html.EscapeString(text)
	}
	return `<a href="` + html.EscapeString(href) + `">` + html.EscapeString(text) + `</a>`
}

// packLines groups lines into messages shorter than htmlChunkRunes. Every
// message starts with the head lines and is passed through wrap.
func packLines(head, lines []string, wrap func(string) string) []string {
	var chunks []string
	cur := slices.Clone(head)
	flush := func() {
		if len(cur) > len(head) {
			chunks = append(chunks, wrap(strings.Join(cur, "\n")))
		}
		cur = slices.Clone(head)
	}
	for _, l := range lines {
		next := append(slices.Clone(cur), l)
		if len(cur) > len(head) && utf8.RuneCountInString(wrap(strings.Join(next, "\n"))) > htmlChunkRunes {
			flush()
			next = append(slices.Clone(cur), l)
		}
		cur = next
	}
	flush()
	return chunks
}
