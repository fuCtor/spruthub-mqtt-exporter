# Grafana, VictoriaMetrics и Sprut.Hub MQTT Exporter

Пример использует существующий MQTT-брокер, в который Sprut.Hub MQTT Bridge публикует данные. Экспортер собирается из исходников этого репозитория. Нужен Docker Compose 2.30 или новее.

## Запуск

Из корня репозитория перейдите в каталог примера.

```sh
cd examples/docker-compose
cp mqtt.env.example mqtt.env
```

В `mqtt.env` задайте адрес брокера и префикс топиков. Адрес `tcp://host.docker.internal:1883` подходит для брокера, который слушает на хосте Docker по адресу, доступному из контейнера. Если брокер требует аутентификацию, заполните `MQTT_USERNAME` и `MQTT_PASSWORD`.

```sh
docker compose up -d --build
```

Откройте [Grafana](http://127.0.0.1:3001). Для первого входа используйте `admin` / `admin` и задайте новый пароль по запросу Grafana.

Дашборд [Sprut.Hub Overview](http://127.0.0.1:3001/d/spruthub-overview) загружается автоматически. Он показывает доступность экспортера, состояние MQTT-соединения и подписки, число экспортируемых характеристик, температуру и влажность по датчикам. [JSON дашборда](grafana/dashboards/spruthub-overview.json) можно использовать как основу для своих панелей.

Для проверки отдельных запросов откройте **Explore** и выберите источник **VictoriaMetrics**.

```promql
up{job="spruthub"}
spruthub_exporter_mqtt_subscribed{job="spruthub"}
spruthub_temperature_celsius{job="spruthub"}
```

После первого опроса `up=1` означает, что VictoriaMetrics получает метрики экспортера. Значение `1` у `spruthub_exporter_mqtt_subscribed` подтверждает подписку на брокер. Температура появится, когда MQTT Bridge передаст соответствующие показания и свойства. Состояние опроса также видно на [странице целей VictoriaMetrics](http://127.0.0.1:8429/targets).

Для остановки выполните `docker compose down`. Метрики и настройки Grafana сохраняются в именованных томах.
