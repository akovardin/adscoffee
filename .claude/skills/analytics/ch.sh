#!/usr/bin/env bash
# Хелпер для продового ClickHouse adscoffee.
# Использование:
#   bash .opencode/skills/analytics/ch.sh "SELECT sum(revenue) FROM analytics.impressions_hour WHERE toDate(timestamp)=today()"
#   echo "SELECT 1" | bash .opencode/skills/analytics/ch.sh
# Ничего не хардкодим: хост/креды берутся из dist/.env и .env.deploy.
#   CH_HOST        — адрес ClickHouse (override; иначе CLICKHOUSE_PUBLIC_HOST из
#                    dist/.env, иначе хост из VENATOR в .env.deploy)
#   CH_PORT        — HTTP-порт (default CLICKHOUSE_HTTP_PORT из dist/.env или 8123)
#   CH_ENV_FILE    — default <repo>/dist/.env
#   CH_DEPLOY_ENV_FILE — default <repo>/.env.deploy
set -euo pipefail

SCRIPT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
REPO_ROOT=$(cd "$SCRIPT_DIR/../../.." && pwd)

CH_ENV_FILE=${CH_ENV_FILE:-$REPO_ROOT/dist/.env}
CH_DEPLOY_ENV_FILE=${CH_DEPLOY_ENV_FILE:-$REPO_ROOT/.env.deploy}

if [[ ! -f "$CH_ENV_FILE" ]]; then
  echo "env-файл не найден: $CH_ENV_FILE" >&2
  exit 1
fi

# env_value <file> <KEY> — значение переменной без кавычек (пусто, если нет).
env_value() {
  grep -m1 "^$2=" "$1" 2>/dev/null | cut -d= -f2- | sed -e 's/^"//' -e 's/"$//' || true
}

# Хост ClickHouse не хардкодим: взят из env-файлов (CH_HOST только переопределяет).
CH_HOST=${CH_HOST:-$(env_value "$CH_ENV_FILE" CLICKHOUSE_PUBLIC_HOST)}
if [[ -z "$CH_HOST" && -f "$CH_DEPLOY_ENV_FILE" ]]; then
  CH_HOST=$(env_value "$CH_DEPLOY_ENV_FILE" VENATOR)
  CH_HOST=${CH_HOST#*@}
fi
if [[ -z "$CH_HOST" ]]; then
  echo "не удалось определить хост ClickHouse: задай CH_HOST, либо CLICKHOUSE_PUBLIC_HOST в $CH_ENV_FILE, либо VENATOR в $CH_DEPLOY_ENV_FILE" >&2
  exit 1
fi

CH_USER=$(env_value "$CH_ENV_FILE" CLICKHOUSE_USER)
CH_PASS=$(env_value "$CH_ENV_FILE" CLICKHOUSE_PASSWORD)
CH_DB=$(env_value "$CH_ENV_FILE" CLICKHOUSE_DB)
CH_DB=${CH_DB:-analytics}
CH_PORT=${CH_PORT:-$(env_value "$CH_ENV_FILE" CLICKHOUSE_HTTP_PORT)}
CH_PORT=${CH_PORT:-8123}

if [[ $# -gt 0 ]]; then
  QUERY=$1
else
  QUERY=$(cat)
fi

curl -sS --max-time 60 -G \
  "http://$CH_HOST:$CH_PORT/?user=$CH_USER&password=$CH_PASS&database=$CH_DB" \
  --data-urlencode "query=$QUERY"
