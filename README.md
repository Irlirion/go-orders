# Сервис заказов

HTTP-шлюз на Go и chi обслуживает исходный REST API заказов, каталог и личные корзины.
Три внутренних сервиса работают по gRPC. Заказы и корзины хранятся в отдельных PostgreSQL 16.

## Быстрый запуск

Нужны Docker с Compose v2 и свободные порты 8080 и 55432. Образ собирается на Go 1.26.
Для локальной разработки нужен Go 1.24+ с поддержкой версий зависимостей из go.mod.

```sh
git clone https://github.com/Irlirion/go-orders.git
cd go-orders
cp .env.example .env
docker compose up --build --wait
docker compose ps
curl http://localhost:8080/health
```

Дождитесь статуса healthy у всех шести контейнеров. PostgreSQL выполняет миграции при первом старте на пустых томах. Команда `docker compose down` сохраняет данные.
`GET /health` проверяет доступность HTTP-шлюза. Compose отдельно проверяет gRPC Health и подключение к обеим БД.

[Swagger UI](http://localhost:8080/swagger/) загружает JS и CSS с jsDelivr.
[Swagger JSON](http://localhost:8080/swagger/swagger.json) доступен локально.
[Обновление документации](docs/README.md).

### Обновление с версии, где была только база заказов

Если уже есть том с применённой 001_orders, добавьте строки DEMO_USERS и JWT_SECRET из .env.example в свой .env. Один раз примените 002 без удаления данных.

```sh
docker compose up -d --wait db
docker compose exec -T db psql -U orders -d orders -v ON_ERROR_STOP=1 < migrations/002_checkout.up.sql
docker compose up --build --wait
```

## Архитектура и границы сервисов

```mermaid
flowchart LR
    Client[HTTP клиент] -->|REST + JSON| API[Шлюз]
    API -->|gRPC| Orders[Заказы]
    API -->|gRPC| Cart[Корзина]
    API -->|gRPC| Catalog[Каталог]
    Cart -->|List и Get| Catalog
    Cart -->|Create| Orders
    Orders --> DB[(БД заказов)]
    Cart --> CDB[(БД корзин)]
```

| Процесс | Ответственность и причина выделения |
|---|---|
| [api](cmd/api) | Один внешний HTTP-контракт. Шлюз проверяет JWT, извлекает владельца из sub и преобразует ошибки gRPC в HTTP. Подключений к БД у него нет. |
| [catalog](internal/catalog) | Единый источник названий и цен. В демо ассортимент состоит из трёх товаров для чтения. Его можно менять независимо от уже созданных заказов. |
| [cart](internal/cart) | Хранит изменяемый набор ID и количеств для каждого пользователя. Получает актуальные цены из каталога и передаёт снимок позиций в Orders.Create. |
| [orders](cmd/orders) | Фиксирует цены и итог на момент создания, проверяет переходы статусов и хранит историю. После создания заказа чтение не зависит от каталога и корзины. |

При оформлении сервис корзины блокирует строку владельца через SELECT FOR UPDATE. После успешного Orders.Create он удаляет корзину и фиксирует локальную транзакцию. Параллельное оформление пустой корзины получит 409.
У каждой версии корзины свой UUID. Если заказ уже записан, а ответ потерян, повтор с той же версией вернёт тот же заказ благодаря UNIQUE по checkout_key. Изменение состава создаёт новую версию. У двух БД отдельные транзакции, поэтому после сетевой ошибки повторяйте оформление до редактирования корзины.

## Проверка расширений

Публичные маршруты заказов сохранены по контракту КР №1. Каталог тоже открыт. JWT требуется для всех операций с корзиной, включая оформление. В Swagger нажмите Authorize и вставьте `Bearer <access_token>` целиком. Пример для bash/zsh использует Python 3 для извлечения токена.

```sh
api=http://localhost:8080/api/v1
curl "$api/catalog"
curl "$api/catalog/1"
curl -i "$api/cart"
token=$(curl -fsS "$api/auth/login" -H 'Content-Type: application/json' \
  -d '{"username":"alice","password":"alice-demo"}' | python3 -c 'import json,sys; print(json.load(sys.stdin)["access_token"])')
auth="Authorization: Bearer $token"
curl -i -X PUT "$api/cart/items/1" -H "$auth" -H 'Content-Type: application/json' -d '{"quantity":2}'
curl "$api/cart" -H "$auth"
curl -i -X POST "$api/cart/checkout" -H "$auth"
curl "$api/cart" -H "$auth"
curl -i -X POST "$api/cart/checkout" -H "$auth"
docker compose logs --tail=15 api cart catalog orders
```

На пустой корзине ожидайте 401 без токена, 204 после PUT, две клавиатуры на сумму 300000 при чтении, 201 при оформлении и 409 при повторе. В логах видны полные имена gRPC-методов и коды ответа.
PUT задаёт количество от 0 до 1000, ноль удаляет позицию. DELETE /api/v1/cart очищает корзину.
Для проверки изоляции войдите как bob с паролем bob-demo, пока у alice есть товары.

### Proto-контракты

[orders.proto](proto/shop/v1/orders.proto), [catalog.proto](proto/shop/v1/catalog.proto) и [cart.proto](proto/shop/v1/cart.proto) описывают сообщения и RPC в пакете shop.v1.
[Сгенерированные клиенты и серверные интерфейсы](internal/gen/shop/v1) включены в Git. Для повторной генерации установите protoc (проверено с 29.3) и выполните команды ниже.

```sh
go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.11
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.6.1
export PATH="$(go env GOPATH)/bin:$PATH"
make proto
git diff --exit-code -- internal/gen
```

### Окружение

| Переменная | Назначение |
|---|---|
| HTTP_ADDR | Шлюз слушает :8080. Compose публикует его на 127.0.0.1:8080. |
| GRPC_ADDR | Адрес каждого gRPC-сервера. В Compose каждый слушает :50051 в своём контейнере. |
| ORDERS_ADDR, CATALOG_ADDR, CART_ADDR | Адреса для gRPC-клиентов. Локально по умолчанию 127.0.0.1 с портами 50051, 50052, 50053 соответственно. |
| DATABASE_URL | Свой URL PostgreSQL у orders и cart. В .env.example указан URL базы заказов с хоста. |
| POSTGRES_PASSWORD | Пароль для инициализации локальных БД. Compose подставляет его в URL сервисов. |
| DEMO_USERS | JSON-объект с парами логин и пароль для локального демо. |
| JWT_SECRET | Ключ HS256 от 32 байт. При пустом значении шлюз создаёт случайный ключ при старте, после перезапуска потребуется войти заново. Токен действует 15 минут. |
| TEST_DATABASE_URL | URL отдельной БД orders_test для интеграционных тестов. |
| SHOP_E2E | Значение 1 включает сквозные тесты на localhost:8080. |

Конфигурация предназначена для локальной защиты. Демо-пароли общедоступны, соединения внутри Compose работают без TLS, исходный API показывает все заказы. Не публикуйте этот стенд в интернете. В Git хранится только .env.example.

### Запуск из исходников и миграции

Для запуска без Docker подготовьте две пустые базы PostgreSQL 16. Задайте DATABASE_URL для заказов, CART_DATABASE_URL для корзины и экспортируйте DEMO_USERS из .env.example. CART_DATABASE_URL здесь служит переменной оболочки. При старте через Compose на свежих томах эти команды не нужны.

```sh
go mod download
psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -f migrations/001_orders.up.sql
psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -f migrations/002_checkout.up.sql
psql "$CART_DATABASE_URL" -v ON_ERROR_STOP=1 -f migrations/cart/001_cart.up.sql
```

Запустите каждую команду в отдельном терминале с теми же переменными окружения.

```sh
go run ./cmd/catalog
go run ./cmd/orders
DATABASE_URL="$CART_DATABASE_URL" go run ./cmd/cart
make run
```

Откат удаляет таблицы и данные сервиса. Выполняйте только на одноразовых БД.

```sh
psql "$CART_DATABASE_URL" -v ON_ERROR_STOP=1 -f migrations/cart/001_cart.down.sql
psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -f migrations/002_checkout.down.sql
psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -f migrations/001_orders.down.sql
```

## Демонстрация

Укажите ID из ответа POST. Сумма должна быть 300000. Последняя попытка отмены вернёт 409.
История до и после перезапуска останется new → processing → completed.

```sh
base=http://localhost:8080
orders="$base/api/v1/orders"
curl -i "$orders" -H 'Content-Type: application/json' -d '{"items":[{"name":"Keyboard","quantity":2,"price":150000}]}'
id=1 # замените на полученный ID
curl "$orders"
curl "$orders/$id"
for status in processing completed cancelled; do
  curl -i -X PATCH "$orders/$id/status" -H 'Content-Type: application/json' -d "{\"status\":\"$status\"}"
done
curl "$orders/$id/history"
docker compose restart orders api
docker compose up --wait
docker compose logs --tail=10 orders api
curl "$orders/$id"
curl "$orders/$id/history"
```

## Проверки

Модульные и HTTP-тесты работают без БД. Для интеграционных тестов запустите db через Compose и один раз создайте отдельную базу. В примере используется пароль из .env.example.

```sh
docker compose exec db createdb -U orders orders_test
export TEST_DATABASE_URL='postgres://orders:local_demo_only@localhost:55432/orders_test?sslmode=disable'
go test -count=1 ./...
go test -race -count=1 ./...
go test -cover ./internal/service
go vet ./...
go build ./...
```

Для сквозных тестов используйте отдельный демостенд с .env.example и запущенным Compose. Тесты очищают корзины alice и bob и создают заказы.

```sh
SHOP_E2E=1 go test -race -count=1 -v ./tests
```

- TestTokens проверяет срок действия, подпись, алгоритм и аудиторию JWT.
- TestShop проверяет авторизацию, изоляцию корзин, защиту цены и оформление. TestConcurrentCheckout проверяет одновременные запросы.
- TestTransitions проверяет все пары статусов, включая неизвестный целевой статус.
- TestOrderAPI проверяет маршруты, HTTP-коды, JSON и идентификаторы запросов.
- TestPostgres создаёт временную схему в orders_test, применяет up/down/up, проверяет чтение, конфликт записей и отмену контекста. Ограничение CHECK имитирует сбой записи истории после изменения заказа. Тест проверяет откат и удаляет временную схему. Без TEST_DATABASE_URL он пропускается.

## Модель данных

### Позиция заказа

```json
{
  "name": "Keyboard",
  "quantity": 1,
  "price": 500000
}
```

`price` хранится целым числом в минимальных денежных единицах, например в копейках.

### Заказ

Заказ содержит:

- уникальный идентификатор;
- непустой список позиций;
- рассчитанную итоговую стоимость;
- текущий статус;
- дату создания;
- историю статусов.

### Статусы и переходы

Допустимые статусы:

- `new`;
- `processing`;
- `completed`;
- `cancelled`.

Новый заказ автоматически получает статус `new`. Допустимы только переходы:

- `new → processing`;
- `new → cancelled`;
- `processing → completed`;
- `processing → cancelled`.

Статусы `completed` и `cancelled` являются конечными.

## Валидация

При создании заказа необходимо проверить:

- наличие хотя бы одной позиции;
- непустое название каждого товара;
- `quantity > 0`;
- `price > 0`.

Итоговая стоимость рассчитывается как сумма `price × quantity` по всем позициям.

## Обязательные эндпоинты

| Метод | Путь | Назначение | Успешный код |
|---|---|---|---:|
| GET | `/health` | Проверка доступности сервиса | 200 |
| POST | `/api/v1/orders` | Создание заказа | 201 |
| GET | `/api/v1/orders` | Получение списка заказов | 200 |
| GET | `/api/v1/orders/{id}` | Получение заказа | 200 |
| PATCH | `/api/v1/orders/{id}/status` | Изменение статуса | 200 |
| GET | `/api/v1/orders/{id}/history` | Получение истории статусов | 200 |

Пример создания заказа:

```json
{
  "items": [
    {
      "name": "Keyboard",
      "quantity": 1,
      "price": 500000
    }
  ]
}
```

Пример изменения статуса:

```json
{
  "status": "processing"
}
```

## Ошибки и HTTP-коды

| Ситуация | Код |
|---|---:|
| Некорректный JSON или невалидные данные | 400 Bad Request |
| Заказ не найден | 404 Not Found |
| Недопустимый переход статуса | 409 Conflict |
| Неожиданная внутренняя ошибка | 500 Internal Server Error |

Единый формат ответа:

```json
{
  "error": "status transition is not allowed",
  "code": "INVALID_STATUS_TRANSITION"
}
```

Внутренние детали ошибок не должны возвращаться клиенту. Для неподдерживаемого метода chi возвращает 405 с заголовком Allow и пустым телом.

## Путь запроса заказа

```text
HTTP request → handler → gRPC → service → repository → PostgreSQL
```

- `handler` читает HTTP-запрос, валидирует его формат, вызывает сервис и преобразует результат в HTTP-ответ;
- `service` содержит бизнес-правила и не зависит от конкретного хранилища;
- `repository` хранит и возвращает данные;
- зависимости передаются через конструкторы и интерфейсы.

### Данные и транзакции

В orders хранится текущий статус и итоговая сумма. Внешние ключи order_items и order_history ссылаются на orders.id.
Составной ключ (order_id, position) сохраняет порядок позиций. Индекс истории (order_id, id) помогает читать события одного заказа по порядку даже при одинаковом времени.
CHECK запрещает неположительные цены и количества. Сервис отклоняет переполнение int64 при расчёте суммы.

Создание заказа, вставка позиций и первой записи истории выполняются в одной транзакции.
При PATCH сервис проверяет переход. Репозиторий обновляет строку по ID и ожидаемому старому статусу и добавляет событие в той же транзакции.
Если другой запрос уже изменил статус, UPDATE затронет ноль строк, клиент получит 409. Ошибка до Commit приводит к Rollback.

Шлюз ограничивает время запроса 8 секундами. Дедлайн и отмена r.Context() передаются через gRPC в контекст сервиса, затем в BeginTx и SQL-запросы.
При запуске PingContext проверяет соединение за 5 секунд. Пул допускает 20 открытых и 5 простаивающих соединений.
При SIGINT или SIGTERM сервер прекращает приём запросов, ждёт активные до 10 секунд, затем закрывает оставшиеся соединения и пул БД.

## Логи

Сервер пишет JSON через slog в stdout. Для каждого запроса фиксируются method, path, status,
duration и request_id. Идентификатор также возвращается в X-Request-ID.
При панике до отправки ответа middleware записывает причину в лог и возвращает безопасную ошибку 500.
