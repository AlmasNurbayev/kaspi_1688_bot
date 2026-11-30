package telegram

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/compare"
	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/config"
	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/fx"
	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/kaspi"
)

const statusText = "🔎 Ищу на 1688… это может занять до нескольких минут"

// resolveTimeout bounds following a short app link (l.kaspi.kz).
const resolveTimeout = 15 * time.Second

// Delivery paths, logged as "delivery".
const (
	deliveryRich         = "rich"
	deliveryRichNoPhotos = "rich_no_photos"
	deliveryHTML         = "html"
)

// stepTimings are the durations of the search steps, for the log.
type stepTimings struct {
	kaspi, rates, apify time.Duration
}

// busyReason tells why a search could not start.
type busyReason int

const (
	notBusy busyReason = iota
	busyUser
	busyGlobal
)

// acquire reserves the user's single search slot and one global slot.
func (h *Handler) acquire(userID int64) (release func(), reason busyReason) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.active[userID]; ok {
		return nil, busyUser
	}
	select {
	case h.slots <- struct{}{}:
	default:
		return nil, busyGlobal
	}
	h.active[userID] = struct{}{}
	return func() {
		h.mu.Lock()
		delete(h.active, userID)
		h.mu.Unlock()
		<-h.slots
	}, notBusy
}

// handleLink runs a search for one Kaspi link and replies to the user.
func (h *Handler) handleLink(ctx context.Context, msg *models.Message, rawURL string) {
	userID, chatID := msg.From.ID, msg.Chat.ID
	st := h.settings.Settings()

	rctx, cancel := context.WithTimeout(ctx, resolveTimeout)
	link, err := h.kaspi.ResolveLink(rctx, rawURL, st.KaspiDefaultCity)
	cancel()
	switch {
	case errors.Is(err, kaspi.ErrNotProductLink):
		h.log.Info("not a kaspi product link", slog.Int64("user_id", userID), slog.Any("error", err))
		h.reply(ctx, chatID, "Это не ссылка на товар Kaspi. Пришлите ссылку на товар — из приложения («Поделиться») или вида https://kaspi.kz/shop/p/...-123456/")
		return
	case err != nil:
		h.log.Warn("kaspi short link resolution failed", slog.Int64("user_id", userID), slog.Any("error", err))
		h.reply(ctx, chatID, "Не удалось открыть короткую ссылку Kaspi. Попробуйте ещё раз или пришлите полную ссылку на товар.")
		return
	}

	release, reason := h.acquire(userID)
	switch reason {
	case busyUser:
		h.log.Info("search rejected: already running", slog.Int64("user_id", userID), slog.String("sku", link.SKU))
		h.reply(ctx, chatID, "Поиск уже идёт, подождите.")
		return
	case busyGlobal:
		h.log.Warn("search rejected: global limit", slog.Int64("user_id", userID), slog.String("sku", link.SKU))
		h.reply(ctx, chatID, "Сейчас выполняются другие поиски. Повторите запрос через пару минут.")
		return
	case notBusy:
	}
	defer release()

	log := h.log.With(slog.Int64("user_id", userID), slog.String("sku", link.SKU), slog.String("city", link.CityID))
	started := time.Now()

	statusID := 0
	if m := h.reply(ctx, chatID, statusText); m != nil {
		statusID = m.ID
	}
	stopTyping := h.startTyping(ctx, chatID)
	defer stopTyping()

	report, timings, err := h.compute(ctx, link, st)
	stopTyping()
	if err != nil {
		h.fail(ctx, chatID, statusID, err, log, started, timings)
		return
	}

	path, err := h.deliver(ctx, chatID, report, log)
	if err != nil {
		h.fail(ctx, chatID, statusID, err, log, started, timings)
		return
	}
	h.deleteStatus(ctx, chatID, statusID, log)
	log.Info("search finished",
		slog.String("delivery", path),
		slog.Int("items", len(report.Result.Rows)),
		slog.Bool("kaspi_in_stock", report.Result.KaspiPriceKnown()),
		slog.Duration("kaspi_duration", timings.kaspi),
		slog.Duration("rates_duration", timings.rates),
		slog.Duration("apify_duration", timings.apify),
		slog.Duration("duration", time.Since(started)))
}

// compute fetches Kaspi data and rates in parallel, searches 1688 and builds
// the report. Rates are fetched before the paid Apify call on purpose: if
// they are unavailable nothing has been spent yet.
func (h *Handler) compute(ctx context.Context, link kaspi.Link, st config.Settings) (Report, stepTimings, error) {
	ctx, cancel := context.WithTimeout(ctx, h.searchTimeout)
	defer cancel()

	var (
		tm                   stepTimings
		product              kaspi.Product
		minPrice             kaspi.MinPrice
		rates                fx.Rates
		errProduct, errPrice error
		errRates             error
		wg                   sync.WaitGroup
		productDur, priceDur time.Duration
	)
	wg.Add(3)
	go func() {
		defer wg.Done()
		t := time.Now()
		product, errProduct = h.kaspi.GetProduct(ctx, link)
		productDur = time.Since(t)
	}()
	go func() {
		defer wg.Done()
		t := time.Now()
		minPrice, errPrice = h.kaspi.GetMinPrice(ctx, link)
		priceDur = time.Since(t)
	}()
	go func() {
		defer wg.Done()
		t := time.Now()
		rates, errRates = h.rates.Rates(ctx)
		tm.rates = time.Since(t)
	}()
	wg.Wait()
	tm.kaspi = max(productDur, priceDur)

	if errProduct != nil {
		return Report{}, tm, &stepError{step: stepKaspi, err: errProduct}
	}
	noOffers := errors.Is(errPrice, kaspi.ErrNoOffers)
	if errPrice != nil && !noOffers {
		return Report{}, tm, &stepError{step: stepKaspi, err: errPrice}
	}
	if errRates != nil {
		return Report{}, tm, &stepError{step: stepRates, err: errRates}
	}

	img, ok := product.MainImage()
	if !ok || img.Original == "" {
		return Report{}, tm, errNoImage
	}

	t := time.Now()
	items, err := h.search.Search(ctx, img.Original, st.ApifyMaxItems)
	tm.apify = time.Since(t)
	if err != nil {
		return Report{}, tm, &stepError{step: stepApify, err: err}
	}

	var kaspiMin float64
	sellers := 0
	if !noOffers {
		kaspiMin, sellers = minPrice.Price, minPrice.OffersCount
	}
	return Report{
		Title:         product.Title,
		ProductURL:    kaspi.ProductPageURL(kaspi.DefaultBaseURL, link),
		KaspiImageURL: firstNonEmpty(img.Medium, img.Small),
		KaspiSellers:  sellers,
		Result:        compare.Build(kaspiMin, items, rates, h.settings.Costs()),
	}, tm, nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// deliver sends the report: a rich message; on a media error the same
// message without photos; and if that fails too, plain HTML messages.
// The result is not cut short by a shutdown: the search was already paid for.
func (h *Handler) deliver(ctx context.Context, chatID int64, r Report, log *slog.Logger) (string, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), h.sendTimeout)
	defer cancel()

	sendRich := func(m models.InputRichMessage) error {
		_, err := h.sender.SendRichMessage(ctx, &bot.SendRichMessageParams{ChatID: chatID, RichMessage: m})
		return err
	}

	err := sendRich(BuildRichMessage(r, true))
	if err == nil {
		return deliveryRich, nil
	}
	if HasPhotos(r) && IsMediaError(err) {
		log.Warn("rich message with photos failed, retrying without photos", slog.Any("error", err))
		if err = sendRich(BuildRichMessage(r, false)); err == nil {
			return deliveryRichNoPhotos, nil
		}
	}
	if ctx.Err() != nil {
		return "", &stepError{step: stepTelegram, err: err}
	}

	log.Warn("rich message failed, falling back to HTML", slog.Any("error", err))
	for _, text := range RenderHTML(r) {
		_, herr := h.sender.SendMessage(ctx, &bot.SendMessageParams{
			ChatID:             chatID,
			Text:               text,
			ParseMode:          models.ParseModeHTML,
			LinkPreviewOptions: &models.LinkPreviewOptions{IsDisabled: bot.True()},
		})
		if herr != nil {
			return "", &stepError{step: stepTelegram, err: herr}
		}
	}
	return deliveryHTML, nil
}

// fail logs the error and shows a friendly message in place of the status.
func (h *Handler) fail(ctx context.Context, chatID int64, statusID int, err error, log *slog.Logger,
	started time.Time, tm stepTimings) {
	text := userMessage(err)
	log.Error("search failed",
		slog.String("step", stepOf(err)),
		slog.Duration("kaspi_duration", tm.kaspi),
		slog.Duration("rates_duration", tm.rates),
		slog.Duration("apify_duration", tm.apify),
		slog.Duration("duration", time.Since(started)),
		slog.Any("error", err))

	// The request context may be cancelled (shutdown): still try to tell the user.
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if statusID != 0 {
		_, eerr := h.sender.EditMessageText(sctx, &bot.EditMessageTextParams{ChatID: chatID, MessageID: statusID, Text: text})
		if eerr == nil {
			return
		}
		log.Warn("edit status message failed", slog.Any("error", eerr))
	}
	h.reply(sctx, chatID, text)
}

func (h *Handler) deleteStatus(ctx context.Context, chatID int64, statusID int, log *slog.Logger) {
	if statusID == 0 {
		return
	}
	dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if _, err := h.sender.DeleteMessage(dctx, &bot.DeleteMessageParams{ChatID: chatID, MessageID: statusID}); err != nil {
		log.Warn("delete status message failed", slog.Any("error", err))
	}
}

// startTyping keeps the "typing" chat action alive until stop is called.
// stop is idempotent and waits for the goroutine to finish.
func (h *Handler) startTyping(ctx context.Context, chatID int64) (stop func()) {
	tctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(h.typingEvery)
		defer tick.Stop()
		for {
			_, _ = h.sender.SendChatAction(tctx, &bot.SendChatActionParams{ChatID: chatID, Action: models.ChatActionTyping})
			select {
			case <-tctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			cancel()
			<-done
		})
	}
}
