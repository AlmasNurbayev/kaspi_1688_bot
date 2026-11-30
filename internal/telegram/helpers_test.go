package telegram

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/apify"
	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/compare"
	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/config"
	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/fx"
	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/kaspi"
)

const (
	allowedUser  int64 = 1001
	strangerUser int64 = 2002
	testChat     int64 = 5005

	kaspiLink = "https://kaspi.kz/shop/p/lotok-dlja-bumag-chernyi-hoz-empire-or-05-bl-182357521/?c=710000000&sr=6"
)

var testRates = fx.Rates{
	USD:    458.13,
	CNY:    68.85,
	Date:   time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC),
	Source: fx.SourceNBK,
}

func loadItems(t *testing.T, name string) []apify.Item {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	var items []apify.Item
	if err := json.Unmarshal(b, &items); err != nil {
		t.Fatal(err)
	}
	return items
}

func testProduct() kaspi.Product {
	return kaspi.Product{
		SKU:   "182357521",
		Title: "Лоток для бумаг черный Хоз Empire OR-05-BL",
		Images: []kaspi.Image{{
			Small:    "https://resources.cdn-kaspi.kz/img/m/p/small.jpg",
			Medium:   "https://resources.cdn-kaspi.kz/img/m/p/medium.jpg",
			Large:    "https://resources.cdn-kaspi.kz/img/m/p/large.jpg",
			Original: "https://resources.cdn-kaspi.kz/img/m/p/original.jpg",
		}},
	}
}

func testReport(t *testing.T, kaspiMin float64, costs compare.Costs) Report {
	t.Helper()
	items := loadItems(t, "apify_search_sample.json")
	return Report{
		Title:         "Лоток для бумаг черный",
		ProductURL:    "https://kaspi.kz/shop/p/-182357521/?c=710000000",
		KaspiImageURL: "https://resources.cdn-kaspi.kz/img/m/p/medium.jpg",
		KaspiSellers:  3,
		Result:        compare.Build(kaspiMin, items, testRates, costs),
	}
}

// ---- fake Telegram sender ----

type sentCall struct {
	Kind      string // message, rich, edit, delete, action
	ChatID    int64
	Text      string
	ParseMode models.ParseMode
	Rich      *models.InputRichMessage
	MessageID int
}

type fakeSender struct {
	mu     sync.Mutex
	calls  []sentCall
	nextID int

	// richErr / messageErr are consulted before each call (n counts calls of
	// that kind, from 1); nil means success.
	richErr    func(n int) error
	messageErr func(n int, p *bot.SendMessageParams) error
	editErr    error

	richCalls, messageCalls int
}

func (f *fakeSender) record(c sentCall) {
	f.calls = append(f.calls, c)
}

func (f *fakeSender) SendMessage(_ context.Context, p *bot.SendMessageParams) (*models.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.messageCalls++
	if f.messageErr != nil {
		if err := f.messageErr(f.messageCalls, p); err != nil {
			return nil, err
		}
	}
	f.nextID++
	f.record(sentCall{Kind: "message", ChatID: p.ChatID.(int64), Text: p.Text, ParseMode: p.ParseMode, MessageID: f.nextID})
	return &models.Message{ID: f.nextID}, nil
}

func (f *fakeSender) SendRichMessage(_ context.Context, p *bot.SendRichMessageParams) (*models.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.richCalls++
	rm := p.RichMessage
	f.record(sentCall{Kind: "rich", ChatID: p.ChatID.(int64), Rich: &rm})
	if f.richErr != nil {
		if err := f.richErr(f.richCalls); err != nil {
			return nil, err
		}
	}
	f.nextID++
	return &models.Message{ID: f.nextID}, nil
}

func (f *fakeSender) EditMessageText(_ context.Context, p *bot.EditMessageTextParams) (*models.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.editErr != nil {
		return nil, f.editErr
	}
	f.record(sentCall{Kind: "edit", ChatID: p.ChatID.(int64), Text: p.Text, MessageID: p.MessageID})
	return &models.Message{ID: p.MessageID}, nil
}

func (f *fakeSender) DeleteMessage(_ context.Context, p *bot.DeleteMessageParams) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record(sentCall{Kind: "delete", ChatID: p.ChatID.(int64), MessageID: p.MessageID})
	return true, nil
}

func (f *fakeSender) SendChatAction(_ context.Context, p *bot.SendChatActionParams) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record(sentCall{Kind: "action", ChatID: p.ChatID.(int64), Text: string(p.Action)})
	return true, nil
}

// all returns a copy of the recorded calls, without chat actions.
func (f *fakeSender) all() []sentCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []sentCall
	for _, c := range f.calls {
		if c.Kind != "action" {
			out = append(out, c)
		}
	}
	return out
}

func (f *fakeSender) ofKind(kind string) []sentCall {
	var out []sentCall
	for _, c := range f.all() {
		if c.Kind == kind {
			out = append(out, c)
		}
	}
	return out
}

// lastText returns the text of the last message or edit.
func (f *fakeSender) lastText(t *testing.T) string {
	t.Helper()
	var text string
	found := false
	for _, c := range f.all() {
		if c.Kind == "message" || c.Kind == "edit" {
			text, found = c.Text, true
		}
	}
	if !found {
		t.Fatal("no text message was sent")
	}
	return text
}

// ---- fake backends ----

type fakeKaspi struct {
	product    kaspi.Product
	productErr error
	price      kaspi.MinPrice
	priceErr   error
	// shortLinks maps a short app link to the full product link it redirects to.
	shortLinks map[string]string
	resolveErr error

	mu    sync.Mutex
	calls int
}

// ResolveLink parses full links like the real client and serves short links
// from shortLinks.
func (f *fakeKaspi) ResolveLink(_ context.Context, raw, defaultCity string) (kaspi.Link, error) {
	if f.resolveErr != nil {
		return kaspi.Link{}, f.resolveErr
	}
	if full, ok := f.shortLinks[raw]; ok {
		raw = full
	}
	return kaspi.ParseURL(raw, defaultCity)
}

func (f *fakeKaspi) GetProduct(context.Context, kaspi.Link) (kaspi.Product, error) {
	f.mu.Lock()
	f.calls++
	f.mu.Unlock()
	return f.product, f.productErr
}

func (f *fakeKaspi) GetMinPrice(context.Context, kaspi.Link) (kaspi.MinPrice, error) {
	return f.price, f.priceErr
}

type fakeSearch struct {
	items []apify.Item
	err   error

	started chan struct{} // receives one value per call, when set
	release chan struct{} // the call blocks until this is closed, when set

	mu       sync.Mutex
	calls    int
	lastURL  string
	lastMax  int
	maxAtOnc int
	running  int
}

func (f *fakeSearch) Search(ctx context.Context, imageURL string, maxItems int) ([]apify.Item, error) {
	f.mu.Lock()
	f.calls++
	f.lastURL, f.lastMax = imageURL, maxItems
	f.running++
	f.maxAtOnc = max(f.maxAtOnc, f.running)
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.running--
		f.mu.Unlock()
	}()

	if f.started != nil {
		f.started <- struct{}{}
	}
	if f.release != nil {
		select {
		case <-f.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return f.items, f.err
}

func (f *fakeSearch) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

type fakeRates struct {
	rates fx.Rates
	err   error
}

func (f *fakeRates) Rates(context.Context) (fx.Rates, error) { return f.rates, f.err }

// ---- environment ----

type env struct {
	h        *Handler
	sender   *fakeSender
	kaspi    *fakeKaspi
	search   *fakeSearch
	rates    *fakeRates
	store    *config.SettingsStore
	settings string // path of the temporary settings file
}

func newEnv(t *testing.T, mutate ...func(*env, *Deps)) *env {
	t.Helper()
	s := config.DefaultSettings()
	s.AllowedUserIDs = []int64{allowedUser}
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := config.WriteSettings(path, s); err != nil {
		t.Fatal(err)
	}

	e := &env{
		sender: &fakeSender{},
		kaspi: &fakeKaspi{
			product: testProduct(),
			price:   kaspi.MinPrice{Offer: kaspi.Offer{Price: 7999}, OffersCount: 3},
		},
		search:   &fakeSearch{items: loadItems(t, "apify_search_sample.json")},
		rates:    &fakeRates{rates: testRates},
		store:    config.NewSettingsStore(s, path),
		settings: path,
	}
	d := Deps{
		Sender:         e.sender,
		Kaspi:          e.kaspi,
		Search:         e.search,
		Rates:          e.rates,
		Settings:       e.store,
		TypingInterval: time.Hour,
	}
	for _, m := range mutate {
		m(e, &d)
	}
	e.h = NewHandler(d)
	return e
}

func textMsg(user int64, text string) *models.Message {
	return &models.Message{ID: 1, From: &models.User{ID: user}, Chat: models.Chat{ID: testChat}, Text: text}
}

func (e *env) say(user int64, text string) {
	e.h.HandleMessage(context.Background(), textMsg(user, text))
}

// plainTexts concatenates the plain text of a rich text value.
func plainText(rt models.RichText) string {
	switch {
	case rt.RichTextURL != nil:
		return plainText(rt.RichTextURL.Text)
	case len(rt.Array) > 0:
		var b strings.Builder
		for _, a := range rt.Array {
			b.WriteString(plainText(a))
		}
		return b.String()
	default:
		return rt.PlainText
	}
}

// removeAndMkdir replaces the file at path with a directory, so that writing
// the settings file fails.
func removeAndMkdir(path string) error {
	if err := os.Remove(path); err != nil {
		return err
	}
	return os.Mkdir(path, 0o750)
}
