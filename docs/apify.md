# Apify: поиск на 1688 по картинке

Актор [`unitbytes/1688-image-search-scraper`](https://apify.com/unitbytes/1688-image-search-scraper) принимает URL картинки и возвращает похожие товары с 1688.com. Клиент — `internal/apify`.

> **Каждый запуск платный**, цена растёт с `maxItems`. В тестах и при отладке используем фикстуры из `testdata/`. Живой запуск — только `task apifycheck -- -yes-spend "<ссылка>"` и только по явному решению.

## Запрос

```
POST https://api.apify.com/v2/acts/unitbytes~1688-image-search-scraper/run-sync-get-dataset-items
Authorization: Bearer <TOKEN_APIFY>
Content-Type: application/json
```

```json
{
  "imageUrls": ["https://resources.cdn-kaspi.kz/img/m/p/p87/pf0/198260931.jpg"],
  "maxItems": 10,
  "detailLevel": "full",
  "proxyConfiguration": {"useApifyProxy": true}
}
```

- Ручка синхронная: отвечает, когда актор закончил работу. Живой запуск на 5 предложений занял 26 с. Лимит run-sync — 300 с, после него Apify отвечает 408.
- В `imageUrls` передаём оригинал картинки Kaspi (`Image.Original`, URL без `?format=`).
- `maxItems` берём из `apify_max_items` в settings.json (1..100, по умолчанию 10).

## Ответ

Массив предложений. Ниже одно предложение, сокращённое до полей, которые читает бот. Полностью оно лежит в [testdata/apify_search_sample.json](../testdata/apify_search_sample.json).

```json
[
  {
    "id": "1085118761944",
    "offerId": "1085118761944",
    "url": "https://detail.1688.com/offer/1085118761944.html",
    "title": "金属网格文件架 桌面 A4 文件收纳架 办公多层资料架带提手稳固文",
    "price": 30.9,
    "currency": "CNY",
    "priceLabel": "批发价",
    "minOrderQuantity": 1,
    "tieredPrices": [
      {"minQuantity": 1, "maxQuantity": null, "price": 30.9, "unit": "件", "priceUsd": 4.2797}
    ],
    "pictureUrl": "https://img.alicdn.com/img/ibank/O1CN01qEmAbFS70AI2XrKe_!!953246614-0-cib.jpg",
    "images": ["https://img.alicdn.com/img/ibank/O1CN01qEmAbFS70AI2XrKe_!!953246614-0-cib.jpg"],
    "supplierName": "杭州恒纳工艺品有限公司",
    "companyName": "杭州恒纳工艺品有限公司",
    "shopUrl": "https://hzhngyp.1688.com"
  }
]
```

В полном ответе есть ещё поля, которые бот не использует: `salesVolume`, `repurchaseRate`, `supplier{…}` (рейтинги, тип бизнеса, город), `specs{…}` (характеристики), `videoUrl` и другие.

Что бот берёт из ответа:

| Поле | Как используется |
|---|---|
| `tieredPrices[]` | уровень с наименьшим `minQuantity` — цена за минимальную партию (порядок уровней в ответе не важен) |
| `tieredPrices[].price` | цена в CNY, основной путь расчёта |
| `tieredPrices[].priceUsd` | запасной путь, если нет цены в CNY или курса CNY |
| `price` | цена в CNY, если у уровня её нет |
| `minQuantity`, иначе `minOrderQuantity` | размер минимальной партии |
| `unit` | единица: 件/个/只 и т. п. → «шт.», 双 → «пар.», 套 → «компл.» (`compare.RussianUnit`) |
| `pictureUrl`, иначе `images[0]` | картинка предложения |
| `title`, `url` | название и ссылка в таблице |

Особенности:

- `id` бывает строкой или числом, `maxQuantity` — `null`. Каких-то чисел может не быть: тогда это 0.
- Элемент, который не удалось разобрать, пропускается (счётчик `skipped` в логе), а не ломает всю оплаченную выдачу.
- Картинки `img.alicdn.com` приходят в формате webp, даже если URL кончается на `.jpg`. С суффиксом `_220x220.jpg` CDN отдаёт настоящий JPEG-превью, его бот и вставляет в сообщение.

## Курс внутри Apify

`priceUsd` Apify считает по своему **фиксированному** курсу ≈7,22 CNY за USD. Официальный курс 30.11.2026 — 6,654 CNY за USD (НБ РК). Через `priceUsd` цена в тенге получается примерно на 8% ниже, а рентабельность — завышенной.

Проверено живым запуском 30.11.2026: у всех пяти предложений курс 7,2201–7,2202. Поэтому бот считает от цены в CNY по курсу НБ РК, а `priceUsd` — только запасной путь. Подробности — в разделе «Решённые вопросы» [PLAN.md](PLAN.md).

## Ошибки

Ответ не 2xx превращается в `*apify.HTTPStatusError` с типом и сообщением из JSON `{"error": {"type", "message"}}`. Токен в ошибки и логи не попадает. Автоповторов нет, потому что повтор — это ещё один платный запуск.

| Код | Причина | Что видит пользователь |
|---|---|---|
| 401, 403 | неверный токен или проблема с аккаунтом | «Проблема с аккаунтом Apify… Сообщите администратору бота.» |
| 402 | закончились средства или исчерпан лимит | «На аккаунте Apify закончились средства… Сообщите администратору бота.» |
| 408, таймаут | актор не уложился в 300 с | «Apify не успел ответить, попробуйте позже.» |
| 429 | лимит запросов | «Apify временно ограничил число запросов…» |
| 5xx | сбой Apify | «Сервис Apify временно недоступен…» |
