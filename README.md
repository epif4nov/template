# TripGo — сервис поездок

Учебный проект курса **«Разработка микросервисов на Go»**. В одном репозитории выполняются пять последовательных лабораторных работ. Текущая ветка — `homework/04`: gRPC и асинхронное взаимодействие через Kafka поверх лабораторных работ № 1–3.

## Реализовано в лабораторной работе № 1

- HTTP-сервер на `net/http` и `chi` с таймаутами и корректной остановкой по `SIGINT` / `SIGTERM`.
- HTTP API, типы и интерфейсы которого генерируются из OpenAPI с помощью `oapi-codegen`.
- PostgreSQL через `pgxpool`, SQL-запросы через `squirrel` с параметрами `$1`, `$2` и т. д.
- Миграции `goose` для таблиц `trips` и `trip_status_history`.
- Создание и завершение поездки вместе с записью переходов статуса в одной транзакции.
- Проверка входных данных и ошибки API в формате `application/problem+json`.
- Интеграционные тесты жизненного цикла, отката транзакций и конкурентных запросов.

## Требования

- Go **1.27.1+** (HW04 проверялась с Go 1.27.4).
- Docker Desktop с включённой интеграцией WSL 2 (при запуске в WSL).
- Установленная утилита `tripgoctl` и доступный Docker daemon.
- `make` и Bash; для ручных HTTP-проверок — `curl`, для демонстрационного сценария — `jq`.

Локальную инфраструктуру предоставляет [`tripgoctl`](https://github.com/course-go-autumn-2026/course-infra). Для четвёртой работы окружение включает PostgreSQL, observability, Push Service и Redpanda.

## Запуск из чистого клона

```bash
git clone https://github.com/epif4nov/template.git
cd template
git switch homework/04

# Первоначальная настройка кластера (один раз на машине)
tripgoctl cluster start

# Запуск окружения и получение актуальных адресов
tripgoctl environment start
tripgoctl connect

# В результате создаётся локальный .env. Он не коммитится.
make migrate
make run
```

Сервис по умолчанию слушает `:8080` (значение `HTTP_ADDR` из `.env`). Во время работы `make run` терминал занят сервером; HTTP-запросы отправляются из другого терминала. Остановка — `Ctrl+C`.

Для повторного запуска после настройки кластера достаточно запустить окружение, применить миграции и выполнить `make run`. Если PostgreSQL недоступен при старте, приложение завершится с ошибкой.

### Переменные окружения

Все параметры приложения читаются из окружения. `tripgoctl environment start` формирует `.env` с адресом локальной базы; названия остальных переменных приведены в `.env.example`.

| Переменная | Назначение |
|---|---|
| `HTTP_ADDR` | Адрес HTTP-сервера |
| `HTTP_READ_TIMEOUT`, `HTTP_READ_HEADER_TIMEOUT`, `HTTP_WRITE_TIMEOUT`, `HTTP_IDLE_TIMEOUT` | Таймауты HTTP-сервера |
| `DATABASE_URL` | Строка подключения к PostgreSQL |
| `DATABASE_MAX_CONNS`, `DATABASE_MIN_CONNS` | Границы размера пула подключений |
| `DATABASE_MAX_CONN_LIFETIME` | Максимальное время жизни подключения |
| `DATABASE_CONNECT_TIMEOUT` | Таймаут подключения к БД |
| `DATABASE_QUERY_TIMEOUT` | Таймаут операций с БД и транзакций |
| `SHUTDOWN_TIMEOUT` | Время, отведённое на остановку сервера |
| `LOG_LEVEL` | Уровень логирования |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | URL OTLP Collector из tripgoctl connect |
| `OTEL_EXPORTER_OTLP_PROTOCOL` | http/protobuf или grpc |
| `OTEL_TRACES_SAMPLER` | Политика сэмплирования, например parentbased_always_on |
| `OTEL_TRACES_SAMPLER_ARG` | Доля для traceidratio/parentbased_traceidratio, читает SDK |

Обязательные переменные проверяются при запуске. Реальные пароли и адреса из локального `.env` в Git не добавляются.

## HTTP API

| Метод | Путь | Успешный ответ |
|---|---|---|
| `GET` | `/health` | `200` — процесс работает (без запроса к БД) |
| `GET` | `/ready` | `200` — PostgreSQL доступен; при недоступности — `503` |
| `POST` | `/api/v1/trips` | `201` — поездка создана, возвращаются JSON и заголовок `Location` |
| `GET` | `/api/v1/trips/{tripId}` | `200` — данные поездки |
| `POST` | `/api/v1/trips/{tripId}/finish` | `200` — поездка завершена |

Пример создания поездки:

```bash
curl -i -X POST http://localhost:8080/api/v1/trips \
  -H 'Content-Type: application/json' \
  -d '{
    "user_id":"5cb72c04-7650-45c9-a79b-bcdba0631e0c",
    "driver_id":"8860b315-ec86-42eb-a17c-7c163d721ff5",
    "start_point":{"latitude":59.9398,"longitude":30.3146},
    "end_point":{"latitude":59.9290,"longitude":30.3626},
    "price":1450
  }'
```

В ответе `201 Created` содержатся UUID и статус `active`. Далее UUID поездки можно использовать для `GET` и `POST /finish`.

Типовые ошибки: `400 invalid_request` (неверный JSON, UUID, координаты или цена), `404 trip_not_found`, `409 driver_busy` (у водителя уже есть активная поездка), `409 trip_completed` (повторное завершение), `500 internal_error`. Ошибки возвращаются с `Content-Type: application/problem+json`.

## Работа с базой данных

```bash
make migrate         # применить миграции
make migrate-status  # узнать состояние
make migrate-down    # откатить последнюю миграцию
```

**Внимание:** откат таблиц удаляет данные. Проверять полный цикл `up`/`down` следует на отдельной временной базе, а не на окружении с нужными данными.

## Генерация, сборка и тестирование

```bash
make generate        # OpenAPI, Protobuf, gRPC и gomock
make build           # go build ./...
make test            # unit-тесты с -race -count=2 и покрытие domain/usecase
make lint            # установленный golangci-lint v2
```

Unit-тесты не требуют PostgreSQL и локального `.env`. Моки генерируются закреплённым в `go.mod` инструментом `go.uber.org/mock/mockgen`:

```bash
go generate -x ./internal/usecase/trip/... ./internal/http/trip/...
go test -race -count=2 ./...
go test -cover ./internal/domain/... ./internal/usecase/...
```

Интеграционные тесты отделены тегом `integration`. Требуется доступная PostgreSQL с применёнными миграциями:

```bash
tripgoctl environment start
tripgoctl connect
make migrate
make test-integration
```

`make test-integration` загружает `.env`, если он есть, и запускает тесты с `-race -count=2 -tags=integration`. Если `DATABASE_URL` не задана или база недоступна, тесты завершаются ошибкой, а не пропускаются. Проверяются жизненный цикл поездки через новые usecase, откат при ошибке истории, конкурентное создание и завершение, вложенные транзакции и откат при панике. Все тесты используют собственные UUID и убирают созданные данные.

Для `make lint` нужен установленный `golangci-lint` v2, собранный с поддержкой версии Go проекта. Правила зависимостей запрещают инфраструктуру и OpenAPI в бизнес-слоях, а репозитории и инфраструктуру — в HTTP-слое.

## Принятые технические решения

**Уровень изоляции — `READ COMMITTED`.** Это стандартный уровень PostgreSQL, достаточный для данной реализации при использовании ограничений БД и условного обновления. Он не требует сериализации всех транзакций и не заменяет механизмы защиты от гонок.

**Менеджер транзакций.** Интерфейс `TxManager` предоставляет `Do(ctx, fn)`. Менеджер начинает транзакцию и записывает её в `context.Context`; репозиторий использует транзакцию из контекста либо пул, если транзакции нет. При успехе выполняется `COMMIT`, при ошибке или панике — `ROLLBACK`. Вложенный `Do` использует существующую транзакцию. Бизнес-логика не передаёт объекты `pgx.Tx` напрямую.

**Атомарное создание.** `INSERT` в `trips` и `INSERT` в `trip_status_history` выполняются внутри одного `Do`. Ошибка второго запроса откатывает оба изменения.

**Один водитель — одна активная поездка.** Частичный уникальный индекс `trips_active_driver_idx` по `driver_id WHERE status = 'active'` предотвращает нарушение правила даже при параллельных запросах. Ошибка PostgreSQL `23505` для этого индекса переводится в `409 driver_busy`.

**Безопасное завершение.** `UPDATE` меняет статус только для строки с `status = 'active'`. Если затронуто ноль строк, репозиторий различает отсутствие поездки и уже завершённую поездку. Таким образом, два конкурентных завершения не перезаписывают `finished_at`.

## Архитектура

```text
cmd/trip-service/                   конфигурация, запуск, сигналы, shutdown
internal/container/                 создание и связывание конкретных зависимостей
internal/config/                    конфигурация из env
internal/domain/trip/               закрытая модель, инварианты, переходы и ошибки
internal/usecase/trip/{create,get,finish}/
                                    бизнес-операции и контракты зависимостей
internal/http/trip/{create,get,finish}/
                                    HTTP-обработчики и контракты usecase
internal/http/domainerror/          единый перевод ошибок в api.Problem
internal/http/response/             JSON, валидация тела и преобразование ответа
internal/repository/trip/           SQL и адаптация данных PostgreSQL в домен
internal/infra/postgres/transaction/ менеджер транзакций и выбор исполнителя
internal/generated/                 сгенерированный HTTP-код
contracts/openapi/                  неизменяемый контракт
migrations/                         существующие миграции goose
```

Зависимости направлены внутрь: **HTTP → интерфейс usecase → домен**. Репозиторий реализует интерфейсы, объявленные потребителями в `contract.go`; usecase не импортируют SQL, pgx, HTTP или OpenAPI. Контейнер создаёт пул, менеджер транзакций, репозиторий, usecase, обработчики и маршрутизатор. Проверка `/ready` использует интерфейс `Ping`, `/health` не обращается к базе.

`get` запрашивает поездку по UUID и возвращает доменную модель. `finish` читает поездку внутри транзакции, вызывает доменный `Finish` с подменяемым временем, выполняет условный UPDATE и записывает историю только после успешного обновления. Проигравший конкурентный запрос получает `ErrTripCompleted`; история и `finished_at` не перезаписываются. При ошибке истории или коммита результат операции не возвращается как успешный.

Поля доменной модели закрыты. `Restore` восстанавливает сохранённую идентичность и проверяет статус, координаты, цену и согласованность времён; геттер времени завершения возвращает копию. SQL-структура `repository.Trip` используется только адаптером хранения и интеграционными фикстурами. Отдельный пакет `model` не нужен: между бизнес-слоями передаётся доменная модель, на вход создания — `create.Input`.

Общий пакет `http/response` содержит только сериализацию, проверку JSON и преобразование в OpenAPI. Это небольшое дополнение к структуре задания исключает дублирование между тремя обработчиками. Старый `internal/service` удалён: все HTTP-операции выполняют новые usecase. В интеграционных тестах остался небольшой тестовый адаптер для сохранения прежних сценариев; собственной бизнес-логики в нём нет.

Доменные ошибки объявлены в домене, `%w` сохраняет их идентичность при оборачивании. Только `http/domainerror` сопоставляет ошибки с HTTP-кодами и безопасными сообщениями. Ошибки БД логируются на границе HTTP, их текст не попадает в ответ клиенту.

## Сдача работы и материалы курса

Каждая работа выполняется в отдельной ветке `homework/NN`; для проверки создаётся **Pull Request в `main` своего форка**. До завершения ревью PR не сливается. По актуальному сообщению преподавателя отдельную ссылку на PR отправлять не нужно — ревьюер найдёт его в форке.

- [Задание № 2](https://github.com/course-go-autumn-2026/course/tree/main/homework/tasks/02-architecture-and-observability)
- [Задание № 1 и критерии оценки](https://github.com/course-go-autumn-2026/course/tree/main/homework/tasks/01-http-and-postgres)
- [Общие требования](https://github.com/course-go-autumn-2026/course/blob/main/homework/docs/conventions.md)
- [Инструкция по окружению](https://github.com/course-go-autumn-2026/course/blob/main/homework/docs/getting-started.md)
- [Оценивание и порядок сдачи](https://github.com/course-go-autumn-2026/course/blob/main/homework/docs/grading.md)
- [Инфраструктура `tripgoctl`](https://github.com/course-go-autumn-2026/course-infra)

При дальнейших лабораторных работа развивается в том же репозитории, без переписывания сервиса с нуля.

## Observability (лабораторная № 2)

Сервис отправляет трейсы и метрики по OTLP. Обязательны
`OTEL_EXPORTER_OTLP_ENDPOINT`, `OTEL_EXPORTER_OTLP_PROTOCOL` (`http/protobuf`
или `grpc`) и `OTEL_TRACES_SAMPLER`; пример — `parentbased_always_on`.
Для ratio-сэмплирования SDK также читает `OTEL_TRACES_SAMPLER_ARG`.
Адреса берите из `tripgoctl connect` и локального окружения. `make run` сначала загружает значения из `.env.example`, затем локальные переопределения из `.env`: это сохраняет совместимость с окружением, в котором ещё нет HTTP-таймаутов.

Ресурс: `service.name=trip-service`, `service.namespace=tripgo`,
`deployment.environment=local`; `service.version` передаётся через
`make build VERSION=...` / `make run VERSION=...` (по умолчанию Git describe,
при прямом `go run` — `dev`).
Экспорт асинхронный: недоступный Collector не блокирует бизнес-запросы.
HTTP shutdown и завершение провайдеров используют общий дедлайн
`SHUTDOWN_TIMEOUT`.

[HTTP middleware](internal/http/middleware/middleware.go) выполняются в порядке
Recover → Tracing → Logging → Metrics → chi.
Предварительный Match в отдельном chi-контексте даёт шаблон для active requests
до входа в обработчик; после маршрутизации Tracing читает окончательный
RoutePattern. Неизвестные маршруты используют `unmatched`, нестандартные методы
в метриках и именах спанов — `_OTHER`. Ответ буферизуется до выхода из цепочки:
при панике даже частично сформированный JSON заменяется безопасным Problem 500.
Это рассчитано на текущие JSON-ручки, без streaming.

[Телеметрия](internal/infra/telemetry/) содержит SDK, JSON slog handler с
trace_id/span_id (пустые вне спана), декораторы usecase и pgx tracer.
Декораторы считают и логируют создание/завершение только после успешного возврата
usecase, включая commit. Домен и usecase не импортируют OTel.
otelpgx подключён к ConnConfig пула и работает также внутри транзакций.
Его DB-гистограмма отключена: единая гистограмма на том же уровне tracer
добавляет operation, collection и error.type. SQL-параметры и текст запросов
в спаны не записываются; имена таблиц ограничены известной схемой.

Реализованы пять обязательных метрик: `http.server.request.duration` и
`db.client.operation.duration` в секундах, `http.server.active_requests`
(UpDownCounter), `tripgo.trips.created` и `tripgo.trips.completed` (Counter).
Дублирующие HTTP-метрики otelhttp отключены. Метрика `tripgo.trips.active` читает актуальное количество активных поездок из PostgreSQL.

Установка проверенной версии линтера в пользовательский каталог:

```bash
GOBIN="$HOME/.local/bin" go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0
make lint
```

Makefile добавляет этот каталог в PATH. Все обязательные линтеры и depguard
сохранены. `make generate` обновляет также моки декораторов телеметрии.

Unit-тесты проверяют шаблоны маршрутов, W3C-контекст, статусы/паники, метрики,
корреляцию логов и HTTP при недоступном OTLP для обоих протоколов.
`make test-integration` дополнительно проверяет связанные HTTP/DB-спаны
реального создания поездки, включая BEGIN, оба INSERT и COMMIT.

Для ручной проверки после `make run` создайте и завершите поездку:
найдите trace_id из JSON-лога в Jaeger, проверьте вложенные запросы к обеим
таблицам и шаблоны маршрутов. В Grafana/Prometheus найдите
`http_server_request_duration_seconds`, `http_server_active_requests`,
`db_client_operation_duration_seconds`, `tripgo_trips_created` и
`tripgo_trips_completed` (экспортер может добавлять суффиксы единиц/`_total`).
Снимки экрана для сдачи делаются с реальных интерфейсов Jaeger/Grafana.

## Демонстрация и результаты финальной проверки HW02

Протокол реального запуска, покрытие и ограничения: [docs/homework02-verification.md](docs/homework02-verification.md).
Готовое описание будущего PR: [docs/homework02-pr.md](docs/homework02-pr.md).
Короткая памятка по фактическому коду: [docs/homework02-defense.md](docs/homework02-defense.md).

### Установка Go-зависимостей и инструменты демонстрации

После установки Go, tripgoctl, Docker и make:

```bash
go mod download
# В Ubuntu jq нужен только для воспроизводимого curl-сценария:
sudo apt-get install jq
# Инструменты генерации/goose закреплены в go.mod и вызываются через go tool.
# golangci-lint устанавливается командой выше.
```

[Сценарий curl](docs/homework02-demo.sh) требует Bash, curl и jq, при каждом запуске
выбирает новые UUID водителя/пользователя и оставляет созданную поездку завершённой:

```bash
tripgoctl environment start
tripgoctl connect
make migrate
make run
# В другом терминале:
bash docs/homework02-demo.sh
# Для другого HTTP-адреса:
BASE_URL=http://localhost:8080 bash docs/homework02-demo.sh
```

Проверяются 200 /health и /ready, 201 + Location создания, 200 получения/finish,
409 driver_busy/trip_completed, 404 отсутствующей поездки, 400 неверных
JSON/UUID/цены/координат. Доменная ValidationError несёт Field/Reason и сохраняет
errors.Is(ErrInvalidTrip); единый mapper отдаёт безопасную причину в Problem.detail.

### Jaeger и Grafana

1. В stdout сервиса найдите запись request handled со status=201 и её trace_id.
2. Откройте Jaeger по URL из connect, выберите trip-service или вставьте trace_id
   в Lookup by Trace ID. В создании должны быть BEGIN, INSERT для trips,
   INSERT для trip_status_history и COMMIT. При первом выполнении SQL также видны
   вложенные prepare-спаны.
3. Откройте Grafana → Explore → источник Prometheus → Code. Запускайте следующие
   выражения отдельными запросами A–E (они также работают в Prometheus):

```promql
http_server_request_duration_seconds_count
http_server_active_requests
db_client_operation_duration_seconds_count
tripgo_trips_created_total
tripgo_trips_completed_total
```

Для p95 HTTP по маршрутам:

```promql
histogram_quantile(0.95, sum by (le, http_route) (rate(http_server_request_duration_seconds_bucket[5m])))
```

Метрики экспортируются периодически: по умолчанию SDK раз в 60 секунд,
Prometheus делает scrape раз в 5 секунд. После первого curl дождитесь экспорта,
затем обновите Explore. После одного сценария в новом процессе created=1,
completed=1; ошибочные повторения счётчики не увеличивают. Active requests после
ответов возвращается к 0. У HTTP-меток должны быть шаблоны с {tripId}, UUID в
labels недопустимы. Счётчики процесса сбрасываются после его перезапуска.

Дополнительные OTel-параметры читаются SDK напрямую: OTEL_METRIC_EXPORT_INTERVAL
(миллисекунды), OTEL_EXPORTER_OTLP_TIMEOUT, OTEL_BSP_SCHEDULE_DELAY и
OTEL_BSP_EXPORT_TIMEOUT. Для обычного запуска достаточно параметров из
[.env.example](.env.example) и локального файла окружения; при проверке использовались
стандартные интервалы.

Реальные снимки: [Jaeger](docs/screenshots/jaeger-create-trip.png),
[бизнес-метрики Grafana](docs/screenshots/grafana-business-metrics.png),
[HTTP/DB/active requests в Grafana](docs/screenshots/grafana-http-db-metrics.png).
Это данные настоящих запросов, не имитации.

В финальном прогоне: генерация, lint (0 issues), unit/integration с -race -count=2,
go build и diff --check прошли. Покрытие domain/trip — 97,8%, каждого usecase —
100%. API работал при реально остановленном Collector; PostgreSQL оставался
доступен. Штатный SIGTERM завершил бинарник с кодом 0, закрыл HTTP и снизил
число его PostgreSQL-сессий с 3 до 0; экспорт при shutdown завершился без ошибок.
Результат относится к прогону 28.10.2026; повторить команды перед своей сдачей.
## Опрос устаревших поездок

Лабораторная работа № 3 добавляет маршрут поездки и фоновый запрос координаты у водителя. Поток обработки: **сканер → ограниченная очередь → фиксированный пул воркеров → Push Service**. Сканер на каждом тике одним SQL-запросом получает активные поездки, для которых `COALESCE(last_position_at, started_at) < now() - POSITION_STALE_AFTER`. Результат отсортирован по времени последней координаты и `id`. Индекс `trips_active_stale_lookup_idx` создан отдельной миграцией без транзакции через `CREATE INDEX CONCURRENTLY`.

| Переменная | Значение в `.env.example` | Назначение |
|---|---:|---|
| `POSITION_CHECK_INTERVAL` | `30s` | Период опроса и минимальная пауза между повторными запросами по поездке |
| `POSITION_STALE_AFTER` | `60s` | Время без координат до запроса |
| `POSITION_WORKERS` | `4` | Число постоянных воркеров |
| `POSITION_QUEUE_SIZE` | `100` | Ёмкость буферизованного канала |
| `PUSH_GRPC_ADDR` | `localhost:9095` | gRPC-адрес Push Service; в рабочем `.env` подставляется `tripgoctl connect` |
| `PUSH_REQUEST_TIMEOUT` | `1s` | Дедлайн одного gRPC-вызова Push Service |
| `SHUTDOWN_TIMEOUT` | `10s` | Общий бюджет остановки HTTP, сканера, воркеров и телеметрии |

`POST /api/v1/trips/{tripId}/positions` проверяет координаты и `recorded_at`, сохраняет точку и обновляет `last_position_at` в одной транзакции. В SQL используется `GREATEST`, поэтому опоздавшая координата не уменьшает это поле. После успешного коммита ожидающая задача отменяется. Перед Push воркер повторно проверяет состояние поездки в БД с `DATABASE_QUERY_TIMEOUT`, чтобы не отправить запрос по устаревшему снимку сканера. `GET /api/v1/trips/{tripId}/positions` отдаёт `{ "positions": [] }` для пустого маршрута и сортирует точки по `recorded_at, id`. `GET /api/v1/trips/{tripId}` включает `last_position_at`, когда координата уже была получена.

Очередь не блокирует сканер. Если она заполнена, новая задача пропускается с логом `Warn` и метрикой `tripgo.stale_checks{result="dropped"}`. Дедупликация хранит поколение задачи под `sync.Mutex`: повторный тик не добавляет дубликат, а завершение старой отменённой задачи не удаляет новую. Поездка без ответа снова попадает в SQL-выборку на следующем тике; отдельного таймера, ретраев и rate limiter нет.

При `SIGINT`/`SIGTERM` HTTP-сервер сначала завершает текущие запросы, затем останавливается сканер, закрывается очередь и воркеры дорабатывают её в пределах оставшегося общего дедлайна. При истечении бюджета контекст Push-запросов отменяется, Shutdown возвращает ошибку без ожидания зависшего компонента, а сторожевой таймер завершает процесс и пишет в лог этап остановки. Затем закрываются соединения Push Service, PostgreSQL и OTLP SDK.

```bash
tripgoctl environment start
tripgoctl connect
make migrate
make generate && make build && make test && make lint && make test-integration
go test -race ./...
make run
```

Для демонстрации отправки создайте поездку через `POST /api/v1/trips`, не присылайте координаты дольше `POSITION_STALE_AFTER` и смотрите `tripgoctl environment logs push-service`. Для демонстрации переполнения запустите сервис с `POSITION_QUEUE_SIZE=10`, создайте 200 активных поездок без координат и наблюдайте `tripgo.stale_checks{result="dropped"}` и `tripgo.position_requests.queue.size` в Grafana. Для медленного Push Service используйте `PUSH_HTTP_URL` из локального окружения:

```bash
curl -fsS -X POST "$PUSH_HTTP_URL/admin/behaviour" -H 'Content-Type: application/json' -d '{"latency_ms":5000}'
# Проверьте метрики, затем обязательно сбросьте задержку:
curl -fsS -X POST "$PUSH_HTTP_URL/admin/behaviour" -H 'Content-Type: application/json' -d '{"latency_ms":0}'
```

План выборки проверен через `EXPLAIN (ANALYZE, BUFFERS)` на 5001 строке. Для воспроизведения используйте SQL из описания PR; тестовые 5000 строк добавляются внутри транзакции, которая завершается `ROLLBACK`.

## Лабораторная работа № 4. gRPC и события

HTTP и gRPC используют общие экземпляры usecase.
Бизнес-правила и работа с PostgreSQL не дублируются.

### Конфигурация

| Переменная | Назначение |
|---|---|
| GRPC_ADDR | Адрес gRPC-сервера, по умолчанию :9091 |
| PUSH_GRPC_ADDR | Адрес gRPC Push Service |
| PUSH_REQUEST_TIMEOUT | Таймаут вызова Push Service |
| BROKER_BROKERS | Адреса Kafka-брокеров |
| TRIP_EVENTS_TOPIC | trip.events.v1 |
| TRIP_COMMANDS_TOPIC | trip.commands.v1 |
| TRIP_COMMANDS_DLQ_TOPIC | trip.commands.v1.dlq |
| CONSUMER_GROUP | trip-service |

Локальные адреса инфраструктуры предоставляет tripgoctl connect.
Для генерации protobuf требуется установленный protoc.
Версии Go-генераторов закреплены в go.mod.

### gRPC API

Сервис: tripgo.trip.v1.TripService.

| RPC | Назначение |
|---|---|
| CreateTrip | Создание поездки |
| GetTrip | Получение поездки |
| FinishTrip | Завершение поездки |
| AddPosition | Сохранение координаты |
| ListPositions | Получение маршрута |
| WatchTripPositions | Подписка на новые координаты (server-streaming) |

Поддерживаются health check, reflection, recovery, логирование,
трассировка и метрики вызовов.

| Доменная ошибка | gRPC | HTTP |
|---|---|---|
| Ошибка валидации | INVALID_ARGUMENT | 400 |
| ErrTripNotFound | NOT_FOUND | 404 |
| ErrTripCompleted | FAILED_PRECONDITION | 409 |
| ErrDriverBusy | ALREADY_EXISTS | 409 |
| Прочие ошибки | INTERNAL | 500 |

Проверка:

    grpcurl -plaintext localhost:9091 list
    grpcurl -plaintext -d '{}' localhost:9091 grpc.health.v1.Health/Check

### Push Service

HTTP-реализация гейтвея заменена на gRPC.
Интерфейс RequestPosition, usecase и пул воркеров сохранены.
Соединение создаётся один раз и переиспользуется.
Вызовы ограничены PUSH_REQUEST_TIMEOUT.

UNAVAILABLE, DEADLINE_EXCEEDED и RESOURCE_EXHAUSTED
различаются в логах и метриках по gRPC-коду.

### Kafka

| Топик | Ключ | Назначение |
|---|---|---|
| trip.events.v1 | trip_id | Событие trip.completed |
| trip.commands.v1 | driver_id | Команда создания поездки |
| trip.commands.v1.dlq | Исходный ключ | Необработанные команды |

Формат сообщений — JSON, временные метки — UTC/RFC3339.

Заголовки событий: event_type, event_id, content-type.
Заголовок команд: content-type.
Для передачи контекста трассировки используется W3C TraceContext.

Ключ driver_id сохраняет порядок команд по одному водителю
в пределах партиции. Ключ trip_id группирует события поездки.

### Producer

После успешного завершения транзакции PostgreSQL общий декоратор
Finish публикует TripCompletedEvent.

Ошибка публикации логируется на уровне Error и учитывается
в tripgo.events.published с result=error.
Уже завершённая поездка не откатывается.

Ограничение: событие может потеряться при падении процесса между
COMMIT PostgreSQL и публикацией, а также при недоступности брокера.
Атомарности между PostgreSQL и Kafka нет.
Решение этой проблемы — transactional outbox в следующей работе.

### Consumer и идемпотентность

Consumer работает с гарантией at-least-once.
Автоматический коммит отключён.

1. Получение и декодирование JSON.
2. Проверка обязательных полей.
3. Транзакционная advisory-блокировка по command_id.
4. Проверка processed_commands.
5. Если команда новая, вызов общего Create UseCase.
6. Запись command_id и trip_id в processed_commands.
7. COMMIT транзакции PostgreSQL.
8. Ручное подтверждение offset.

Повтор команды возвращает результат duplicate, не создавая поездку.

Партиции обрабатываются независимо, с ограничением до четырёх
одновременных обработчиков. Внутри партиции сохраняется порядок.

### DLQ и обработка ошибок

Необрабатываемая команда публикуется в trip.commands.v1.dlq.
Исходные ключ и тело сохраняются.

Дополнительные заголовки:

- dlq.reason
- dlq.error
- dlq.original_topic
- dlq.original_partition
- dlq.original_offset
- dlq.occurred_at

После успешной публикации в DLQ offset подтверждается.
Если публикация в DLQ не удалась, offset не подтверждается.
Повторной бизнес-обработки перед отправкой в DLQ нет.

### Observability

- rpc.server.duration
- rpc.client.duration
- messaging.publish.duration
- tripgo.events.published
- tripgo.commands.consumed
- tripgo.consumer.lag

Результаты обработки команд: ok, duplicate, dlq.
Результаты публикации событий: ok, error.

### Graceful shutdown

При SIGINT/SIGTERM останавливаются HTTP и gRPC.
Используется GracefulStop с принудительной остановкой
при истечении общего дедлайна.

Consumer прекращает получение новых сообщений, завершает текущую
обработку и подтверждает обработанные offsets.
Затем останавливаются сканер и воркеры, закрываются соединения
с Kafka, Push Service, PostgreSQL и провайдеры телеметрии.

### Тестирование

    make generate
    make lint
    make test
    make test-integration
    make build
    git diff --check

Интеграционный тест Kafka использует реальный брокер Redpanda
и PostgreSQL, отдельные временные топики и consumer group.

Проверены создание поездки, повторная команда, DLQ,
публикация trip.completed и отсутствие второй поездки.

Задание:
https://github.com/course-go-autumn-2026/course/tree/main/homework/tasks/04-grpc-and-events

### Server-streaming WatchTripPositions (задание со звёздочкой)

Метод WatchTripPositions позволяет подписаться на новые
координаты активной поездки через gRPC.

Реализовано:

- несколько подписчиков одной поездки;
- индивидуальный буфер на 16 координат для каждого клиента;
- неблокирующая рассылка после успешного сохранения в PostgreSQL;
- получение координат независимо от транспорта сохранения;
- отключение медленного подписчика с RESOURCE_EXHAUSTED;
- удаление подписки при отключении клиента;
- закрытие потоков после завершения поездки;
- закрытие подписок перед GracefulStop;
- ограниченный набор блокировок для согласования Save и Finish.

Пример подписки:

    grpcurl -plaintext \
      -d '{"trip_id":"UUID_АКТИВНОЙ_ПОЕЗДКИ"}' \
      localhost:9091 tripgo.trip.v1.TripService/WatchTripPositions

Автоматические тесты проверяют менеджер подписок и реальные
gRPC-потоки через bufconn, включая заблокированную отправку
медленному клиенту.

Race Detector и goleak успешно пройдены.
Streaming-тесты успешно выполнены десять раз подряд.

При ручной проверке на реальном PostgreSQL 09.12.2026
два одновременных подписчика получили обе координаты,
отправленные через HTTP и gRPC. После завершения поездки
оба потока автоматически закрылись с успешным статусом.

Оба дополнительных задания лабораторной работы 4 реализованы.
