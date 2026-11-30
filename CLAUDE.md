# CLAUDE.md

Telegram-бот: пользователь присылает ссылку на товар Kaspi.kz, бот ищет похожие товары на 1688.com по картинке (через Apify) и присылает сравнение цен и рентабельность.

Требования описаны в [README.md](README.md), план разработки — в [docs/PLAN.md](docs/PLAN.md).

## Стек

- Go 1.27.4 (`go.mod`). Если локально стоит более старый Go, при `GOTOOLCHAIN=auto` нужный тулчейн скачивается сам. Один бинарник, БД нет.
- Telegram: `github.com/go-telegram/bot` не ниже v1.31.0 — нужен `SendRichMessage` (Bot API 10.1+).
- Логи: `log/slog`, JSON в stdout, уровень из `log_level` в settings.json.
- Внешние HTTP API вызываем через стандартный `net/http`, без SDK.
- Конфиг в двух местах (см. «Конфигурация»): токены — в переменных окружения, всё остальное — в `settings.json`.

## Конфигурация

| Что | Где | Локально (`task dev`) | Docker compose |
|---|---|---|---|
| Токены `TELEGRAM_BOT_TOKEN`, `TOKEN_APIFY` | переменные окружения | `.env` в корне (`DOTENV_PATH`), бот читает сам | `deploy/.env` → `env_file` |
| Остальное: `allowed_user_ids`, `kaspi_default_city`, `apify_max_items`, `log_level`, расходы | JSON-файл (`SETTINGS_PATH`) | `settings.json` в корне | `deploy/data/settings.json` (том `/app/data`) |

- Оба файла в git не попадают. Образцы — `.env.example` и `settings.example.json`.
- `config.EnsureSettings`: если файла настроек нет, бот создаёт его со значениями по умолчанию. Существующий файл бот перезаписывает только при `/set`. В образе файла нет, поэтому `docker pull` настройки не трогает.
- Поля, которых нет в файле, получают значения по умолчанию (`DefaultSettings`). Неизвестное поле — ошибка: скорее всего, это опечатка.
- Утилиты в `cmd/` читают настройки через `config.ReadSettings` и файл не создают.

## Внешние API (подробности в docs/)

| Что | Ручка | Документ |
|---|---|---|
| Цены Kaspi | `POST https://kaspi.kz/yml/offer-view/offers/{sku}` | [docs/kaspi_public_api.md](docs/kaspi_public_api.md) |
| Картинки и название Kaspi | `GET https://kaspi.kz/shop/p/-{sku}/?c={city}` → JSON `BACKEND.components.item` в HTML | [docs/kaspi_public_api.md](docs/kaspi_public_api.md) |
| Поиск на 1688 по картинке | `POST https://api.apify.com/v2/acts/unitbytes~1688-image-search-scraper/run-sync-get-dataset-items` | [docs/apify.md](docs/apify.md) |
| Курсы CNY/KZT и USD/KZT | `https://nationalbank.kz/rss/get_rates.cfm?fdate=DD.MM.YYYY` (XML), запасной — `https://open.er-api.com/v6/latest/USD` | — |

Что важно знать про эти API:

- Kaspi без браузерного `User-Agent` рвёт соединение, а `offers` без `Referer` отвечает 403. API неофициальный, поэтому парсеры держим изолированно в `internal/kaspi` и покрываем тестами на фикстурах.
- Ссылки бывают полные (`kaspi.kz/shop/p/...-<sku>/`) и короткие из приложения (`l.kaspi.kz/shop/<код>`, редирект 302). Разбираем через `kaspi.Client.ResolveLink`, а не `ParseURL` напрямую.
- Предложения Kaspi приходят отсортированными по цене: минимум — `offers[0].price`. Цена зависит от города (`c` в ссылке; 710000000 — Астана, 750000000 — Алматы).
- Apify синхронный, отвечает десятки секунд (лимит run-sync — 300 с), и **каждый вызов стоит денег** (цена зависит от `maxItems`). В тестах и при отладке Apify не вызываем: используем фикстуру `testdata/apify_*.json`. Реальный вызов — только по явной просьбе пользователя.
- Цены 1688 приходят в CNY (`price`, `tieredPrices[].price`) и в USD (`tieredPrices[].priceUsd`). **Считаем от CNY по курсу НБ РК** (решение пользователя 30.11.2026). `priceUsd` Apify считает по своему фиксированному курсу ≈7,22 CNY/USD, это на 8,5% хуже официального (проверено живым запуском). Поэтому USD — только запасной путь, если нет цены в CNY или курса CNY. Не возвращай расчёт через USD без решения пользователя.
- Картинки `img.alicdn.com` приходят в формате webp, даже если URL кончается на `.jpg`. Превью — суффикс `_220x220.jpg`.

## Структура

Готово: `internal/config`, `internal/kaspi`, `internal/fx`, `internal/apify`, `internal/compare` (перевод предложений 1688 в тенге, сортировка, рентабельность), `cmd/kaspicheck`, `cmd/fxcheck`, `cmd/apifycheck`, `internal/telegram` (доступ, команды, поиск, rich message и запасной HTML-ответ) и `cmd/bot` (long polling, `setMyCommands`, остановка по сигналу), Docker, CI, compose. Первый живой запуск на dev прошёл 30.11.2026, образ `v0.0.1` собран в CI; деплой на VPS ещё не проверялся. Что осталось — в этапах 5 и 6 [docs/PLAN.md](docs/PLAN.md).

```
cmd/bot/main.go          — точка входа: конфиг, запуск бота
deploy/                  — docker-compose.yml для VPS
.github/workflows/       — release.yml: тег v* → lint, test, образ в Docker Hub
cmd/kaspicheck           — ручная проверка клиента Kaspi на живом сайте
cmd/fxcheck              — ручная проверка курса валют на живых источниках
cmd/apifycheck           — ПЛАТНАЯ ручная проверка Apify: один живой поиск, печатает цены и подразумеваемый курс CNY/USD
internal/config          — токены из env/.env, settings.json, SettingsStore для /set
internal/kaspi           — разбор ссылки, страница товара, предложения
internal/apify           — клиент 1688 image search (синхронный, без автоповторов)
internal/fx              — курсы USD/KZT и CNY/KZT (НБ РК, запасной open.er-api.com) с кэшем
internal/compare         — расчёт: элементы Apify → предложения в тенге (`Build`), сортировка, рентабельность
internal/telegram        — хендлеры, rich message (BuildRichMessage), запасной HTML (RenderHTML)
testdata/                — сохранённые ответы Kaspi / Apify / НБК
```

## Формулы

- `kaspi_min` — минимальная цена Kaspi в тенге.
- `c1688_kzt = price_cny × cny_kzt × (1 + fx_markup_pct/100)` (`Costs.CNYToKZT`; `cny_kzt` — курс НБ РК, `fx_markup_pct` — комиссия банка, по умолчанию 0,5%), где `price_cny` — цена за **минимальную партию**: уровень `tieredPrices` с наименьшим `minQuantity` (если у уровня нет цены в CNY — `price` предложения). Размер партии (`minQuantity`, иначе `minOrderQuantity`) показываем в ответе.
- Запасной путь — только если нет цены в CNY или курса CNY: `priceUsd × usd_kzt × (1 + fx_markup_pct/100)` (`Costs.USDToKZT`). Путь записан в `Offer.Source` (`PriceFromCNY` / `PriceFromUSD`). Нет ни того ни другого — у предложения нет цены, оно идёт в конец.
- Рентабельность (`compare.Profitability`):
  - валовая: `(kaspi_min − c1688_kzt) / c1688_kzt × 100%`;
  - чистая: `landed = c1688_kzt × (1 + cargo_pct/100) + cargo_kzt_per_unit`, `revenue = kaspi_min × (1 − kaspi_commission_pct/100)`, `net% = (revenue − landed) / landed × 100%`.
  - Расходы задаются вручную в settings.json или командой `/set`: в публичных API их нет. Если комиссия и карго равны 0 (`Costs.HasExpenses() == false`), колонку «Чистая рентабельность» не показываем — она совпала бы с валовой.
- Параметры расходов описаны в `config.CostParams` (ключ в JSON, короткое имя для команды, диапазон). Значения по умолчанию — в `config.DefaultSettings`. Новый параметр: поле в `Settings` + запись в `CostParams` + значение по умолчанию.
- Во время работы настройки читаем из `config.SettingsStore` (`Settings()`, `Costs()`): значения меняются на лету. Команда `/set` меняет их через `SettingsStore.Set`: сначала атомарно переписывает settings.json, потом память.
- Число предложений 1688 — `apify_max_items` (1..100, по умолчанию 10).
- Порядок строк — `compare.SortOffers`: цена по возрастанию, при равной цене — размер партии по возрастанию, без цены — в конец.

## Ответ бота

Один `sendRichMessage` из блоков: заголовок со ссылкой на Kaspi → коллаж из двух фото рядом: Kaspi, затем предложение №1 (первая картинка первой строки после сортировки, `compare.MessageImage`) → таблица (`№ | Товар | Цена 1688, ₸ | Мин. партия | Рентабельность [| Чистая рентабельность]`, первая строка — Kaspi, в подписи — курс и заданные расходы).
Картинки в ячейки таблицы Telegram не пускает, поэтому в ответе две картинки отдельным блоком перед таблицей; фото остальных предложений не выводим. Подробности — в этапе 5 [docs/PLAN.md](docs/PLAN.md).

Запасные пути (`telegram.Handler.deliver`): ошибка картинки (`IsMediaError`) → тот же ответ без фото → HTML-сообщения с `<pre>`-таблицей (`RenderHTML`). Путь пишется в лог (`delivery`).

`internal/telegram` не знает про сеть: Telegram, Kaspi, Apify и курсы приходят интерфейсами (`Sender`, `KaspiClient`, `Searcher`, `RateSource`), настройки — `*config.SettingsStore`. В тестах подставляем подделки (`helpers_test.go`) и временный файл настроек; настоящий `settings.json` и живой Telegram/Apify не трогаем. Курс берём до платного вызова Apify: если он недоступен, деньги не тратятся.

## Доступ

Поиск, `/settings` и `/set` разрешены только пользователям из `allowed_user_ids` — всем одинаково, отдельных админов нет. `/myid` доступна всем. Список задаётся в `allowed_user_ids` в settings.json (массив Telegram user id). Пустой список — бот не стартует (`config.RequireBot`). Проверка — `SettingsStore.Settings().IsAllowed(from.ID)` в начале `Handler.HandleMessage` на каждое сообщение (список может меняться на лету). Одновременно — один поиск на пользователя и не больше двух на всех.

## Команды

Основной способ — [Taskfile.yml](Taskfile.yml) (нужен [task](https://taskfile.dev)). Линтер — готовый бинарник golangci-lint закреплённой версии в `bin/` проекта: `task lint` сам скачивает его при первом запуске (`task lint:install`, официальный скрипт с проверкой контрольной суммы; нужны `curl` и `sh`, то есть Linux/WSL/macOS).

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

```powershell
task apifycheck -- -yes-spend "https://kaspi.kz/shop/p/-182357521/?c=710000000"
```

`apifycheck` платный: один реальный вызов Apify (цена растёт с `-max`, по умолчанию 5), без `-yes-spend` отказывается работать. Запускаем только по явной просьбе пользователя.

Без task: `go run ./cmd/bot`, `go test ./...`, `./bin/golangci-lint run ./...` (бинарник ставится через `task lint:install`; в крайнем случае `go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0 run ./...` — медленно, собирает линтер из исходников).

Перед тем как закончить изменение кода: `task check` (golangci-lint + тесты) должен проходить — CI запускает то же самое.

## Сборка и деплой

- [Dockerfile](Dockerfile): сборка на `golang:1.27.4-alpine`, рантайм на `alpine:3.24.4` с `curl`, `tzdata` и `TZ=Asia/Almaty` (UTC+5). Пользователь — uid 10001. Версия передаётся через `--build-arg VERSION` в `main.version`.
- [.github/workflows/release.yml](.github/workflows/release.yml): на тег `v*` — golangci-lint и тесты, затем сборка и пуш `docker.io/almasnurbayev/kaspi_1688_bot` с тегами `1.2.3`, `1.2`, `v1.2.3` и `latest`. Аккаунт Docker Hub `almasnurbayev` записан прямо в workflow (`env.IMAGE`, `env.DOCKER_USER`) и в `deploy/docker-compose.yml` — меняем в обоих местах. Секрет репозитория — только `DOCKER_PASSWORD` (access token Docker Hub). Версию golangci-lint держим одинаковой в workflow и Taskfile.
- [deploy/docker-compose.yml](deploy/docker-compose.yml) — запуск на VPS; пошаговая инструкция — [docs/DEPLOY.md](docs/DEPLOY.md), краткая — в комментарии вверху compose-файла. Меняя деплой, обновляй оба места.
- В контейнере токены приходят из `deploy/.env` через `env_file`, настройки лежат в `/app/data/settings.json` (`SETTINGS_PATH`). Том — **каталог** `deploy/data`, а не отдельный файл: `/set` заменяет файл через rename. Каталог на хосте должен принадлежать uid 10001.

## Соглашения

- Код и комментарии на английском, ответы бота и документация — на русском.
- Токены (`TOKEN_APIFY`, `TELEGRAM_BOT_TOKEN`) берём только из env и никогда не кладём в settings.json. Не логировать и не коммитить их.
- У каждого внешнего вызова свой `context` с таймаутом. Ошибки оборачиваем через `fmt.Errorf("kaspi offers: %w", err)`.
- Логируем только через `slog` (не `log`/`fmt.Println`). Логгер передаём явно (`*slog.Logger` в конструкторах), поля пишем ключ-значение: `slog.Int64("user_id", …)`, `"sku"`, `"city"`, `"duration"`. Токены, тексты ответов API и сообщения пользователей целиком в лог не пишем. Исключение — CLI-утилиты в `cmd/` вроде `kaspicheck`: они печатают результат через `fmt`.
- Тесты не ходят в сеть: HTTP-клиенты принимают `baseURL` и `*http.Client`, в тестах подставляем `httptest.Server`.
