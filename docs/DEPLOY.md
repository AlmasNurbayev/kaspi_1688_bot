# Запуск на VPS

Порядок такой: GitHub собирает образ, на сервер кладутся два файла, бот запускается одной командой. Бот работает через long polling, поэтому вебхук, домен и открытые порты не нужны.

> Схема ещё не проверялась целиком: первый тег проверит и сборку образа в CI. Перед ним можно бесплатно собрать образ локально: `task docker:build`.

## 1. Собрать образ (один раз, на GitHub)

Образ собирает [.github/workflows/release.yml](../.github/workflows/release.yml) на тег `v*`: линтер, тесты, затем публикация в Docker Hub.

Аккаунт Docker Hub — [`almasnurbayev`](https://hub.docker.com/repositories/almasnurbayev). Он записан прямо в workflow и в `deploy/docker-compose.yml`, поэтому из секретов нужен только пароль.

1. В Docker Hub: **Account settings → Personal access tokens** — создайте токен с правами Read & Write.
2. В GitHub: **репозиторий → Settings → Secrets and variables → Actions → New repository secret** — `DOCKER_PASSWORD` со значением токена из шага 1. Секрет `DOCKER_USERNAME` больше не используется.
3. Закоммитьте изменения, затем поставьте тег и запушьте его:

```bash
git push origin main
```

```bash
git tag v0.1.0
```

```bash
git push origin v0.1.0
```

4. Во вкладке **Actions** должен пройти workflow `release`. После него в Docker Hub появится образ [`almasnurbayev/kaspi_1688_bot`](https://hub.docker.com/r/almasnurbayev/kaspi_1688_bot) с тегами `0.1.0`, `0.1`, `v0.1.0` и `latest`.

Новый репозиторий в Docker Hub по умолчанию публичный. Секретов в образе нет: токены и настройки лежат только на сервере. Если сделаете репозиторий приватным, на VPS понадобится `docker login`.

## 2. Подготовить VPS

Установите Docker с плагином compose (Ubuntu/Debian):

```bash
curl -fsSL https://get.docker.com | sh
```

Создайте каталог бота:

```bash
sudo mkdir -p /opt/kaspi_1688_bot/data
```

## 3. Разложить файлы

На сервере должна получиться такая структура:

```
/opt/kaspi_1688_bot/
├── docker-compose.yml      ← deploy/docker-compose.yml из репозитория
├── .env                    ← токены, chmod 600
└── data/                   ← владелец uid 10001
    └── settings.json       ← настройки
```

Скопируйте файлы с машины разработки:

```bash
scp deploy/docker-compose.yml settings.example.json <user>@<vps-ip>:/tmp/
```

Дальше на сервере:

```bash
sudo mv /tmp/docker-compose.yml /opt/kaspi_1688_bot/ && sudo mv /tmp/settings.example.json /opt/kaspi_1688_bot/data/settings.json
```

### Токены — `.env`

```bash
sudo nano /opt/kaspi_1688_bot/.env
```

Содержимое:

```
TELEGRAM_BOT_TOKEN=123456:ABC...
TOKEN_APIFY=apify_api_...
BOT_VERSION=0.1.0
```

- `BOT_VERSION` читает только compose, бот его игнорирует.
- Без `BOT_VERSION` берётся `latest`. С конкретной версией понятнее, что запущено, и проще откатиться.

Закройте файл от чужих глаз:

```bash
sudo chmod 600 /opt/kaspi_1688_bot/.env
```

### Настройки — `data/settings.json`

```bash
sudo nano /opt/kaspi_1688_bot/data/settings.json
```

Что заполнить:

- `allowed_user_ids` — реальные Telegram ID (их показывает команда `/myid`). С пустым списком бот не запустится.
- Расходы — например, `"kaspi_commission_pct": 10`. Позже их можно менять командой `/set`.

Описание всех ключей — в разделе «Настройки» [README](../README.md#настройки).

Контейнер работает от пользователя uid 10001, а `/set` заменяет файл через rename. Поэтому каталог `data` должен принадлежать этому пользователю:

```bash
sudo chown -R 10001:10001 /opt/kaspi_1688_bot/data
```

Монтируется именно **каталог** `data`, а не отдельный файл: при монтировании одного файла замена через rename не работает.

## 4. Запустить

> **Важно:** у одного токена бота может работать только один экземпляр. Сначала остановите локальный `task dev`, иначе оба процесса будут получать от Telegram `409 Conflict`.

```bash
cd /opt/kaspi_1688_bot && sudo docker compose up -d
```

Логи (JSON в stdout, хранятся до 5 файлов по 10 МБ):

```bash
cd /opt/kaspi_1688_bot && sudo docker compose logs -f
```

Проверьте в Telegram: `/myid`, `/settings`, затем одна ссылка Kaspi. Поиск платный: каждый запрос расходует деньги Apify.

## 5. Обслуживание

### Обновление

1. На машине разработки поставьте новый тег (например, `v0.1.1`), запушьте его и дождитесь workflow в Actions.
2. На сервере поменяйте `BOT_VERSION` в `.env` и выполните:

```bash
cd /opt/kaspi_1688_bot && sudo docker compose pull && sudo docker compose up -d
```

`data/settings.json` живёт на хосте, а не в образе, поэтому обновление его не трогает.

### Откат

Укажите прежнюю версию в `BOT_VERSION` и выполните ту же команду, что при обновлении.

### Остановка

```bash
cd /opt/kaspi_1688_bot && sudo docker compose down
```

При остановке бот получает SIGTERM и до 30 с (`stop_grace_period`) отправляет результаты уже оплаченных поисков.

## Если что-то не так

| Симптом | Причина и что делать |
|---|---|
| Контейнер перезапускается, в логе ошибка про `allowed_user_ids` | список пуст — заполните `data/settings.json` |
| В логе ошибка записи settings.json при `/set` | владелец каталога `data` не uid 10001 — повторите `chown` |
| `409 Conflict` в логе | бот с тем же токеном запущен где-то ещё (например, `task dev`) |
| `pull access denied` | такой версии нет (проверьте `BOT_VERSION` и [теги образа](https://hub.docker.com/r/almasnurbayev/kaspi_1688_bot/tags)) или репозиторий приватный, а `docker login` не сделан |
| Бот отвечает «Проблема с аккаунтом Apify» или «закончились средства» | проверьте `TOKEN_APIFY` и баланс в [консоли Apify](https://console.apify.com/billing) |
