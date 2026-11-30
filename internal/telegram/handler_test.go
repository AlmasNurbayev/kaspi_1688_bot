package telegram

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/apify"
	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/config"
	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/kaspi"
)

func mustContain(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(text, p) {
			t.Errorf("text lacks %q:\n%s", p, text)
		}
	}
}

func TestAccessDenied(t *testing.T) {
	e := newEnv(t)
	for _, text := range []string{kaspiLink, "/start", "/help", "/settings", "/set commission 5", "привет"} {
		e.say(strangerUser, text)
	}
	msgs := e.sender.ofKind("message")
	if len(msgs) != 6 {
		t.Fatalf("got %d replies, want one denial per message", len(msgs))
	}
	for _, m := range msgs {
		mustContain(t, m.Text, "Нет доступа", "2002", "администратору")
	}
	if e.kaspi.calls != 0 || e.search.callCount() != 0 {
		t.Error("a stranger triggered a search")
	}
	if got := e.store.Costs().KaspiCommissionPct; got != 0 {
		t.Errorf("a stranger changed settings: commission = %v", got)
	}
}

func TestMyIDWorksForEveryone(t *testing.T) {
	e := newEnv(t)
	e.say(strangerUser, "/myid")
	e.say(allowedUser, "/myid@some_bot")
	msgs := e.sender.ofKind("message")
	if len(msgs) != 2 {
		t.Fatalf("got %d replies", len(msgs))
	}
	mustContain(t, msgs[0].Text, "Ваш Telegram ID: 2002")
	mustContain(t, msgs[1].Text, "Ваш Telegram ID: 1001")
}

func TestAccessIsReadOnEveryUpdate(t *testing.T) {
	e := newEnv(t)
	e.say(strangerUser, "/start")
	mustContain(t, e.sender.lastText(t), "Нет доступа")

	// The settings change at runtime: the stranger is now on the list.
	s := e.store.Settings()
	s.AllowedUserIDs = append(s.AllowedUserIDs, strangerUser)
	e.store = config.NewSettingsStore(s, "")
	e.h.settings = e.store
	e.say(strangerUser, "/start")
	mustContain(t, e.sender.lastText(t), "Привет")
}

func TestStartHelpSettings(t *testing.T) {
	e := newEnv(t)
	e.say(allowedUser, "/start")
	mustContain(t, e.sender.lastText(t), "Привет", "ссылку на товар Kaspi")

	e.say(allowedUser, "/help")
	help := e.sender.lastText(t)
	mustContain(t, help, "Астана (710000000)", "Предложений с 1688 в ответе: 10", "/set commission", "Пример: /set commission 12,5")

	e.say(allowedUser, "/settings")
	settings := e.sender.lastText(t)
	for _, p := range config.CostParams {
		mustContain(t, settings, p.Title)
	}
	mustContain(t, settings, "Комиссия банка на покупку валюты, %: 0,5")
}

func TestSetSuccess(t *testing.T) {
	e := newEnv(t)
	e.say(allowedUser, "/set commission 12,5")
	mustContain(t, e.sender.lastText(t), "Комиссия Kaspi", "0 → 12,5")
	if got := e.store.Costs().KaspiCommissionPct; got != 12.5 {
		t.Errorf("commission = %v", got)
	}
	// Persisted to the (temporary) settings file.
	saved, _, err := config.ReadSettings(e.settings)
	if err != nil {
		t.Fatal(err)
	}
	if saved.KaspiCommissionPct != 12.5 {
		t.Errorf("saved commission = %v", saved.KaspiCommissionPct)
	}

	// Aliases, JSON keys and case.
	e.say(allowedUser, "/set CARGO_UNIT 300")
	e.say(allowedUser, "/set cargo_pct 20")
	e.say(allowedUser, "/set@my_bot fx 0.7")
	c := e.store.Costs()
	if c.CargoKZTPerUnit != 300 || c.CargoPct != 20 || c.FXMarkupPct != 0.7 {
		t.Errorf("costs = %+v", c)
	}
	mustContain(t, e.sender.lastText(t), "0,5 → 0,7")
}

func TestSetErrors(t *testing.T) {
	tests := []struct {
		name string
		text string
		want []string
	}{
		{"no args", "/set", []string{"/set <параметр> <значение>", "commission", "cargo_unit", "fx"}},
		{"one arg", "/set commission", []string{"/set <параметр> <значение>"}},
		{"too many args", "/set commission 1 2", []string{"/set <параметр> <значение>"}},
		{"unknown param", "/set nope 5", []string{"Неизвестный параметр «nope»", "commission", "cargo"}},
		{"not a number", "/set commission abc", []string{"не принято", "от 0 меньше 100"}},
		{"out of range", "/set commission 150", []string{"не принято"}},
		{"negative", "/set cargo -1", []string{"не принято", "от 0 до 1" + nbsp + "000"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t)
			e.say(allowedUser, tt.text)
			mustContain(t, e.sender.lastText(t), tt.want...)
			if c := e.store.Costs(); c.HasExpenses() {
				t.Errorf("costs changed on an invalid command: %+v", c)
			}
		})
	}
}

func TestSetSaveFailure(t *testing.T) {
	e := newEnv(t)
	// Make the settings path unwritable: a directory in place of the file.
	if err := removeAndMkdir(e.settings); err != nil {
		t.Fatal(err)
	}
	e.say(allowedUser, "/set commission 5")
	mustContain(t, e.sender.lastText(t), "Не удалось сохранить")
	if got := e.store.Costs().KaspiCommissionPct; got != 0 {
		t.Errorf("value changed although saving failed: %v", got)
	}
}

func TestUnknownCommandAndNoLink(t *testing.T) {
	e := newEnv(t)
	e.say(allowedUser, "/nope")
	mustContain(t, e.sender.lastText(t), "Неизвестная команда")
	e.say(allowedUser, "привет, как дела")
	mustContain(t, e.sender.lastText(t), "Пришлите ссылку на товар Kaspi")
	e.say(allowedUser, "https://example.com/shop/p/foo-123456/")
	mustContain(t, e.sender.lastText(t), "Пришлите ссылку на товар Kaspi")
	e.say(allowedUser, "https://kaspi.kz/shop/c/smartphones/")
	mustContain(t, e.sender.lastText(t), "Это не ссылка на товар Kaspi")
	if e.search.callCount() != 0 || e.kaspi.calls != 0 {
		t.Error("nothing should have been searched")
	}
}

func TestSearchShortAppLink(t *testing.T) {
	e := newEnv(t)
	const short = "https://l.kaspi.kz/shop/Fo8hHtMwWVXY8aj?sessionId=abc"
	e.kaspi.shortLinks = map[string]string{short: "https://kaspi.kz/shop/p/x-109552186/?c=750000000&ref=shared_link"}
	e.say(allowedUser, "Посмотри "+short)

	calls := e.sender.all()
	if len(calls) < 2 || calls[1].Rich == nil {
		t.Fatalf("expected a rich result, got %+v", calls)
	}
	h := calls[1].Rich.Blocks[0].InputRichBlockSectionHeading
	if h.Text.RichTextURL == nil || h.Text.RichTextURL.URL != "https://kaspi.kz/shop/p/-109552186/?c=750000000" {
		t.Errorf("heading link: %+v", h.Text)
	}
}

func TestSearchShortLinkResolveFailure(t *testing.T) {
	e := newEnv(t)
	e.kaspi.resolveErr = errors.New("connection reset")
	e.say(allowedUser, "https://l.kaspi.kz/shop/Fo8hHtMwWVXY8aj")
	mustContain(t, e.sender.lastText(t), "Не удалось открыть короткую ссылку Kaspi")
	if e.search.callCount() != 0 {
		t.Error("Apify must not be called")
	}
}

func TestSearchHappyPath(t *testing.T) {
	e := newEnv(t)
	e.say(allowedUser, "Смотри что нашёл: "+kaspiLink+" — посчитай")

	calls := e.sender.all()
	kinds := make([]string, len(calls))
	for i, c := range calls {
		kinds[i] = c.Kind
	}
	if strings.Join(kinds, ",") != "message,rich,delete" {
		t.Fatalf("calls = %v, want status, rich result, status deleted", kinds)
	}
	mustContain(t, calls[0].Text, "Ищу на 1688")
	if calls[2].MessageID != calls[0].MessageID {
		t.Errorf("deleted message %d, status was %d", calls[2].MessageID, calls[0].MessageID)
	}
	if calls[1].ChatID != testChat {
		t.Errorf("result sent to chat %d", calls[1].ChatID)
	}
	wantTypes(t, *calls[1].Rich, "heading", "collage", "table")

	// The Apify call got the Kaspi original image and the configured number of items.
	if e.search.lastURL != "https://resources.cdn-kaspi.kz/img/m/p/original.jpg" || e.search.lastMax != 10 {
		t.Errorf("search called with %q, %d", e.search.lastURL, e.search.lastMax)
	}
	// Link built from the parsed SKU and city.
	h := calls[1].Rich.Blocks[0].InputRichBlockSectionHeading
	if h.Text.RichTextURL == nil || h.Text.RichTextURL.URL != "https://kaspi.kz/shop/p/-182357521/?c=710000000" {
		t.Errorf("heading link: %+v", h.Text)
	}
	// Typing indicator was shown.
	if n := countKind(e.sender, "action"); n < 1 {
		t.Errorf("chat actions = %d", n)
	}
}

func countKind(f *fakeSender, kind string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c.Kind == kind {
			n++
		}
	}
	return n
}

func TestSearchUsesCostsAtRequestTime(t *testing.T) {
	e := newEnv(t)
	e.say(allowedUser, "/set commission 10")
	e.say(allowedUser, kaspiLink)
	rich := e.sender.ofKind("rich")
	if len(rich) != 1 {
		t.Fatalf("rich messages = %d", len(rich))
	}
	header := rowTexts(tableOf(t, *rich[0].Rich).Cells[0])
	if len(header) != 6 {
		t.Errorf("net column missing after /set commission: %v", header)
	}
}

func TestSearchProductNotFound(t *testing.T) {
	e := newEnv(t, func(e *env, _ *Deps) {
		e.kaspi.productErr = fmt.Errorf("kaspi product page: %w", kaspi.ErrProductNotFound)
	})
	e.say(allowedUser, kaspiLink)
	mustContain(t, e.sender.lastText(t), "Товар не найден на Kaspi")
	if e.search.callCount() != 0 {
		t.Error("Apify must not be called when the product does not exist")
	}
	// The status message was edited into the error, not left hanging.
	if len(e.sender.ofKind("edit")) != 1 || len(e.sender.ofKind("rich")) != 0 {
		t.Errorf("calls: %+v", e.sender.all())
	}
}

func TestSearchKaspiNetworkError(t *testing.T) {
	e := newEnv(t, func(e *env, _ *Deps) {
		e.kaspi.priceErr = errors.New("kaspi offers: connection reset")
	})
	e.say(allowedUser, kaspiLink)
	mustContain(t, e.sender.lastText(t), "Не удалось получить данные с Kaspi")
	if e.search.callCount() != 0 {
		t.Error("Apify must not be called after a Kaspi failure")
	}
}

func TestSearchRatesErrorDoesNotSpendApify(t *testing.T) {
	e := newEnv(t, func(e *env, _ *Deps) { e.rates.err = errors.New("nbk down") })
	e.say(allowedUser, kaspiLink)
	mustContain(t, e.sender.lastText(t), "Не удалось получить курс валют")
	if e.search.callCount() != 0 {
		t.Error("rates are needed before the paid call")
	}
}

func TestSearchNoOffersInCity(t *testing.T) {
	e := newEnv(t, func(e *env, _ *Deps) { e.kaspi.priceErr = fmt.Errorf("x: %w", kaspi.ErrNoOffers) })
	e.say(allowedUser, kaspiLink)
	rich := e.sender.ofKind("rich")
	if len(rich) != 1 {
		t.Fatalf("calls: %+v", e.sender.all())
	}
	tbl := tableOf(t, *rich[0].Rich)
	if got := rowTexts(tbl.Cells[1])[2]; got != "нет в наличии" {
		t.Errorf("kaspi price cell = %q", got)
	}
	if got := rowTexts(tbl.Cells[2])[4]; got != dash {
		t.Errorf("profitability = %q, want a dash", got)
	}
	if e.search.callCount() != 1 {
		t.Error("the 1688 search should still run without a Kaspi price")
	}
}

func TestSearchProductWithoutImages(t *testing.T) {
	e := newEnv(t, func(e *env, _ *Deps) { e.kaspi.product.Images = nil })
	e.say(allowedUser, kaspiLink)
	mustContain(t, e.sender.lastText(t), "У товара нет картинки для поиска")
	if e.search.callCount() != 0 {
		t.Error("Apify must not be called without an image")
	}
}

func TestSearchNothingFoundOn1688(t *testing.T) {
	e := newEnv(t, func(e *env, _ *Deps) { e.search.items = nil })
	e.say(allowedUser, kaspiLink)
	rich := e.sender.ofKind("rich")
	if len(rich) != 1 {
		t.Fatalf("calls: %+v", e.sender.all())
	}
	wantTypes(t, *rich[0].Rich, "heading", "photo", "paragraph")
}

func TestApifyErrorMapping(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want []string
	}{
		{"402 balance", &apify.HTTPStatusError{StatusCode: 402, Type: "not-enough-usage-to-run-paid-actor"}, []string{"Apify", "средства", "администратору"}},
		{"401 token", &apify.HTTPStatusError{StatusCode: 401, Type: "token-not-provided"}, []string{"аккаунтом Apify", "администратору"}},
		{"408 run-sync timeout", &apify.HTTPStatusError{StatusCode: 408}, []string{"Apify не успел ответить"}},
		{"429", &apify.HTTPStatusError{StatusCode: 429}, []string{"Apify временно ограничил"}},
		{"503", &apify.HTTPStatusError{StatusCode: 503}, []string{"Apify временно недоступен"}},
		{"deadline", context.DeadlineExceeded, []string{"Apify не успел ответить"}},
		{"other", errors.New("boom"), []string{"Не удалось выполнить поиск на 1688"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t, func(e *env, _ *Deps) {
				e.search.err = fmt.Errorf("apify search: %w", tt.err)
				e.search.items = nil
			})
			e.say(allowedUser, kaspiLink)
			text := e.sender.lastText(t)
			mustContain(t, text, tt.want...)
			if strings.Contains(text, "token-not-provided") || strings.Contains(text, "boom") {
				t.Errorf("internal error text leaked to the user: %q", text)
			}
			if len(e.sender.ofKind("rich")) != 0 {
				t.Error("no result expected")
			}
		})
	}
}

func TestSearchTimeout(t *testing.T) {
	e := newEnv(t, func(e *env, d *Deps) {
		e.search.release = make(chan struct{}) // never released
		d.SearchTimeout = 30 * time.Millisecond
	})
	e.say(allowedUser, kaspiLink)
	mustContain(t, e.sender.lastText(t), "Apify не успел ответить")
}

func TestShutdownCancelsSearch(t *testing.T) {
	e := newEnv(t, func(e *env, _ *Deps) {
		e.search.release = make(chan struct{})
		e.search.started = make(chan struct{}, 1)
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.h.HandleMessage(ctx, textMsg(allowedUser, kaspiLink))
	}()
	<-e.search.started
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("search did not stop after the context was cancelled")
	}
	mustContain(t, e.sender.lastText(t), "перезапускается")
}

func TestOneSearchPerUser(t *testing.T) {
	e := newEnv(t, func(e *env, _ *Deps) {
		e.search.release = make(chan struct{})
		e.search.started = make(chan struct{}, 4)
	})
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.say(allowedUser, kaspiLink)
	}()
	<-e.search.started

	// Second request from the same user while the first one runs.
	e.say(allowedUser, kaspiLink)
	mustContain(t, e.sender.lastText(t), "Поиск уже идёт")
	if e.search.callCount() != 1 {
		t.Errorf("search calls = %d, the second request must not start a search", e.search.callCount())
	}

	close(e.search.release)
	<-done
	if len(e.sender.ofKind("rich")) != 1 {
		t.Errorf("rich results = %d, want 1", len(e.sender.ofKind("rich")))
	}

	// After the first finished, the user can search again.
	e.search.release = nil
	e.say(allowedUser, kaspiLink)
	if len(e.sender.ofKind("rich")) != 2 {
		t.Errorf("rich results = %d, want 2", len(e.sender.ofKind("rich")))
	}
}

func TestGlobalSearchLimit(t *testing.T) {
	users := []int64{11, 12, 13}
	e := newEnv(t, func(e *env, d *Deps) {
		s := config.DefaultSettings()
		s.AllowedUserIDs = users
		e.store = config.NewSettingsStore(s, "")
		d.Settings = e.store
		d.MaxSearches = 2
		e.search.release = make(chan struct{})
		e.search.started = make(chan struct{}, 4)
	})

	var wg sync.WaitGroup
	for _, u := range users[:2] {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e.say(u, kaspiLink)
		}()
	}
	<-e.search.started
	<-e.search.started

	e.say(users[2], kaspiLink)
	mustContain(t, e.sender.lastText(t), "Сейчас выполняются другие поиски")

	close(e.search.release)
	wg.Wait()
	if e.search.maxAtOnc != 2 || e.search.callCount() != 2 {
		t.Errorf("max concurrent = %d, calls = %d", e.search.maxAtOnc, e.search.callCount())
	}
	// The slot is free again.
	e.search.release = nil
	e.say(users[2], kaspiLink)
	if len(e.sender.ofKind("rich")) != 3 {
		t.Errorf("rich results = %d, want 3", len(e.sender.ofKind("rich")))
	}
}

var errMediaRejected = fmt.Errorf("%w, Bad Request: failed to get HTTP URL content", bot.ErrorBadRequest)

func TestDeliveryRetriesWithoutPhotos(t *testing.T) {
	e := newEnv(t, func(e *env, _ *Deps) {
		e.sender.richErr = func(n int) error {
			if n == 1 {
				return errMediaRejected
			}
			return nil
		}
	})
	e.say(allowedUser, kaspiLink)

	rich := e.sender.ofKind("rich")
	if len(rich) != 2 {
		t.Fatalf("rich attempts = %d, want 2", len(rich))
	}
	wantTypes(t, *rich[0].Rich, "heading", "collage", "table")
	wantTypes(t, *rich[1].Rich, "heading", "table")
	// No HTML fallback; the status message was deleted.
	for _, m := range e.sender.ofKind("message") {
		if m.ParseMode == models.ParseModeHTML {
			t.Error("HTML fallback used although the retry succeeded")
		}
	}
	if len(e.sender.ofKind("delete")) != 1 {
		t.Error("status message not deleted")
	}
}

func TestDeliveryFallsBackToHTML(t *testing.T) {
	e := newEnv(t, func(e *env, _ *Deps) {
		e.sender.richErr = func(int) error { return errMediaRejected }
	})
	e.say(allowedUser, kaspiLink)

	if got := len(e.sender.ofKind("rich")); got != 2 {
		t.Errorf("rich attempts = %d, want 2 (with and without photos)", got)
	}
	var html []sentCall
	for _, m := range e.sender.ofKind("message") {
		if m.ParseMode == models.ParseModeHTML {
			html = append(html, m)
		}
	}
	if len(html) < 3 {
		t.Fatalf("HTML messages = %d, want summary, table and links", len(html))
	}
	mustContain(t, html[0].Text, `<a href="https://kaspi.kz/shop/p/-182357521/?c=710000000">`)
	mustContain(t, html[1].Text, "<pre>")
	if len(e.sender.ofKind("delete")) != 1 {
		t.Error("status message not deleted after the fallback")
	}
}

func TestDeliveryNonMediaErrorSkipsRetry(t *testing.T) {
	e := newEnv(t, func(e *env, _ *Deps) {
		e.sender.richErr = func(int) error {
			return fmt.Errorf("%w, Bad Request: can't parse rich message blocks", bot.ErrorBadRequest)
		}
	})
	e.say(allowedUser, kaspiLink)
	if got := len(e.sender.ofKind("rich")); got != 1 {
		t.Errorf("rich attempts = %d, want 1: a retry without photos would not help", got)
	}
	found := false
	for _, m := range e.sender.ofKind("message") {
		found = found || m.ParseMode == models.ParseModeHTML
	}
	if !found {
		t.Error("HTML fallback expected")
	}
}

func TestDeliveryAllPathsFail(t *testing.T) {
	e := newEnv(t, func(e *env, _ *Deps) {
		e.sender.richErr = func(int) error { return errMediaRejected }
		e.sender.messageErr = func(_ int, p *bot.SendMessageParams) error {
			if p.ParseMode == models.ParseModeHTML {
				return errors.New("telegram is down")
			}
			return nil
		}
	})
	e.say(allowedUser, kaspiLink)
	mustContain(t, e.sender.lastText(t), "Не удалось отправить результат")
}

func TestIsMediaError(t *testing.T) {
	tests := []struct {
		err  error
		want bool
	}{
		{errMediaRejected, true},
		{fmt.Errorf("%w, Bad Request: wrong file identifier/HTTP URL specified", bot.ErrorBadRequest), true},
		{fmt.Errorf("%w, Bad Request: IMAGE_PROCESS_FAILED", bot.ErrorBadRequest), true},
		{fmt.Errorf("%w, Bad Request: wrong type of the web page content", bot.ErrorBadRequest), true},
		{fmt.Errorf("%w, Bad Request: can't parse blocks", bot.ErrorBadRequest), false},
		{errors.New("failed to get HTTP URL content"), false}, // not a 400
		{fmt.Errorf("%w, rate limit", bot.ErrorForbidden), false},
		{nil, false},
	}
	for _, tt := range tests {
		if got := IsMediaError(tt.err); got != tt.want {
			t.Errorf("IsMediaError(%v) = %v, want %v", tt.err, got, tt.want)
		}
	}
}

func TestHandleUpdateIgnoresNonMessages(t *testing.T) {
	e := newEnv(t)
	e.h.HandleUpdate(context.Background(), nil)
	e.h.HandleUpdate(context.Background(), &models.Update{})
	e.h.HandleMessage(context.Background(), &models.Message{Text: "/start"}) // no sender
	if len(e.sender.all()) != 0 {
		t.Errorf("unexpected calls: %+v", e.sender.all())
	}
	e.h.HandleUpdate(context.Background(), &models.Update{Message: textMsg(allowedUser, "/myid")})
	if len(e.sender.all()) != 1 {
		t.Errorf("calls: %+v", e.sender.all())
	}
}

func TestParseCommand(t *testing.T) {
	tests := []struct {
		in        string
		cmd, args string
		ok        bool
	}{
		{"/set commission 12,5", "set", "commission 12,5", true},
		{"/SET@MyBot  fx   0.7 ", "set", "fx   0.7", true},
		{"/start", "start", "", true},
		{"/help\nextra", "help", "extra", true},
		{"https://kaspi.kz/", "", "", false},
		{"hello /set", "", "", false},
	}
	for _, tt := range tests {
		cmd, args, ok := parseCommand(strings.TrimSpace(tt.in))
		if cmd != tt.cmd || args != tt.args || ok != tt.ok {
			t.Errorf("parseCommand(%q) = (%q, %q, %v), want (%q, %q, %v)", tt.in, cmd, args, ok, tt.cmd, tt.args, tt.ok)
		}
	}
}

func TestCommandList(t *testing.T) {
	want := map[string]bool{"start": true, "help": true, "myid": true, "settings": true, "set": true}
	for _, c := range Commands {
		if !want[c.Command] || c.Description == "" || len([]rune(c.Description)) > 256 {
			t.Errorf("bad command %+v", c)
		}
		delete(want, c.Command)
	}
	if len(want) != 0 {
		t.Errorf("commands missing: %v", want)
	}
}
