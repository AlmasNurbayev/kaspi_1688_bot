Получить картинки и цены Kaspi - ручки
<br>

- POST https://kaspi.kz/yml/offer-view/offers
  тело - {"cityId":"710000000","entries":\[{"sku":"182357521","merchantId":"30464866"},{"sku":"182357521","merchantId":"30464866"}\],"options":\["PRICE"\],"zoneId":\["Magnum_ZONE5"\]}
  ответ -

- POST https://kaspi.kz/yml/offer-view/offers/182357521
  тело - {"cityId":"710000000","id":"182357521","merchantUID":\[\],"limit":5,"page":0,"product":{"brand":"HOZ EMPIRE","categoryCodes":\["Paper trays","Office supplies","Office and school supplies","Categories"\],"baseProductCodes":\["\[Master - Paper trays\]\[hoz-empire\]{лоток}{горизонтальный}{Or-05 bl}"\],"groups":null,"productSeries":\[\]},"sortOption":"PRICE","highRating":null,"searchText":null,"isExcellentMerchant":false,"zoneId":\["Magnum_ZONE5"\],"installationId":"-1"}

- GET - https://kaspi.kz/yml/review-view/api/v1/reviews/product/182357521?baseProductCode&amp;orderCode&amp;filter=COMMENT&amp;sort=POPULARITY&amp;limit=9&amp;merchantCodes&amp;withAgg=true

а как получить картинки - не знаю

---

## Результаты проверки (30.11.2026)

Всё проверено `curl` на SKU `182357521` (1 продавец) и `106183439` (111 продавцов).
Cookies и авторизация не нужны. **Обязателен браузерный `User-Agent`**: без него kaspi.kz рвёт соединение (curl exit 56).

### SKU и город из ссылки

- SKU — последнее число в пути: `/shop/p/<slug>-182357521/` → `182357521`. Slug можно не передавать: `https://kaspi.kz/shop/p/-182357521/` тоже работает.
- Город — query-параметр `c`: `710000000` = Астана, `750000000` = Алматы. Если `c` нет, берём город по умолчанию из конфига.

### Короткие ссылки из приложения ✅

Кнопка «Поделиться» в приложении даёт ссылку вида `https://l.kaspi.kz/shop/Fo8hHtMwWVXY8aj?sessionId=...`.
Она отвечает `302 Found` с `Location` на обычную ссылку товара (с `?c=<город>`), работает и без User-Agent.
В коде — `kaspi.Client.ResolveLink`: полная ссылка разбирается без сети, короткая — чтением редиректов без скачивания страницы (до 5 переходов, только по доменам kaspi.kz).

### Цены: `POST https://kaspi.kz/yml/offer-view/offers/{sku}` ✅

Хватает минимального тела:

```json
{"cityId":"710000000","id":"182357521","limit":5,"page":0,"sortOption":"PRICE"}
```

Заголовки: `User-Agent` (браузерный), `Content-Type: application/json`, `Accept: application/json`, `Referer: https://kaspi.kz/shop/p/-{sku}/?c={cityId}`.
**`Referer` обязателен:** без него ответ 403. С ним даже несуществующий SKU отвечает 200 с пустым `offers`.

Ответ (сокращён):

```json
{
  "offers": [
    {"masterSku":"182357521","merchantId":"30464866","merchantName":"HOZ EMPIRE",
     "title":"Лоток HOZ EMPIRE Or-05 bl, металл, 34x32x24 мм, черный",
     "price":7999.0, "deliveryDuration":"TILL_2_DAYS", "kaspiDelivery":true}
  ],
  "total": 1, "offersCount": 1
}
```

- Предложения уже отсортированы по возрастанию цены (сортировка есть даже без `sortOption`), поэтому минимальная цена — это `offers[0].price`.
- `limit` можно ставить до 64 и больше. Чтобы узнать минимум, хватает `limit: 1`.
- Цены зависят от города, а число продавцов в разных городах разное (111 и 114).
- Пустой `offers` значит, что товара нет в наличии в этом городе.

### Картинки и название: HTML страницы товара ✅

`GET https://kaspi.kz/shop/p/-{sku}/?c={cityId}` (с браузерным UA) отдаёт HTML ~350 КБ.
В нём встроен JSON `BACKEND.components.item = {...};`, из которого берём:

- `card.title` — название, `card.price` — цена «по умолчанию», `card.rating`, `card.reviewsQuantity`;
- `galleryImages[]` — `{small, medium, large, location}`;
- `breadcrumbs`, `specifications`, `description`, `masterCategoryCode`.

Самый простой запасной вариант — `<meta property="og:image" content="...?format=gallery-large">`.

CDN картинок `resources.cdn-kaspi.kz` открыт и отдаёт файлы без UA:

| URL | Результат |
|---|---|
| `.../img/m/p/p87/pf0/198260931.jpg?format=gallery-small` | 200, ~13 КБ — превью для бота |
| `...?format=gallery-medium` | 200, ~200 КБ |
| `...?format=gallery-large` | 200, ~370 КБ |
| без `format` | 200, оригинал (~370 КБ) — его передаём в Apify |
| `?format=preview` / `medium` / `large` | 400 |

Путь картинки (`p87/pf0/198260931.jpg`) из SKU **не вычисляется**, поэтому страницу парсить придётся.
У некоторых картинок в `location` нет расширения (`198746621.`), но такие URL тоже открываются (200, `image/jpeg`). Бывает и `.jpeg`.
Несуществующий SKU: страница отвечает 404.

### Что проверено и не подошло

- `GET https://kaspi.kz/shop/rest/misc/product/mobile?productCode={sku}` — JSON с названием, но `galleryImages` пустой, а `cityId` игнорируется (город всегда 750000000).
- `GET https://kaspi.kz/yml/product-view/pl/results?...` — выдача каталога: `productCode` игнорирует, на повторные запросы отвечает 403 (антибот). Не использовать.

### Ограничения

- API неофициальный и может измениться без предупреждения. Парсер должен падать с понятной ошибкой и покрываться тестом на сохранённой фикстуре HTML.
- Есть антибот (видели 403 на `pl/results` и на `offers` без `Referer`). Нужны таймауты, 1–2 повтора с паузой и небольшой кэш по SKU.
