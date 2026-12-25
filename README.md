# Сервис заказов

REST API на Go 1.22+ и chi. Сервис сохраняет заказы в PostgreSQL через database/sql и lib/pq.
Список упорядочен по ID, история доступна отдельно и начинается со статуса new.

## Быстрый запуск

Нужны Docker с Compose v2 и свободные порты 8080 и 55432. Образы используют Go 1.26 и PostgreSQL 16.

```sh
git clone https://github.com/Irlirion/go-orders.git
cd go-orders
cp .env.example .env
docker compose up -d --build
docker compose ps
curl http://localhost:8080/health
```

При первом старте на пустом томе PostgreSQL применяет migrations/001_orders.up.sql.
Compose запускает API после успешной проверки БД. Команда `docker compose down` сохраняет том.
[Swagger UI](http://localhost:8080/swagger/) загружает JS и CSS с jsDelivr.
[Swagger JSON](http://localhost:8080/swagger/swagger.json) доступен локально.
[Обновление документации](docs/README.md).

### Окружение

| Переменная | Назначение |
|---|---|
| HTTP_ADDR | Адрес локального процесса, по умолчанию :8080. В Compose порт API опубликован на 127.0.0.1:8080. |
| DATABASE_URL | Обязательный URL PostgreSQL. Для локального запуска используется localhost:55432, внутри Compose — db:5432. |
| POSTGRES_PASSWORD | Пароль пользователя orders при инициализации тома. Compose подставляет его в URL API. |
| TEST_DATABASE_URL | URL отдельной БД orders_test для интеграционных тестов. |

Значения .env.example предназначены только для локального демо. При смене пароля до первого запуска обновите также DATABASE_URL. Для удалённой базы используйте TLS.

### Запуск из исходников

Из корня проекта с подготовленным .env запустите только БД. Если API уже работает в Compose, сначала остановите его командой `docker compose stop api`.

```sh
docker compose up -d --wait db
set -a
. ./.env
set +a
go mod download
make run
```

Для отдельной пустой базы укажите её DATABASE_URL и выполните миграцию через psql.
На уже инициализированном томе Compose повторно применять 001 не нужно.

```sh
psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -f migrations/001_orders.up.sql
```

Откат удаляет таблицы и данные сервиса. Выполняйте только на одноразовой БД.

```sh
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
docker compose restart api
docker compose logs api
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

## Архитектура

```text
HTTP request → handler → service → repository → PostgreSQL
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

Контекст запроса проходит от r.Context() через сервис до BeginTx и SQL-запросов.
При запуске PingContext проверяет соединение за 5 секунд. Пул допускает 20 открытых и 5 простаивающих соединений.
При SIGINT или SIGTERM сервер прекращает приём запросов, ждёт активные до 10 секунд, затем закрывает оставшиеся соединения и пул БД.

## Логи

Сервер пишет JSON через slog в stdout. Для каждого запроса фиксируются method, path, status,
duration и request_id. Идентификатор также возвращается в X-Request-ID.
При панике до отправки ответа middleware записывает причину в лог и возвращает безопасную ошибку 500.
