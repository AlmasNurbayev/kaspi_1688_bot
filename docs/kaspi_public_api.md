Получить картинки и цены Kaspi - ручки
<br>

- POST https://kaspi.kz/yml/offer-view/offers
  тело - {"cityId":"710000000","entries":\[{"sku":"182357521","merchantId":"30464866"},{"sku":"182357521","merchantId":"30464866"}\],"options":\["PRICE"\],"zoneId":\["Magnum_ZONE5"\]}
  ответ -

- POST https://kaspi.kz/yml/offer-view/offers/182357521
  тело - {"cityId":"710000000","id":"182357521","merchantUID":\[\],"limit":5,"page":0,"product":{"brand":"HOZ EMPIRE","categoryCodes":\["Paper trays","Office supplies","Office and school supplies","Categories"\],"baseProductCodes":\["\[Master - Paper trays\]\[hoz-empire\]{лоток}{горизонтальный}{Or-05 bl}"\],"groups":null,"productSeries":\[\]},"sortOption":"PRICE","highRating":null,"searchText":null,"isExcellentMerchant":false,"zoneId":\["Magnum_ZONE5"\],"installationId":"-1"}

- GET - https://kaspi.kz/yml/review-view/api/v1/reviews/product/182357521?baseProductCode&amp;orderCode&amp;filter=COMMENT&amp;sort=POPULARITY&amp;limit=9&amp;merchantCodes&amp;withAgg=true

а как получить картинки - не знаю
