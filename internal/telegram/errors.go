package telegram

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/go-telegram/bot"

	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/apify"
	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/kaspi"
)

// Search steps, used in logs and to pick the user-facing message.
const (
	stepKaspi    = "kaspi"
	stepRates    = "rates"
	stepApify    = "apify"
	stepTelegram = "telegram"
)

// stepError tags an error with the step it came from.
type stepError struct {
	step string
	err  error
}

func (e *stepError) Error() string { return e.step + ": " + e.err.Error() }
func (e *stepError) Unwrap() error { return e.err }

// errNoImage means the Kaspi product has no picture to search by.
var errNoImage = errors.New("kaspi product has no image")

func stepOf(err error) string {
	var se *stepError
	if errors.As(err, &se) {
		return se.step
	}
	return "unknown"
}

// userMessage turns an error into a Russian message for the user. It never
// includes the error text itself, so tokens and API details cannot leak.
func userMessage(err error) string {
	var (
		se *stepError
		he *apify.HTTPStatusError
		hk *kaspi.HTTPStatusError
	)
	step := ""
	if errors.As(err, &se) {
		step = se.step
	}

	switch {
	case errors.Is(err, errNoImage):
		return "У товара нет картинки для поиска."
	case errors.Is(err, kaspi.ErrProductNotFound):
		return "Товар не найден на Kaspi. Проверьте ссылку."
	case errors.Is(err, context.Canceled):
		return "Бот перезапускается. Повторите запрос через минуту."
	case errors.As(err, &he):
		switch {
		case he.StatusCode == http.StatusUnauthorized || he.StatusCode == http.StatusForbidden:
			return "Проблема с аккаунтом Apify (доступ отклонён). Сообщите администратору бота."
		case he.StatusCode == http.StatusPaymentRequired:
			return "На аккаунте Apify закончились средства или исчерпан лимит. Сообщите администратору бота."
		case he.StatusCode == http.StatusRequestTimeout:
			return "Apify не успел ответить, попробуйте позже."
		case he.StatusCode == http.StatusTooManyRequests:
			return "Apify временно ограничил число запросов, попробуйте через несколько минут."
		case he.StatusCode >= 500:
			return "Сервис Apify временно недоступен, попробуйте позже."
		}
		return "Apify вернул ошибку, попробуйте позже."
	case errors.Is(err, context.DeadlineExceeded):
		switch step {
		case stepApify:
			return "Apify не успел ответить, попробуйте позже."
		case stepKaspi:
			return "Kaspi не ответил вовремя, попробуйте позже."
		}
		return "Запрос занял слишком много времени, попробуйте позже."
	case errors.As(err, &hk) && hk.StatusCode == http.StatusNotFound:
		return "Товар не найден на Kaspi. Проверьте ссылку."
	}

	switch step {
	case stepKaspi:
		return "Не удалось получить данные с Kaspi, попробуйте позже."
	case stepRates:
		return "Не удалось получить курс валют, попробуйте позже."
	case stepApify:
		return "Не удалось выполнить поиск на 1688, попробуйте позже."
	case stepTelegram:
		return "Не удалось отправить результат, попробуйте ещё раз."
	}
	return "Что-то пошло не так, попробуйте позже."
}

// mediaErrorHints are fragments of Telegram errors about a bad picture.
var mediaErrorHints = []string{
	"http url content",
	"file identifier",
	"web page content",
	"image",
	"photo",
	"media",
	"picture",
	"webp",
}

// IsMediaError reports whether a Telegram error looks like a rejected picture
// (for example a webp from alicdn): such a message is worth retrying without
// photos.
func IsMediaError(err error) bool {
	if !errors.Is(err, bot.ErrorBadRequest) {
		return false
	}
	s := strings.ToLower(err.Error())
	for _, h := range mediaErrorHints {
		if strings.Contains(s, h) {
			return true
		}
	}
	return false
}
