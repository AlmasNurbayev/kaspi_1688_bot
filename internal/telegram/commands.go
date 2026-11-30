package telegram

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/go-telegram/bot/models"

	"github.com/AlmasNurbayev/kaspi_1688_bot/internal/config"
)

// Commands is the list registered with setMyCommands.
var Commands = []models.BotCommand{
	{Command: "start", Description: "Приветствие и как пользоваться"},
	{Command: "help", Description: "Справка и текущие настройки"},
	{Command: "myid", Description: "Показать мой Telegram ID"},
	{Command: "settings", Description: "Расходы для расчёта рентабельности"},
	{Command: "set", Description: "Изменить расход: /set commission 12,5"},
}

const usageText = "Пришлите ссылку на товар Kaspi — я найду похожие товары на 1688 по картинке " +
	"и сравню цены в тенге с рентабельностью.\n" +
	"Поиск платный и занимает до нескольких минут, поэтому одновременно выполняется один поиск на пользователя."

func (h *Handler) handleCommand(ctx context.Context, msg *models.Message, cmd, args string) {
	chatID := msg.Chat.ID
	switch cmd {
	case "start":
		h.reply(ctx, chatID, "Привет! Я сравниваю цены Kaspi.kz и 1688.com.\n\n"+usageText+
			"\n\nКоманды: /help, /settings, /set, /myid.")
	case "help":
		st := h.settings.Settings()
		h.reply(ctx, chatID, usageText+"\n\n"+
			"Город Kaspi по умолчанию: "+cityName(st.KaspiDefaultCity)+
			" (если в ссылке нет города).\n"+
			fmt.Sprintf("Предложений с 1688 в ответе: %d.\n\n", st.ApifyMaxItems)+
			settingsText(st)+"\n\n"+setUsage())
	case "settings":
		h.reply(ctx, chatID, settingsText(h.settings.Settings())+"\n\nИзменить: /set <параметр> <значение>, например /set commission 12,5")
	case "set":
		h.handleSet(ctx, msg, args)
	default:
		h.reply(ctx, chatID, "Неизвестная команда. Список команд: /help")
	}
}

// handleSet implements "/set <name> <value>".
func (h *Handler) handleSet(ctx context.Context, msg *models.Message, args string) {
	chatID := msg.Chat.ID
	fields := strings.Fields(args)
	if len(fields) != 2 {
		h.reply(ctx, chatID, setUsage())
		return
	}
	name, raw := fields[0], fields[1]

	param, ok := config.FindCostParam(name)
	if !ok {
		h.reply(ctx, chatID, fmt.Sprintf("Неизвестный параметр «%s».\n\n%s", name, setUsage()))
		return
	}
	if _, err := param.Parse(raw); err != nil {
		h.reply(ctx, chatID, fmt.Sprintf("Значение «%s» не принято. %s\n\nПример: /set %s 12,5",
			raw, rangeText(param), param.Alias))
		return
	}

	ch, err := h.settings.Set(name, raw)
	if err != nil {
		if errors.Is(err, config.ErrUnknownParam) {
			h.reply(ctx, chatID, setUsage())
			return
		}
		h.log.Error("save cost parameter failed",
			slog.Int64("user_id", msg.From.ID), slog.String("param", param.Key), slog.Any("error", err))
		h.reply(ctx, chatID, "Не удалось сохранить настройку, попробуйте позже.")
		return
	}
	h.log.Info("cost parameter changed",
		slog.Int64("user_id", msg.From.ID),
		slog.String("param", ch.Param.Key),
		slog.Float64("old", ch.Old),
		slog.Float64("new", ch.New))
	h.reply(ctx, chatID, fmt.Sprintf("Готово: %s\n%s → %s\nЗначение общее для всех пользователей и применяется к следующим поискам.",
		ch.Param.Title, formatDecimal(ch.Old, -1), formatDecimal(ch.New, -1)))
}

// setUsage describes /set with the parameter aliases.
func setUsage() string {
	var b strings.Builder
	b.WriteString("Изменить расход: /set <параметр> <значение>\nПараметры:\n")
	for _, p := range config.CostParams {
		fmt.Fprintf(&b, "• %s — %s\n", p.Alias, p.Title)
	}
	b.WriteString("Пример: /set commission 12,5")
	return b.String()
}

// rangeText says which values a parameter accepts.
func rangeText(p config.CostParam) string {
	upper := "до " + formatDecimal(p.Max, -1) + " включительно"
	if p.MaxOpen {
		upper = "меньше " + formatDecimal(p.Max, -1)
	}
	return fmt.Sprintf("Нужно число от %s %s.", formatDecimal(p.Min, -1), upper)
}

// settingsText lists the cost parameters and their current values.
func settingsText(s config.Settings) string {
	var b strings.Builder
	b.WriteString("Настройки расходов:\n")
	for i, p := range config.CostParams {
		if i > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "• %s: %s  (/set %s)", p.Title, formatDecimal(p.Get(s), -1), p.Alias)
	}
	return b.String()
}

// cityName renders a Kaspi city id for people.
func cityName(id string) string {
	switch id {
	case "710000000":
		return "Астана (" + id + ")"
	case "750000000":
		return "Алматы (" + id + ")"
	default:
		return id
	}
}
