# CLAUDE.md

Telegram-бот: пользователь присылает ссылку на товар Kaspi.kz, бот ищет похожие товары на 1688.com по картинке (через Apify) и присылает сравнение цен и рентабельность.

Требования описаны в [README.md](README.md), план разработки — в [docs/PLAN.md](docs/PLAN.md).

## Стек

- Go 1.27.4 (`go.mod`). Если локально стоит более старый Go, при `GOTOOLCHAIN=auto` нужный тулчейн скачивается сам. Один бинарник, БД нет.
- Telegram: `github.com/go-telegram/bot` не ниже v1.31.0 — нужен `SendRichMessage` (Bot API 10.1+).
- Логи: `log/slog`, JSON в stdout, уровень из `LOG_LEVEL`.
- Внешние HTTP API вызываем через стандартный `net/http`, без SDK.
- Конфиг — переменные окружения, локально `.env` (в git не попадает, шаблон — `.env.example`).

## Внешние API (подробности в docs/)

| Что | Ручка | Документ |
|---|---|---|
| Цены Kaspi | `POST https://kaspi.kz/yml/offer-view/offers/{sku}` | [docs/kaspi_public_api.md](docs/kaspi_public_api.md) |
| Картинки и название Kaspi | `GET https://kaspi.kz/shop/p/-{sku}/?c={city}` → JSON `BACKEND.components.item` в HTML | [docs/kaspi_public_api.md](docs/kaspi_public_api.md) |
| Поиск на 1688 по картинке | `POST https://api.apify.com/v2/acts/unitbytes~1688-image-search-scraper/run-sync-get-dataset-items` | [docs/apify.md](docs/apify.md) |
| Курс USD/KZT | `https://nationalbank.kz/rss/get_rates.cfm?fdate=DD.MM.YYYY` (XML), запасной — `https://open.er-api.com/v6/latest/USD` | — |

Что важно знать про эти API:

- Kaspi без браузерного `User-Agent` рвёт соединение, а `offers` без `Referer` отвечает 403. API неофициальный, поэтому парсеры держим изолированно в `internal/kaspi` и покрываем тестами на фикстурах.
- Предложения Kaspi приходят отсортированными по цене: минимум — `offers[0].price`. Цена зависит от города (`c` в ссылке; 710000000 — Астана, 750000000 — Алматы).
- Apify синхронный, отвечает десятки секунд (лимит run-sync — 300 с), и **каждый вызов стоит денег** (цена зависит от `maxItems`). В тестах и при отладке Apify не вызываем: используем фикстуру `testdata/apify_*.json`. Реальный вызов — только по явной просьбе пользователя.
- Цены 1688 приходят в CNY (`price`) и в USD (`tieredPrices[].priceUsd`). По ТЗ пересчитываем через USD: `priceUsd × USD/KZT`. Внимание: в примере Apify пересчитывает CNY→USD по курсу примерно на 8% хуже официального. Это открытый вопрос 1 в [docs/PLAN.md](docs/PLAN.md); не меняй формулу без решения пользователя.
- Картинки `img.alicdn.com` приходят в формате webp, даже если URL кончается на `.jpg`. Превью — суффикс `_220x220.jpg`.

## Структура

Готово: `internal/config`, `internal/kaspi`, `internal/fx`, `internal/compare` (пока только рентабельность), `cmd/kaspicheck`, `cmd/fxcheck`, каркас `cmd/bot` (конфиг, логи, ожидание сигнала — без Telegram), Docker, CI, compose. Остальное — по плану.

```
cmd/bot/main.go          — точка входа: конфиг, запуск бота
deploy/                  — docker-compose.yml для VPS
.github/workflows/       — release.yml: тег v* → lint, test, образ в Docker Hub
cmd/kaspicheck           — ручная проверка клиента Kaspi на живом сайте
cmd/fxcheck              — ручная проверка курса валют на живых источниках
internal/config          — чтение env и .env
internal/kaspi           — разбор ссылки, страница товара, предложения
internal/apify           — клиент 1688 image search
internal/fx              — курсы USD/KZT и CNY/KZT (НБ РК, запасной open.er-api.com) с кэшем
internal/compare         — расчёт: мин. цены, перевод в тенге, рентабельность
internal/telegram        — хендлеры и форматирование ответа
testdata/                — сохранённые ответы Kaspi / Apify / НБК
```

## Формулы

- `kaspi_min` — минимальная цена Kaspi в тенге.
- `c1688_kzt = priceUsd × usd_kzt × (1 + FX_MARKUP_PCT/100)` (`Costs.USDToKZT`; комиссия банка на покупку USD, по умолчанию 0,5%), где `priceUsd` — цена за **минимальную партию**: уровень `tieredPrices` с наименьшим `minQuantity`. Размер партии (`minQuantity`, иначе `minOrderQuantity`) показываем в ответе.
- Рентабельность (`compare.Profitability`):
  - валовая: `(kaspi_min − c1688_kzt) / c1688_kzt × 100%`;
  - чистая: `landed = c1688_kzt × (1 + CARGO_PCT/100) + CARGO_KZT_PER_UNIT`, `revenue = kaspi_min × (1 − KASPI_COMMISSION_PCT/100)`, `net% = (revenue − landed) / landed × 100%`.
  - Расходы задаются вручную в env: в публичных API их нет. Если комиссия и карго равны 0 (`Costs.HasExpenses() == false`), колонку «Чистая рентабельность» не показываем — она совпала бы с валовой.
- Все четыре параметра расходов описаны в одном месте — `config.CostParams` (env, короткое имя для команды, диапазон, значение по умолчанию). Новый параметр добавляем только туда.
- Во время работы расходы читаем из `config.CostStore.Costs()`, а не из `Config.Costs` (там только стартовые значения). Команда `/set` меняет их через `CostStore.Set`: сначала атомарно переписывает `.env`, потом память. Если переменная задана в окружении процесса (Docker), после перезапуска победит она — бот об этом предупреждает (`Change.OverriddenByEnv`).
- Число предложений 1688 — `APIFY_MAX_ITEMS` (1..100, по умолчанию 10).
- Порядок строк — `compare.SortOffers`: цена по возрастанию, при равной цене — размер партии по возрастанию, без цены — в конец.

## Ответ бота

Один `sendRichMessage` из блоков: заголовок со ссылкой на Kaspi → коллаж из двух фото рядом: Kaspi, затем предложение №1 (первая картинка первой строки после сортировки, `compare.MessageImage`) → таблица (`№ | Товар | Цена 1688, ₸ | Мин. партия | Рентабельность [| Чистая рентабельность]`, первая строка — Kaspi, в подписи — курс и заданные расходы).
Картинки в ячейки таблицы Telegram не пускает, поэтому в ответе две картинки отдельным блоком перед таблицей; фото остальных предложений не выводим. Подробности — в этапе 5 [docs/PLAN.md](docs/PLAN.md).

## Доступ

Поиск, `/settings` и `/set` разрешены только пользователям из `ALLOWED_USER_IDS` — всем одинаково, отдельных админов нет. `/myid` доступна всем. Список задаётся в `ALLOWED_USER_IDS` (Telegram user id через запятую). Пустой список — бот не стартует (`Config.RequireBot`). Проверка — `Config.IsAllowed(from.ID)` в middleware.

## Команды

Основной способ — [Taskfile.yml](Taskfile.yml) (нужен [task](https://taskfile.dev)). Линтер запускается через `go run` нужной версии, отдельно ставить его не надо.

```powershell
task dev
```

```powershell
task lint
```

```powershell
task test
```

```powershell
task check
```

```powershell
task kaspicheck -- "https://kaspi.kz/shop/p/-182357521/?c=710000000"
```

```powershell
task fxcheck
```

Без task: `go run ./cmd/bot`, `go test ./...`, `go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0 run ./...`.

Перед тем как закончить изменение кода: `task check` (golangci-lint + тесты) должен проходить — CI запускает то же самое.

## Сборка и деплой

- [Dockerfile](Dockerfile): сборка на `golang:1.27.4-alpine`, рантайм на `alpine:3.24.4` с `curl`, `tzdata` и `TZ=Asia/Almaty` (UTC+5). Пользователь — uid 10001. Версия передаётся через `--build-arg VERSION` в `main.version`.
- [.github/workflows/release.yml](.github/workflows/release.yml): на тег `v*` — golangci-lint и тесты, затем сборка и пуш `docker.io/$DOCKER_USERNAME/kaspi-1688-bot` с тегами `1.2.3`, `1.2`, `v1.2.3` и `latest`. Секреты репозитория: `DOCKER_USERNAME`, `DOCKER_PASSWORD` (лучше access token Docker Hub). Версию golangci-lint держим одинаковой в workflow и Taskfile.
- [deploy/docker-compose.yml](deploy/docker-compose.yml) — запуск на VPS, инструкция в комментарии вверху файла.
- Настройки в контейнере лежат в `/app/data/.env` (`DOTENV_PATH`), том — **каталог** `deploy/data`, а не отдельный файл: `/set` заменяет файл через rename. Каталог на хосте должен принадлежать uid 10001. Настройки не передаём через `env_file`/`environment`: переменные окружения процесса побеждают `.env`, и изменения через `/set` терялись бы при перезапуске.

## Соглашения

- Код и комментарии на английском, ответы бота и документация — на русском.
- Токены (`TOKEN_APIFY`, `TELEGRAM_BOT_TOKEN`) берём только из env. Не логировать и не коммитить их.
- У каждого внешнего вызова свой `context` с таймаутом. Ошибки оборачиваем через `fmt.Errorf("kaspi offers: %w", err)`.
- Логируем только через `slog` (не `log`/`fmt.Println`). Логгер передаём явно (`*slog.Logger` в конструкторах), поля пишем ключ-значение: `slog.Int64("user_id", …)`, `"sku"`, `"city"`, `"duration"`. Токены, тексты ответов API и сообщения пользователей целиком в лог не пишем. Исключение — CLI-утилиты в `cmd/` вроде `kaspicheck`: они печатают результат через `fmt`.
- Тесты не ходят в сеть: HTTP-клиенты принимают `baseURL` и `*http.Client`, в тестах подставляем `httptest.Server`.
