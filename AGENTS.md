# AGENTS.md

## Project overview

Go 1.27 monorepo (`go.ads.coffee/platform`) — an open-source advertising platform ("Caffeine"). Three binaries wired with `uber-go/fx` DI and `urfave/cli/v3`:

| Binary | Package | Default port | Purpose |
|---|---|---|---|
| admin | `admin/cmd/admin` | 8082 (container) / 8072 (published) | Admin panel (QOR5 UI) |
| server | `server/cmd/server` | 8081 (container) / 8071 (published) | Ad selection server |
| analytics | `analytics/cmd/analytics` | 8080 (dagu) / 8088 (published) | ClickHouse aggregation worker (dagu-scheduled) |

`dist/` is a self-contained production package (Docker Compose) that runs the whole platform: app services, Postgres, Redis Cluster, Kafka (3-node KRaft + `kafka-init`), ClickHouse, Kafka UI, Grafana, ch-ui, migrations, ClickHouse init SQL, dagu DAGs.

## Essential commands

```bash
# Local dev
task docker-up       # Start dev infrastructure (postgres, redis, kafka, clickhouse, minio, etc.)
task docker-down     # Stop dev infrastructure
task test            # go test -v ./...
task lint            # golangci-lint run ./...
go run ./admin/cmd/admin/main.go serve -config=./admin/configs/config.yaml     # Start admin locally
go run ./server/cmd/server/main.go serve -config=./server/configs/config.yaml  # Start server locally

# dist / production
task dist-update         # Sync dist assets from repo (redis-cluster, ClickHouse SQL, dagu dags, Grafana dashboards)
task dist-deploy         # Upload dist to the deploy host + up
task server-deploy       # Build + push + update only `server` (no full stack restart)
task admin-deploy        # Same for `admin` (also runs migrations)
task analytics-deploy    # Same for `analytics`
task nginx-deploy        # Upload nginx site configs + reload
task certbot-setup       # Install certbot, reload hook, enable auto-renewal
task certbot-renew-check # certbot renew --dry-run
```

## Dist & production deployment

- **Configs** live in `dist/{server,admin,analytics}/configs/config.yaml` and are the source of truth for production. They use `${VAR}` expansion (every service loads config via `go.uber.org/config` with `config.Expand(os.LookupEnv)`), so all hosts/credentials come from the environment.
- **`.env`** (`dist/.env`, gitignored; template `dist/.env.example`) holds secrets and service hosts (`POSTGRES_HOST`, `REDIS_ADDRS`, `KAFKA_SEEDS`, `CLICKHOUSE_HOST`, `S3_*`, `CookieSecure`, `GRAFANA_URL`, image tags, …). Docker Compose interpolates it and passes it to containers via `env_file`.
- **`.env.dev`** (`dist/.env.dev`, gitignored) holds `localhost` hosts for running binaries on the host against the Compose infra; used by VS Code `-dist` configs (`.vscode/launch.json`).
- **`.env.deploy`** (repo root, gitignored; template `.env.deploy.example`) holds `VENATOR=root@<host>` used by Taskfile `scp`/`ssh`. The `dist/*_IMAGE_TAG` variables choose the registry tags.
- **Taskfile/Supfile deploy to a remote host** (`venator`). `Supfile.yml` defines the `venator` network via the SSH alias `venator` (its `HostName`/`User` live in `~/.ssh/config`, not in git); Taskfile invokes `sup -sshconfig ~/.ssh/config`. `task dist-upload` rsyncs `dist/` to `/opt/platform`, `task dist-prepare` creates/chowns `data/` subdirs.
- **`task <service>-deploy` does NOT sync `dist/`.** It only builds/pushes the image and recreates that one compose service (`Supfile.yml` `server-deploy`/`admin-deploy`/`analytics-deploy`). Since configs are mounted from the host (`./{server,admin,analytics}/configs:/configs:ro`), any change to `dist/*/configs/config.yaml` (e.g. adding a pipeline/stage/targeting) is invisible until you run `task dist-upload` and recreate the service. Config is read at startup, so restart the container after uploading. `dist-update` deliberately does NOT overwrite service configs.
- **Migrations**: the one-shot `migrate` service applies schema; `admin` waits for it, `server` waits for `admin`. `server`/`clickhouse` also wait for `kafka-init` (which creates topics `request`, `impression`, `click`, `response`, `conversion`, `win`).
- **nginx / TLS**: site configs in `deploy/nginx/<domain>.coffee` (gitignored via `deploy/*`) reverse-proxy to the published localhost ports; certbot (webroot) renews certs, deploy-hook reloads nginx.

## QOR5 — local fork (must not change replace directives)

The admin UI uses a **locally-vendored fork** of QOR5. The `go.mod` at root has:

```
replace (
    github.com/qor5/admin/v3 => ./qor5/admin
    github.com/qor5/web/v3   => ./qor5/web
    github.com/qor5/x/v3     => ./qor5/x
)
```

Do **not** remove or redirect these `replace` directives. Any changes to QOR5 behavior must go into `qor5/`.

## Admin

`admin/cmd/admin` commands: `serve` (run), `migrate` (`m`, apply schema), `user` (`u`, create/update an admin user). `user` supports `-account`/`-a` and `-password`/`-p` (upsert by account). Grafana dashboard embedding uses `grafana.url` from config (`GRAFANA_URL` env).

## Server pipeline architecture

The ad server is a **plugin pipeline** (not middleware). Config in `server/configs/config.yaml` defines named pipelines as chains:

```
Route (e.g. /dsp/{placement}) -> Input -> Stage* -> Output
```

Each stage can declare `WithTargetings` to filter candidates. The central object is `*tools.State` (`server/internal/tools/state.go`) which carries the request, candidates, winners, placement, etc.

Plugin interfaces live in `server/internal/domain/plugins/`. Implementations in `server/plugins/`.

Important stages — `banners` (loads from DB/Redis cache), `limits` (budget/capping checks), `targeting` (filters candidates), `rotation` (weighted random pick), `mediation` (native-only, waterfall auction for third-party networks).

### Targetings

- Targeting plugins live in `server/plugins/targetings/{apps,geo,placement,timetable}` and implement `plugins.Targeting` (`server/internal/domain/plugins/targeting.go`): `Name()`, `Copy(cfg)`, `Filter(candidates []ads.Banner, state *plugins.State) []ads.Banner`.
- A pipeline lists targetings in `targetings:` config. `pipeline.Manager` (`server/internal/pipeline/manager.go`) instantiates them and injects them into any stage implementing `WithTargetings` (currently `stages.targeting`). The manager appends **all** stages to the pipeline (earlier it dropped stages implementing `WithTargetings`, so the targeting stage never ran).
- `stages.targeting.Do` applies each targeting's `Filter` in config order to `state.Candidates` before `rotation` picks winners.
- `placement` filters candidates whose (merged advertiser→campaign→group→banner) `Targeting.Placement` doesn't match `state.Placement.ID`; `timetable` filters by `Targeting` day/hour using server time (`time.Now`, Monday=0..Sunday=6 like the admin UI).
- Targeting data is stored as JSON on each level (`targeting` column); `server/internal/repos/banners/repo.go` parses and merges the four levels into `ads.Targeting` on each `ads.Banner`. Admin UI in `admin/internal/modules/ads/components/targeting.go` + `models/targeting.go` (placement section).
- `inputs.rtb` (`/dsp/{placement}`) is a stub that never sets `state.Placement` (and `outputs.rtb` is a no-op), so placement filtering only applies on the `web`/`static`/`inapp` inputs.

### Yandex Ads mediation / bidding (research)

- The Android SDK lives in `sdk/android/coffeesdk/` (`InAppAdLoader`, `InAppAdRequest`, `InAppAd`); server-side mediation types are `server/internal/domain/mediation/{network,unit}.go` and `server/plugins/stages/mediation/mediation.go` (currently weighted-random over `Price`).
- The Yandex Mobile Ads SDK does **not** expose an eCPM/price for a loaded ad. To get a bid **before showing**, integrate Yandex as an S2S Open Bidding demand source: on-device `BidderTokenLoader` (per-request token, set `AdapterIdentity`, `YandexAds.setAdapterIdentity`/`initialize`) → your ad server sends an OpenRTB 2.5 request with the token in `user.data.segment.signal` to Yandex's endpoint (obtained via Yandex support, not public) → response `seatbid[].bid[].price` + `ext.signaldata` → if Yandex wins, load with `AdRequest.Builder(adUnitId).setBiddingData(signaldata)`.
- Requires onboarding as a bidding partner (endpoint is gated); without it only waterfall/floor is possible (no actual price visible). Refs: `https://ads.yandex.com/helpcenter/en/support/open-bidding/open-bidding-integration-android`, `https://github.com/yandexmobile/yandex-ads-sdk-android/tree/master/ThirdPartyMediationAdapterTemplate`.

## Analytics pipeline

```
Server events -> Kafka topics -> ClickHouse raw tables (Kafka Engine) -> dagu aggregations (cron @ *:01) -> ClickHouse hourly tables -> Grafana / admin
```

Analytics aggregation is run by dagu (workflow scheduler). DAG YAMLs in `analytics/dagu/dags/` (copied into `dist/`). The binary command is `analytics aggregations -table=<requests|impressions|clicks|responses>`. ClickHouse also keeps raw tables for `conversion` and `win` topics (`analytics.*_hour` aggregates).

### Event money field: `revenue` (бывший `price`)

Денежное поле событий называется `revenue`, а не `price`, на всём пути:
`ads.Event`/`ads.TrackerInfo` (`json:"revenue"`) → Kafka → ClickHouse
`analytics.<table>.revenue` и `<table>_hour.revenue`. Существующий прод
мигрирован файлом `data/clickhouse/migrations/001-price-to-revenue.sql`
(`RENAME COLUMN` + пересоздание `*_parsed_mv`); для новых инсталляций DDL уже
с `revenue` (`data/clickhouse/initprod|initdev`, `dist/clickhouse/init`).

- Трекер-URL заканчивается `?revenue={revenue}` (inapp native), трекер читает
  query-параметр `revenue`; SDK подставляет значение (Yandex — `revenue` из
  `ImpressionData.rawData`, Coffee — из `revenue` в ответе API).
- Пайплайн `/inapp/{placement}` в `dist/server/configs/config.yaml` использует
  `outputs.inapp` (а не `outputs.web`), иначе макрос в URL не появляется.
- Money-метрика в админке отображается через Grafana (`admin/internal/modules/stats/stats.go` — iframe с дашбордом); нативная агрегация из ClickHouse (`stats/query.go`) удалена как неиспользуемая.
- Агрегат `analytics/internal/handlers/aggregate.go` пишет `sum(revenue)` без
  `/1000` (сырой `revenue` — уже доход за показ). Старые часы пересчитаны
  одноразовым `data/clickhouse/migrations/002-backfill-impressions-hour-revenue.sql`.
- Prometheus-метрика денег переименована `analytics_actions_price` →
  `analytics_actions_revenue` (`server/internal/analytics/metrics.go`);
  дашборд `docker/grafana/dashboards/analytics.json` читает `sum(revenue)`.
- `Banner.Price`/`Unit.Price` (CPM/ставка, выбор победителя в mediation/rotation)
  намеренно оставлены с именем `price` — это не поле события.

### Поля `network` и `unit_id`

События response/impression/click несут `network` и `unit_id`:

- `unit_id` заполняется, когда в mediation/rotation победил `ads.Unit`:
  `stages.mediation` превращает юнит в `ads.Banner{Type: "mediator", ID: u.ID,
  Network: u.Network.Name}`, а `ads.Banner.UnitID()` возвращает `ID`, если
  `Type == CreativeTypeMediator`, иначе `0`.
- `LogResponse` (`server/internal/analytics/analytics.go`) пишет `Network`/`UnitID`
  победителя; трекер (`outputs/inapp|web/formats/native.go`, `TrackerInfo`)
  кладёт их в base64 трекер-URL, а `inputs.tracker` пишет в событие
  impression/click.
- ClickHouse: колонки `network` (была) и `unit_id` (новая) в raw и `*_hour`
  таблицах; `*_parsed_mv` извлекают `JSONExtractString(raw_data, 'unit_id')`.
  Миграция: `data/clickhouse/migrations/003-add-unit-id.sql`.
- Часовой агрегат (`aggregate.go`) группирует по `network, unit_id`.

### Поля `placement` и `site`

События также несут плейсмент и сайт, на котором он размещён:

- `placement` — id плейсмента строкой (`ads.Placement.IDString()`, `0` → `""`),
  `site` — название сайта (`sites.title`).
- request/response — заполняются в `server/internal/analytics/analytics.go` из
  `plugins.State.Placement` (в `State.Placement ads.Placement` есть `ID` и `Site`).
- impression/click — `state.Placement` кладётся в base64 трекер-URL
  (`server/plugins/outputs/{web,inapp}/formats/native.go` → `ads.TrackerInfo`),
  а `inputs.tracker` пишет его в событие.
- Сайт подтягивается join'ом в `server/internal/repos/placements/repo.go`
  (`select placements.*, sites.title as site`) и кэшируется вместе с плейсментами.
- ClickHouse: колонки `placement`/`site` добавлены **в конец** raw и `*_hour`
  таблиц (важен порядок: `*_parsed_mv` вставляет результат выборки в raw-таблицу
  по позициям), `*_parsed_mv` извлекают их через `JSONExtractString`. Миграция
  прода: `data/clickhouse/migrations/004-add-placement-site.sql`.
- Часовой агрегат (`analytics/internal/handlers/aggregate.go`) группирует по
  `placement, site`.
- Grafana-борда «Caffeine Analytics» фильтруется по `campaign_id`, `group_id`,
  `banner_id`, `site`, `placement` (`docker/grafana/dashboards/analytics.json`,
  переменные дашборда). У события `request` нет кампании/группы/баннера, поэтому
  панель Requests фильтруется только по сайту и плейсменту.

dagu deployment notes (`analytics/Dockerfile`):

- The container is `ENTRYPOINT ["/usr/local/bin/dagu"]` + `CMD ["start-all", "--host=0.0.0.0", "--port=8080", "--dags=/var/lib/dagu/dags"]`. In dagu 2.x `server` is **web UI only**; the scheduler is a separate process, so scheduled DAGs only fire when running `scheduler` or `start-all`. Never switch the CMD back to `server` — that silently disables cron.
- `ENV DAGU_COORDINATOR_ENABLED=false` — single-instance mode, no coordinator gRPC service. This is an env var, not a `start-all` CLI flag.
- Each DAG step does `. /var/lib/dagu/.env` then runs the binary; Compose mounts `dist/.env` there (`dev-compose.yaml` does **not**, so DAGs fail outside the dist stack). DAG data/logs are persisted under `data/dagu/{data,logs}` on the host.
- Diagnosing "DAGs didn't run on schedule": check that the scheduler process is alive (`dagu ps` / logs contain `Scheduler started`), not just that the UI (port 8088) responds.

## Cached repositories

Server repos (`server/internal/repos/`) hold cached data (banners, placements, units) loaded from Postgres and stored in Redis. Three background goroutines warm these caches on startup.

## Configuration

Each service loads YAML config via `go.uber.org/config` (with `${VAR}` env expansion):

- Local dev: `admin/configs/config.yaml`, `server/configs/config.yaml` (committed); `dev.yaml`/`prod.yaml` are gitignored overrides.
- Production: `dist/{server,admin,analytics}/configs/config.yaml` (committed in `dist/`), values injected from `dist/.env`.

## Infrastructure (local dev)

`task docker-up` starts via `dev-compose.yaml`:
- Postgres (admin_dev, port 6432, user admin/123)
- Redis cluster (ports 7001-7006)
- Kafka (3-node KRaft, ports 19092/29092/39092)
- ClickHouse (ports 8123/9000, user admin/password)
- MinIO S3 (port 9222 API, 9223 console)
- Kafka UI (port 8090), ClickHouse UI (port 3488)

Most Go tests will fail unless these services are running.

## CI

Single workflow at `.github/workflows/go.yml`: runs on push/PR to `master`. Executes `golangci-lint` -> `go build -v ./...` -> `go test -v ./...` -> coverage report.

## Vendored dependencies

Root `vendor/` contains Go dependencies. The server also has a separate `server/vendor/`. Builds may use either module cache or vendored deps — check `GOFLAGS=-mod=vendor` if not set.

## Conventions

- Go code uses `golangci-lint` (no project-specific `.golangci.yml` at root — all config in vendored deps only)
- `go test -v ./...` (verbose) in all commands
- Docker images pushed to `registry.gitflic.ru/project/kovardin/adscoffee/platform-<service>`
- Deploy: `task <service>-deploy` (build -> publish -> update the single service on the remote host without stopping the stack) or `task dist-deploy` (upload whole `dist/` + up)
- Gitignored: `dist/.env`, `dist/.env.dev`, `.env.deploy`, `deploy/*`, `data/*`
