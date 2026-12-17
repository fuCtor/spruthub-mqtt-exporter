# Sprut.Hub MQTT Exporter

Экспортер читает данные устройств из Sprut.Hub MQTT Bridge и отдаёт их в формате Prometheus. Для запуска нужен MQTT-брокер, на котором Sprut.Hub публикует текущие значения и метаданные характеристик. Экспортер подписывается на одну ветку MQTT, хранит последнее состояние в памяти и предоставляет HTTP-эндпоинты для сбора метрик и диагностики.

## Запуск в Docker

Для запуска вместе с Grafana и VictoriaMetrics используйте [пример Docker Compose](examples/docker-compose/README.md).

Выполните из корня репозитория.

```sh
cp .env.example .env
docker build -t spruthub-exporter .
docker run --rm --name spruthub-exporter --read-only --cap-drop=ALL \
  --security-opt=no-new-privileges \
  --add-host=host.docker.internal:host-gateway \
  --env-file .env -p 127.0.0.1:9101:9101 spruthub-exporter
```

В шаблоне указан брокер на хосте Docker. Настройте `MQTT_URL` в `.env`, если брокер слушает по другому адресу. Для брокера в другом контейнере подключите экспортер к общей сети через `--network` и укажите имя брокера в этой сети.

### Образы в GitHub Container Registry

После отправки тега вида `v1.2.3` GitHub Actions запускает тесты и публикует образ для `linux/amd64` и `linux/arm64`. Версия образа совпадает с Git-тегом. Для опубликованной версии выполните команду, подставив её тег.

```sh
docker pull ghcr.io/fuctor/spruthub-mqtt-exporter:v1.2.3
```

Для запуска подставьте полный адрес с тегом вместо `spruthub-exporter` в команде `docker run` выше. При первой публикации пакет GHCR получает приватную видимость. Владелец может открыть публичный доступ в настройках пакета. [Документация GitHub Container Registry](https://docs.github.com/en/packages/working-with-a-github-packages-registry/working-with-the-container-registry)

## Запуск бинарника

Нужен Go 1.26 или новее. Адрес в примере подходит для брокера, который слушает на той же машине. Остальные настройки передаются через переменные окружения.

```sh
go build -o spruthub-exporter ./cmd/exporter
MQTT_URL=tcp://127.0.0.1:1883 HTTP_LISTEN_ADDR=127.0.0.1:9101 ./spruthub-exporter
```

## Настройка MQTT

Укажите в `MQTT_TOPIC_PREFIX` ветку, в которую публикует MQTT Bridge. Если брокер требует аутентификацию, задайте `MQTT_USERNAME` и один из источников пароля. Учётной записи достаточно прав на подписку и чтение этой ветки.

Для TLS используйте `MQTT_URL=tls://broker.example.net:8883` с именем узла из сертификата. Экспортер проверяет имя и цепочку сертификата. Для частного CA укажите путь к PEM в `MQTT_TLS_CA_FILE`. При запуске в Docker подключите файлы пароля и CA через тома только для чтения и используйте пути внутри контейнера. Файлы должны быть доступны пользователю контейнера с UID 65532.

| Переменная | По умолчанию | Назначение |
| --- | --- | --- |
| `MQTT_URL` | Обязательная | Адрес брокера по TCP или TLS с явным портом |
| `MQTT_USERNAME` | Пусто | Имя пользователя MQTT |
| `MQTT_PASSWORD` | Пусто | Пароль MQTT |
| `MQTT_PASSWORD_FILE` | Пусто | Путь к файлу с паролем вместо `MQTT_PASSWORD` |
| `MQTT_TOPIC_PREFIX` | `monitoring` | Префикс подписки `<prefix>/#` |
| `MQTT_CLIENT_ID` | `spruthub-exporter` | Уникальное имя MQTT-клиента на брокере |
| `MQTT_QOS` | `1` | QoS подписки, от 0 до 2 |
| `MQTT_TLS_CA_FILE` | Пусто | Дополнительные доверенные CA в PEM |
| `HTTP_LISTEN_ADDR` | `:9101` | Адрес HTTP-сервера |
| `LOG_LEVEL` | `info` | Уровень журнала |
| `EXPORT_HIDDEN_CHARACTERISTICS` | `false` | Экспорт скрытых характеристик |
| `MAX_CHARACTERISTICS` | `10000` | Лимит объектов на каждом уровне модели |
| `MAX_PAYLOAD_BYTES` | `65536` | Лимит размера MQTT payload, принимаемого моделью |

## Сбор метрик

Пример конфигурации для Prometheus или VictoriaMetrics, запущенных на той же машине с доступом к порту на loopback.

```yaml
scrape_configs:
  - job_name: spruthub
    scrape_interval: 30s
    static_configs:
      - targets: ["127.0.0.1:9101"]
```

Если сборщик работает в отдельном контейнере, используйте адрес экспортера, доступный из его сети. Метки метрик могут содержать имена устройств и комнат, поэтому ограничьте доступ к порту экспортера сетью сбора метрик.

```sh
curl -fsS http://127.0.0.1:9101/healthz
curl -fsS http://127.0.0.1:9101/readyz
curl -fsS http://127.0.0.1:9101/metrics
```

`/healthz` проверяет HTTP-сервер. `/readyz` возвращает 200 после подтверждения MQTT-подписки и 503 при её отсутствии. `/metrics` отдаёт диагностику и при разрыве сессии. После переподключения модель заполняется retained-сообщениями и новыми публикациями.

| Метрика | Данные |
| --- | --- |
| `spruthub_temperature_celsius`, `spruthub_humidity_percent` | Текущая температура и относительная влажность |
| `spruthub_heating_threshold_temperature_celsius`, `spruthub_cooling_threshold_temperature_celsius` | Уставки нагрева и охлаждения |
| `spruthub_heater_cooler_state`, `spruthub_target_heater_cooler_state` | Коды текущего и целевого состояния |
| `spruthub_rotation_speed_level` | Уровень скорости HeaterCooler без единицы измерения |
| `spruthub_device_online` | Последний флаг доступности, сообщённый хабом |
| `spruthub_characteristic_value` | Остальные числовые показания с меткой исходной единицы `unit` |
| `spruthub_exporter_*` | Состояние MQTT, размеры модели и счётчики обработки |

Характеристика экспортируется, если у неё есть `type`, `read=true`, поддерживаемый `format` и корректное значение. Показания представлены типом Gauge. Метки `accessory_id`, `service_id` и `characteristic_id` различают характеристики. Изменение имени устройства или комнаты создаёт новую временную серию. Подробности формата топиков и поведения экспортера описаны в [спецификации](SPEC.md).

```promql
up{job="spruthub"}
spruthub_exporter_mqtt_subscribed{job="spruthub"}
spruthub_temperature_celsius{job="spruthub"}
increase(spruthub_exporter_parse_errors_total{job="spruthub"}[5m])
```

Если MQTT-подписка активна, но показаний нет, проверьте, что префикс совпадает с настройкой MQTT Bridge и мост публикует значения и свойства. Для показаний, опубликованных без Retain, дождитесь следующего обновления.

## Проверки

```sh
go vet ./...
go test ./...
go test -race ./...
SPRUTHUB_TEST_DOCKER=1 go test -count=1 -v ./internal/mqtt
```

Интеграционный тест запускает отдельный Mosquitto на автоматически выбранном порту loopback и проверяет восстановление retained-состояния после переподключения.
