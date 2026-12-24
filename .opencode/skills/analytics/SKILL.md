---
name: analytics
description: Подключение к продовому ClickHouse adscoffee и подсчёт денег/метрик (revenue, показы, клики, конверсии, победы) по таблицам *_hour. Триггеры: "сколько заработали", "revenue", "выручка", "статистика за день", "показы за", "клики за", "посчитай деньги", "clickhouse", "impressions_hour", "clicks_hour".
---

# Аналитика adscoffee (ClickHouse)

Как достать продовые метрики из ClickHouse: выручку (сколько денег
заработано), показы, клики, конверсии, победы — с разбивкой по дням,
часам и разрезам (сеть, рекламодатель, кампания, гео).

## Подключение

Ничего не хардкодим — ни хост, ни креды. ClickHouse слушает HTTP `8123`
и native `9000`. Хост и креды берём из env-файлов:

- креды и БД — из `platform/dist/.env` (`CLICKHOUSE_USER`, `CLICKHOUSE_PASSWORD`, `CLICKHOUSE_DB`);
- хост — `CLICKHOUSE_PUBLIC_HOST` из `platform/dist/.env`, либо адрес из
  `VENATOR=user@host` в `platform/.env.deploy` (для доступа снаружи
  `CLICKHOUSE_HOST` = `clickhouse` не подходит, это docker-сеть).

```bash
DEPLOY_ENV=platform/.env.deploy
HOST=$(sed -n 's/^VENATOR=[^@]*@//p' "$DEPLOY_ENV")   # или CLICKHOUSE_PUBLIC_HOST из platform/dist/.env
CH="http://$HOST:8123/?user=$(grep -m1 '^CLICKHOUSE_USER=' platform/dist/.env | cut -d= -f2)\
&password=$(grep -m1 '^CLICKHOUSE_PASSWORD=' platform/dist/.env | cut -d= -f2)\
&database=analytics"
curl -s "$CH" --data "SELECT now(), timezone()"
```

Готовый хелпер `ch.sh` рядом со скиллом делает это сам (креды из `dist/.env`,
хост из `CLICKHOUSE_PUBLIC_HOST` или `VENATOR` в `.env.deploy`):
`bash .opencode/skills/analytics/ch.sh "SELECT ..."`. Переопределить можно
через `CH_HOST`/`CH_PORT`/`CH_ENV_FILE`/`CH_DEPLOY_ENV_FILE`.
Альтернатива — на сервере: `ssh venator`,
`docker exec -it platform-clickhouse clickhouse-client --user admin --password ...`.

**Часовой пояс сервера — UTC.** Весь `timestamp` в UTC; если нужен день
по Москве, добавляй `toDate(timestamp, 'Europe/Moscow')`.

## Где лежат деньги

Деньги — это поле `revenue` (`Decimal64(3)`). «Заработано за период» =
`sum(revenue)`. Событие без денег имеет `revenue = 0` (показы/клики тоже
пишутся, но с нулевой выручкой — это нормально).

Агрегаты (то, что обычно нужно — быстрые, уже посчитаны по часам):

| Таблица | Событие |
|---|---|
| `analytics.requests_hour` | запросы |
| `analytics.impressions_hour` | показы |
| `analytics.clicks_hour` | клики |
| `analytics.responses_hour` | ответы |
| `analytics.conversions_hour` | конверсии |
| `analytics.wins_hour` | победы в аукционе |

Схема у всех `*_hour` одинаковая:

```
action String, timestamp DateTime, banner_id, group_id, campaign_id,
advertiser_id, city, country, region String,
revenue Decimal64(3), count Integer, network, unit_id, bundle String
```

Строка = час × комбинация разрезов. Поэтому:
**выручка за период — `sum(revenue)`, а число событий — `sum(count)`**
(не `count()`: одна строка агрегирует много событий).

Сырые таблицы (без `_hour`): `analytics.impressions`, `clicks`,
`requests`, `responses`, `conversions`, `wins` — те же поля, но поштучно и с
**TTL 3 дня**. `kafka_*_raw` + `*_parsed_mv` — приём из Kafka, руками не трогать.

## Как наполняется

Dagu (контейнер `platform-analytics`) раз в час (`schedule: "1 * * * *"`) гоняет
`/analytics aggregations -table=<t>` и вливает **прошлый закрытый час** в
`<t>_hour` (`analytics/internal/handlers/aggregate.go`).

⚠️ **Грабли:** текущий (незакрытый) час в `*_hour` отсутствует. Поэтому сумма
за «сегодня» всегда отстаёт примерно на текущий час. Проверяй:
`SELECT max(timestamp) FROM analytics.impressions_hour` — последний закрытый час.

## Рецепты

Выручка за конкретный день (по показам):

```sql
SELECT sum(revenue) AS revenue, sum(count) AS impressions
FROM analytics.impressions_hour
WHERE toDate(timestamp) = '2026-10-12';
```

Последние N дней по дням:

```sql
SELECT toDate(timestamp) AS day, sum(revenue) AS revenue, sum(count) AS impressions
FROM analytics.impressions_hour
WHERE toDate(timestamp) >= today() - 2   -- 3 дня включая сегодня
GROUP BY day ORDER BY day;
```

Разбивка по часам за день:

```sql
SELECT toStartOfHour(timestamp) AS hour, sum(count) AS events, sum(revenue) AS revenue
FROM analytics.impressions_hour
WHERE toDate(timestamp) = '2026-10-12'
GROUP BY hour ORDER BY hour;
```

Топ по разрезу (сеть / рекламодатель / кампания / страна):

```sql
SELECT network, sum(revenue) AS revenue, sum(count) AS events
FROM analytics.impressions_hour
WHERE toDate(timestamp) = '2026-10-12'
GROUP BY network ORDER BY revenue DESC;
```

Сводка по всем событиям за период (для «сколько всего заработали»):

```sql
SELECT 'impressions' AS kind, sum(revenue) rev, sum(count) cnt FROM analytics.impressions_hour WHERE toDate(timestamp) BETWEEN '2026-10-10' AND '2026-10-12'
UNION ALL SELECT 'clicks',    sum(revenue), sum(count) FROM analytics.clicks_hour    WHERE toDate(timestamp) BETWEEN '2026-10-10' AND '2026-10-12'
UNION ALL SELECT 'conversions', sum(revenue), sum(count) FROM analytics.conversions_hour WHERE toDate(timestamp) BETWEEN '2026-10-10' AND '2026-10-12'
UNION ALL SELECT 'wins',      sum(revenue), sum(count) FROM analytics.wins_hour      WHERE toDate(timestamp) BETWEEN '2026-10-10' AND '2026-10-12';
```

> Если непонятно, какую таблицу брать для «сколько денег заработано»,
> спроси у пользователя (доход обычно приходит с `wins`/`conversions`,
> но в этом проекте деньги пишутся и в `impressions`).

## Вывод

Отвечай коротко: таблица/период/часовой пояс, число выручки, число событий.
Деньги — с 3 знаками после запятой (валюта — условные единицы
рекламной сети, не рубли). Если данные неполные (текущий час/сегодня) —
предупреди об этом одной строкой.
