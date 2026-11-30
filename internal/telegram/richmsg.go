package telegram

import (
	"github.com/go-telegram/bot/models"
)

// headingSize is the size of the product heading block: 1 (largest) to 6
// (smallest), like <h1>..<h6>. Size 2 looked too large in the client.
const headingSize = 4

// BuildRichMessage lays the report out as Telegram rich message blocks:
//
//  1. heading: the Kaspi title as a link to the product page;
//  2. photos: Kaspi picture and the picture of offer №1 on 1688 (a collage of
//     two photos, a single photo when one is missing; none when !withPhotos);
//  3. table: Kaspi row, then one row per 1688 offer. Without offers, a
//     paragraph instead; when no offer has a price, a note after the table.
func BuildRichMessage(r Report, withPhotos bool) models.InputRichMessage {
	blocks := []models.InputRichBlock{headingBlock(r)}
	if withPhotos {
		if b, ok := photosBlock(r); ok {
			blocks = append(blocks, b)
		}
	}

	res := r.Result
	if res.NoOffers() {
		blocks = append(blocks, paragraphBlock(noOffersNote))
		return models.InputRichMessage{Blocks: blocks}
	}

	blocks = append(blocks, tableBlock(r))
	if res.NoPrices() {
		blocks = append(blocks, paragraphBlock(noPricesNote))
	}
	return models.InputRichMessage{Blocks: blocks}
}

// HasPhotos reports whether the rich message carries photo blocks, i.e.
// whether a retry without photos differs from the first attempt.
func HasPhotos(r Report) bool {
	_, ok := photosBlock(r)
	return ok
}

func plain(s string) models.RichText { return models.RichText{PlainText: s} }

// link makes a RichText link; without a usable URL it is plain text.
func link(text, href string) models.RichText {
	if !isHTTPURL(href) {
		return plain(text)
	}
	return models.RichText{
		Type:        models.RichTextTypeURL,
		RichTextURL: &models.RichTextURL{Text: plain(text), URL: href},
	}
}

func headingBlock(r Report) models.InputRichBlock {
	return models.InputRichBlock{
		Type: models.RichBlockTypeSectionHeading,
		InputRichBlockSectionHeading: &models.InputRichBlockSectionHeading{
			Text: link(r.kaspiTitle(), r.ProductURL),
			Size: headingSize,
		},
	}
}

func paragraphBlock(s string) models.InputRichBlock {
	return models.InputRichBlock{
		Type:                    models.RichBlockTypeParagraph,
		InputRichBlockParagraph: &models.InputRichBlockParagraph{Text: plain(s)},
	}
}

func photoBlock(src, caption string) models.InputRichBlock {
	return models.InputRichBlock{
		Type: models.RichBlockTypePhoto,
		InputRichBlockPhoto: &models.InputRichBlockPhoto{
			Photo:   models.InputMediaPhoto{Media: src},
			Caption: &models.RichBlockCaption{Text: plain(caption)},
		},
	}
}

// photosBlock builds the Kaspi + offer №1 collage, or a single photo when only
// one picture is available.
func photosBlock(r Report) (models.InputRichBlock, bool) {
	var photos []models.InputRichBlock
	if isHTTPURL(r.KaspiImageURL) {
		photos = append(photos, photoBlock(r.KaspiImageURL, r.kaspiCaption()))
	}
	if img, ok := r.Result.MessageImage(); ok && isHTTPURL(img) {
		photos = append(photos, photoBlock(thumbnailURL(img), r.offerCaption()))
	}
	switch len(photos) {
	case 0:
		return models.InputRichBlock{}, false
	case 1:
		return photos[0], true
	default:
		return models.InputRichBlock{
			Type:                  models.RichBlockTypeCollage,
			InputRichBlockCollage: &models.InputRichBlockCollage{Blocks: photos},
		}, true
	}
}

func tableBlock(r Report) models.InputRichBlock {
	header := r.header()
	aligns := columnAligns(len(header))

	rows := r.rows()
	cells := make([][]models.RichBlockTableCell, 0, 1+len(rows))
	head := make([]models.RichBlockTableCell, len(header))
	for i, h := range header {
		t := plain(h)
		head[i] = models.RichBlockTableCell{Text: &t, IsHeader: true, Align: "center", Valign: "middle"}
	}
	cells = append(cells, head)

	for _, d := range rows {
		texts := r.cells(d)
		row := make([]models.RichBlockTableCell, len(texts))
		for i, s := range texts {
			t := plain(s)
			if i == 1 { // "Товар" column holds the link
				t = link(s, d.URL)
			}
			row[i] = models.RichBlockTableCell{Text: &t, Align: aligns[i], Valign: "middle"}
		}
		cells = append(cells, row)
	}

	tbl := &models.InputRichBlockTable{
		Cells:      cells,
		IsBordered: true,
		IsStriped:  true,
		IsCompact:  true,
	}
	if c := r.tableCaption(); c != "" {
		ct := plain(c)
		tbl.Caption = &ct
	}
	return models.InputRichBlock{Type: models.RichBlockTypeTable, InputRichBlockTable: tbl}
}

// columnAligns: number and product are centered/left, the figures right-aligned.
func columnAligns(n int) []string {
	a := []string{"center", "left", "right", "right", "right", "right"}
	return a[:min(n, len(a))]
}
