#!/bin/sh
set -eu

rdt=$1
presets=$2
workspace=$(mktemp -d)
trap 'rm -rf "$workspace"' EXIT

export XDG_STATE_HOME="$workspace/state"

rdt_clean() {
    env -i PATH= XDG_STATE_HOME="$XDG_STATE_HOME" "$rdt" "$@"
}

rdt_clean --version | grep -Eq '^rdt (dev|v[0-9]+\.[0-9]+\.[0-9]+)$'
rdt_clean --json --version | grep -Eq '"schema_version":1,"ok":true,"result":\{"version":"(dev|v[0-9]+\.[0-9]+\.[0-9]+)"\}'

mkdir "$workspace/catalog"
rdt_clean preset list > "$workspace/builtin-ids"
rdt_clean --json preset list > "$workspace/catalog.json" 2> "$workspace/json-stderr"
grep -Fq '"schema_version":1,"ok":true,"result":{"presets":[' "$workspace/catalog.json"
test ! -s "$workspace/json-stderr"

status=0
rdt_clean --json add redis --unknown > "$workspace/invalid-arguments.json" \
    2> "$workspace/json-stderr" || status=$?
test "$status" -eq 2
grep -Fq '"ok":false,"error":{"code":"invalid_arguments"' "$workspace/invalid-arguments.json"
test ! -s "$workspace/json-stderr"

status=0
rdt_clean --json preset validate redis --set port=70000 > "$workspace/invalid-preset.json" \
    2> "$workspace/json-stderr" || status=$?
test "$status" -eq 1
grep -Fq '"ok":false,"error":{"code":"preset_error"' "$workspace/invalid-preset.json"
test ! -s "$workspace/json-stderr"
for manifest in "$(dirname "$0")"/../internal/preset/builtin/*/preset.yaml; do
    directory=${manifest%/preset.yaml}
    id=${directory##*/}
    printf '%s\n' "$id" >> "$workspace/expected-ids"
    mkdir "$workspace/catalog/$id"
    rdt_clean preset show "$id" > /dev/null
    rdt_clean preset validate "$id"
    rdt_clean add "$id" -f "$workspace/catalog/$id/compose.yaml"
done
LC_ALL=C sort "$workspace/expected-ids" > "$workspace/sorted-ids"
cmp "$workspace/sorted-ids" "$workspace/builtin-ids"

rdt_clean preset list --preset-dir "$presets" > "$workspace/local-ids"
grep -Fxq 'example-web' "$workspace/local-ids"
rdt_clean preset show example-web --preset-dir "$presets" > "$workspace/show"
grep -Eq '^port +integer +false +false +8080 +1 +65535$' "$workspace/show"

# Preset IDs retained from the original catalog.
for id in nginx-proxy nginx-static nginx-spa apache-static apache-php traefik postgres mysql mariadb \
    mssql oracle mongodb redis valkey cassandra influxdb elasticsearch opensearch logstash filebeat \
    kibana kafka rabbitmq keycloak prometheus grafana zookeeper pgadmin phpmyadmin kafka-ui mongo-express seq; do
    test -s "$workspace/catalog/$id/compose.yaml"
done
for manifest in "$presets"/*/preset.yaml; do
    directory=${manifest%/preset.yaml}
    rdt_clean preset validate "${directory##*/}" --preset-dir "$presets"
done

rdt_clean add example-web --preset-dir "$presets" -f "$workspace/example.yaml" \
    --set image=nginx:stable-alpine --set port=8181 --set config_dir=./example-config
test -s "$workspace/example-config/default.conf"
grep -Fq './example-config/default.conf' "$workspace/example.yaml"

mkdir "$workspace/wizard-project"
wizard_project="$workspace/wizard-project"
printf '%s\n' './wizard-config' '' 8188 n | \
    rdt_clean wizard example-web --preset-dir "$presets" -f "$wizard_project/compose.yaml" \
        > "$wizard_project/wizard.out"
grep -Fq '+++ b/wizard-config/default.conf' "$wizard_project/wizard.out"
grep -Fq '8188:80' "$wizard_project/wizard.out"
grep -Fq 'Canceled. No files written.' "$wizard_project/wizard.out"
test ! -e "$wizard_project/compose.yaml"
test ! -e "$wizard_project/wizard-config"

printf '%s\n' '# keep this base' 'services: {app: {image: "alpine:3"}}' > "$wizard_project/base.yaml"
cp "$wizard_project/base.yaml" "$wizard_project/original.yaml"
printf '%s\n' './wizard-config' '' 8188 yes | \
    rdt_clean wizard example-web --preset-dir "$presets" -f "$wizard_project/compose.yaml" \
        --base "$wizard_project/base.yaml" > "$wizard_project/wizard.out"
cmp "$wizard_project/base.yaml" "$wizard_project/original.yaml"
grep -Fq 'Applied the Compose plan.' "$wizard_project/wizard.out"
test -s "$wizard_project/wizard-config/default.conf"
grep -Fq './wizard-config/default.conf' "$wizard_project/compose.yaml"
grep -Fq '8188:80' "$wizard_project/compose.yaml"

mkdir "$workspace/stdin-project"
stdin_project="$workspace/stdin-project"
printf '%s\n' '{"port":8187,"config_dir":"./stdin-config"}' | \
    rdt_clean --json add example-web --preset-dir "$presets" -f "$stdin_project/compose.yaml" \
        --params-stdin --dry-run > "$stdin_project/plan.json" 2> "$stdin_project/rdt.err"
grep -Fq '"status":"planned"' "$stdin_project/plan.json"
grep -Fq '8187:80' "$stdin_project/plan.json"
test ! -e "$stdin_project/compose.yaml"
test ! -e "$stdin_project/stdin-config"
test ! -s "$stdin_project/rdt.err"

printf '%s\n' '{"port":8187,"config_dir":"./stdin-config"}' | \
    rdt_clean --json add example-web --preset-dir "$presets" -f "$stdin_project/compose.yaml" \
        --params-stdin > "$stdin_project/applied.json"
grep -Fq '"status":"applied"' "$stdin_project/applied.json"
test -s "$stdin_project/stdin-config/default.conf"
grep -Fq './stdin-config/default.conf' "$stdin_project/compose.yaml"

printf '%s\n' '{"port":6380,"publish":true}' | rdt_clean --json preset validate redis --params-stdin \
    > "$stdin_project/validated.json"
grep -Fxq '{"schema_version":1,"ok":true,"result":{"preset":"redis","valid":true}}' "$stdin_project/validated.json"

status=0
printf '%s\n' '{} {"image":"synthetic-stdin-private-token"}' | \
    rdt_clean --json add redis -f "$stdin_project/rejected.yaml" --params-stdin \
        > "$stdin_project/rejected.json" 2> "$stdin_project/rdt.err" || status=$?
test "$status" -eq 2
grep -Fq '"code":"invalid_arguments"' "$stdin_project/rejected.json"
test ! -e "$stdin_project/rejected.yaml"
test ! -s "$stdin_project/rdt.err"
if grep -Fq 'synthetic-stdin-private-token' "$stdin_project/rejected.json"; then
    printf '%s\n' 'An invalid JSON input exposed a supplied value.' >&2
    exit 1
fi

rdt_clean add postgres -f "$workspace/postgres.yaml"
grep -Fq '${POSTGRES_PASSWORD:?set POSTGRES_PASSWORD}' "$workspace/postgres.yaml"
status=0
rdt_clean --json compose check -f "$workspace/postgres.yaml" \
    > "$workspace/compose-unavailable.json" 2> "$workspace/compose-check.err" || status=$?
test "$status" -eq 1
grep -Fq '"code":"compose_unavailable"' "$workspace/compose-unavailable.json"
test ! -s "$workspace/compose-check.err"

rdt_clean add nginx-proxy -f "$workspace/nginx.yaml" --set config_dir=./custom --dry-run > "$workspace/preview"
grep -Fq '+++ b/custom/nginx.conf' "$workspace/preview"
test ! -e "$workspace/custom"
test ! -e "$workspace/nginx.yaml"

rdt_clean add nginx-proxy -f "$workspace/nginx.yaml" --set config_dir=./custom
test -s "$workspace/custom/nginx.conf"
grep -Fq './custom/nginx.conf' "$workspace/nginx.yaml"

if rdt_clean add nginx-proxy -f "$workspace/invalid.yaml" \
    --set config_dir=./invalid --set port=70000 > "$workspace/invalid.out" 2> "$workspace/invalid.err"; then
    printf '%s\n' 'Expected an out-of-range port to fail.' >&2
    exit 1
fi
grep -Fq 'parameter "port" must be between 1 and 65535' "$workspace/invalid.err"
test ! -s "$workspace/invalid.out"
test ! -e "$workspace/invalid.yaml"
test ! -e "$workspace/invalid"

rdt_clean add redis -f "$workspace/redis.yaml"
rdt_clean add prometheus -f "$workspace/prometheus.yaml" --set config_dir=./prom-config
test -s "$workspace/prom-config/prometheus.yml"
grep -Fq './prom-config/prometheus.yml' "$workspace/prometheus.yaml"
grep -Fq '127.0.0.1:9090:9090' "$workspace/prometheus.yaml"

rdt_clean add rabbitmq -f "$workspace/rabbitmq.yaml" --set config_dir=./rabbit-default
test -s "$workspace/rabbit-default/rabbitmq.conf"
grep -Fq '${RABBITMQ_PASSWORD:?set RABBITMQ_PASSWORD}' "$workspace/rabbitmq.yaml"
rdt_clean add rabbitmq -f "$workspace/rabbit-rpc.yaml" \
    --set config_dir=./rabbit-rpc --set definitions_file=./rpc-definitions.json
grep -Fq 'definitions.local.path = /etc/rabbitmq/definitions.json' "$workspace/rabbit-rpc/rabbitmq.conf"
grep -Fq './rpc-definitions.json' "$workspace/rabbit-rpc.yaml"
test ! -e "$workspace/rpc-definitions.json"

rdt_clean add caddy -f "$workspace/caddy.yaml" --set upstream=wiremock:8080
grep -Fq '127.0.0.1:8081:80' "$workspace/caddy.yaml"
grep -Fq './caddy/Caddyfile' "$workspace/caddy.yaml"
grep -Fq 'reverse_proxy "wiremock:8080"' "$workspace/caddy/Caddyfile"
rdt_clean add caddy -f "$workspace/caddy-public.yaml" --set config_dir=./public-caddy \
    --set domain=app.example.test
grep -Fq '443:443' "$workspace/caddy-public.yaml"
grep -Fq 'app.example.test' "$workspace/public-caddy/Caddyfile"

rdt_clean add mysql -f "$workspace/mysql.yaml"
grep -Fq 'mysql-data:/var/lib/mysql' "$workspace/mysql.yaml"
rdt_clean add wiremock -f "$workspace/wiremock.yaml"
grep -Fq './wiremock/hello.json' "$workspace/wiremock.yaml"
grep -Fq '/hello' "$workspace/wiremock/hello.json"
rdt_clean add nats -f "$workspace/nats.yaml"
grep -Fq '127.0.0.1:8222' "$workspace/nats/nats.conf"
if grep -Fq 'jetstream {' "$workspace/nats/nats.conf"; then
    printf '%s\n' 'JetStream must be enabled explicitly.' >&2
    exit 1
fi
rdt_clean add nats -f "$workspace/jetstream.yaml" --set config_dir=./jetstream --set jetstream=true
grep -Fq 'nats-data:/data' "$workspace/jetstream.yaml"
grep -Fq 'store_dir: "/data"' "$workspace/jetstream/nats.conf"

if grep -Fq 'ports:' "$workspace/redis.yaml" "$workspace/rabbitmq.yaml" "$workspace/rabbit-rpc.yaml" \
    "$workspace/mysql.yaml" "$workspace/wiremock.yaml" "$workspace/nats.yaml" "$workspace/jetstream.yaml"; then
    printf '%s\n' 'Data, messaging and test services must stay internal by default.' >&2
    exit 1
fi

mkdir "$workspace/project"
project="$workspace/project"
printf 'services:\n  app:\n    image: nginx:stable-alpine\n    ports: ["127.0.0.1:8080:80"]\n' > "$project/compose.yaml"
cp "$project/compose.yaml" "$project/base-before.yaml"
rdt_clean add nginx-proxy --base "$project/compose.yaml" -f "$project/compose.dev.yaml" \
    --set config_dir=./proxy --set upstream=app:80 --dry-run > "$project/override.diff"
grep -Fq '+++ b/compose.dev.yaml' "$project/override.diff"
test ! -e "$project/compose.dev.yaml"
test ! -e "$project/proxy"
rdt_clean add nginx-proxy --base "$project/compose.yaml" -f "$project/compose.dev.yaml" \
    --set config_dir=./proxy --set upstream=app:80
cmp "$project/base-before.yaml" "$project/compose.yaml"
test -s "$project/proxy/nginx.conf"
grep -Fq './proxy/nginx.conf' "$project/compose.dev.yaml"

rdt_clean compose override app --base "$project/compose.yaml" -f "$project/compose.prod.yaml" \
    --image nginx:alpine --clear-ports --dry-run > "$project/service-override.diff"
grep -Fq 'ports: !reset []' "$project/service-override.diff"
test ! -e "$project/compose.prod.yaml"
rdt_clean compose override app --base "$project/compose.yaml" -f "$project/compose.prod.yaml" \
    --image nginx:alpine --clear-ports
cmp "$project/base-before.yaml" "$project/compose.yaml"

mkdir "$workspace/alternate"
alternate="$workspace/alternate"
rdt_clean add nginx-spa -f "$alternate/compose.yaml" --set site_dir=./ui/site --set config_dir=./ui
test -s "$alternate/ui/site/index.html"
grep -Fq './ui/site' "$alternate/compose.yaml"
grep -Fq './ui/default.conf' "$alternate/compose.yaml"
grep -Fq 'try_files $uri $uri/ /index.html;' "$alternate/ui/default.conf"
grep -Fq 'KAFKA_ADVERTISED_LISTENERS: INTERNAL://kafka:9092' "$workspace/catalog/kafka/compose.yaml"
rdt_clean add kafka -f "$alternate/kafka.yaml" \
    --set publish=true --set port=19092 --set internal_port=29092
grep -Fq '127.0.0.1:19092:9094' "$alternate/kafka.yaml"
grep -Fq 'KAFKA_LISTENERS: INTERNAL://:29092,CONTROLLER://:9093,EXTERNAL://:9094' "$alternate/kafka.yaml"
grep -Fq 'INTERNAL://kafka:29092,EXTERNAL://localhost:19092' "$alternate/kafka.yaml"
grep -Fq -- '--bootstrap-server localhost:29092' "$alternate/kafka.yaml"

printf '%s\n' '{"internal_port":9094}' | \
    rdt_clean add kafka -f "$alternate/kafka-unpublished.yaml" --params-stdin
grep -Fq 'KAFKA_ADVERTISED_LISTENERS: INTERNAL://kafka:9094' "$alternate/kafka-unpublished.yaml"
grep -Fq -- '--bootstrap-server localhost:9094' "$alternate/kafka-unpublished.yaml"

for settings in 9093:false 9094:true; do
    status=0
    rdt_clean --json add kafka -f "$workspace/kafka-invalid.yaml" \
        --set "internal_port=${settings%:*}" --set "publish=${settings#*:}" \
        > "$workspace/kafka-error.json" || status=$?
    test "$status" -eq 1
    grep -Fq '"code":"preset_error"' "$workspace/kafka-error.json"
    grep -Fq 'parameter \"internal_port\" conflicts with the selected preset settings' "$workspace/kafka-error.json"
    test ! -e "$workspace/kafka-invalid.yaml"
done
rdt_clean add logstash -f "$alternate/logstash.yaml" --set elasticsearch_url=http://elasticsearch:9200
grep -Fq 'elasticsearch {' "$alternate/logstash/logstash.conf"
rdt_clean add filebeat -f "$alternate/filebeat.yaml" --set logstash_address=logstash:5044
grep -Fq 'output.logstash:' "$alternate/filebeat/filebeat.yml"
test -s "$alternate/filebeat/logs/example.log"
rdt_clean add filebeat -f "$alternate/filebeat-elastic.yaml" \
    --set config_dir=./elastic-beat --set logs_dir=./elastic-logs --set elasticsearch_url=http://elasticsearch:9200
grep -Fq 'output.elasticsearch:' "$alternate/elastic-beat/filebeat.yml"
grep -Fq './elastic-logs' "$alternate/filebeat-elastic.yaml"

mkdir "$workspace/remove"
remove_project="$workspace/remove"
cat > "$remove_project/compose.yaml" <<'YAML'
# user-owned comment
services:
  cache:
    image: redis:8-alpine
    environment: {TOKEN: synthetic-remove-secret}
    volumes: [cache-data:/data]
  app:
    image: alpine:3
    depends_on: [cache]
volumes:
  cache-data: {}
YAML
printf '%s\n' 'existing config' > "$remove_project/existing.conf"
printf '%s\n' 'CACHE_TOKEN=preserve-this' > "$remove_project/.env"
cp "$remove_project/compose.yaml" "$remove_project/before.yaml"
rdt_clean --json remove cache -f "$remove_project/compose.yaml" --dry-run > "$remove_project/plan.json"
grep -Fq '"status":"planned"' "$remove_project/plan.json"
grep -Fq '"service_present":false,"dependents":["app"]' "$remove_project/plan.json"
grep -Fq -- '-[redacted]' "$remove_project/plan.json"
if grep -Fq 'synthetic-remove-secret' "$remove_project/plan.json"; then
    printf '%s\n' 'The remove preview exposed existing Compose content.' >&2
    exit 1
fi
cmp "$remove_project/before.yaml" "$remove_project/compose.yaml"
rdt_clean --json remove cache -f "$remove_project/compose.yaml" > "$remove_project/applied.json"
grep -Fq '"status":"applied"' "$remove_project/applied.json"
grep -Fxq '# user-owned comment' "$remove_project/compose.yaml"
grep -Fxq '  cache-data: {}' "$remove_project/compose.yaml"
grep -Fxq '    depends_on: [cache]' "$remove_project/compose.yaml"
grep -Fxq 'existing config' "$remove_project/existing.conf"
grep -Fxq 'CACHE_TOKEN=preserve-this' "$remove_project/.env"
if grep -Eq '^  cache:' "$remove_project/compose.yaml"; then
    printf '%s\n' 'The selected service entry still exists.' >&2
    exit 1
fi

cat > "$remove_project/override.yaml" <<'YAML'
services:
  cache:
    image: redis:8
  oneoff:
    image: alpine:3
YAML
rdt_clean --json remove cache --base "$remove_project/before.yaml" -f "$remove_project/override.yaml" \
    > "$remove_project/base-service.json"
grep -Fq '"scope":"override","service_present":true,"dependents":["app"]' "$remove_project/base-service.json"
rdt_clean --json remove oneoff --base "$remove_project/before.yaml" -f "$remove_project/override.yaml" \
    > "$remove_project/override-service.json"
grep -Fq '"scope":"override","service_present":false' "$remove_project/override-service.json"
if grep -Eq '^  (cache|oneoff):' "$remove_project/override.yaml"; then
    printf '%s\n' 'The selected override entry still exists.' >&2
    exit 1
fi
grep -Fxq '  cache:' "$remove_project/before.yaml"

# Simulate a clean checkout containing only the bundle and its outputs.
portable="$workspace/portable"
checkout="$workspace/checkout"
mkdir "$portable" "$checkout"
cat > "$portable/stack.yaml" <<'YAML'
format_version: 1
presets:
  - id: redis
    params:
      image: redis:8-alpine@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
  - id: prometheus
    params: {publish: false}
YAML
rdt_clean add --bundle "$portable/stack.yaml" --no-history -f "$portable/compose.yaml" >/dev/null
cp "$portable/stack.yaml" "$portable/compose.yaml" "$checkout/"
cp -R "$portable/prometheus" "$checkout/"
verify_checkout() {
    env -i PATH= XDG_STATE_HOME="$checkout/stack.yaml" "$rdt" --json bundle verify \
        "$checkout/stack.yaml" -f "$checkout/compose.yaml"
}
verify_checkout > "$workspace/verified.json"
grep -Fq '"ok":true' "$workspace/verified.json"
printf '%s\n' '# private drift marker' >> "$checkout/prometheus/prometheus.yml"
status=0
verify_checkout > "$workspace/changed.json" || status=$?
test "$status" -eq 1
grep -Fq '"status":"changed"' "$workspace/changed.json"
if grep -Fq 'private drift marker' "$workspace/changed.json"; then
    echo 'Verification exposed generated file contents.' >&2
    exit 1
fi
cmp "$portable/compose.yaml" "$checkout/compose.yaml"
cmp "$portable/stack.yaml" "$checkout/stack.yaml"
test ! -e "$checkout/.rdt-cleanup"

if docker compose version >/dev/null 2>&1; then
    docker compose -f "$portable/compose.yaml" config --no-interpolate --quiet
    docker compose -f "$remove_project/before.yaml" -f "$remove_project/override.yaml" config --services \
        > "$remove_project/effective.txt"
    grep -Fxq 'cache' "$remove_project/effective.txt"
    if grep -Fxq 'oneoff' "$remove_project/effective.txt"; then
        printf '%s\n' 'The override-only service still exists in the effective model.' >&2
        exit 1
    fi
    mkdir "$workspace/check"
    check="$workspace/check"
    unset RDT_SMOKE_UNSET_A RDT_SMOKE_UNSET_Z RDT_SMOKE_CHECK_TOKEN RDT_SMOKE_MISSING_DOTENV
    : > "$check/empty.env"
    cat > "$check/legacy.yaml" <<'YAML'
services:
  app:
    image: alpine:3
    environment:
      A: '${RDT_SMOKE_UNSET_Z}'
      B: '${RDT_SMOKE_UNSET_A}'
      C: '${RDT_SMOKE_UNSET_A}'
      DEFAULT: '${RDT_SMOKE_WITH_DEFAULT:-fallback}'
      RUNTIME: '$${RDT_SMOKE_RUNTIME}'
YAML
    status=0
    docker compose --env-file "$check/empty.env" -f "$check/legacy.yaml" config --quiet \
        > "$check/compose.out" 2> "$check/compose.err"
    grep -Fq 'Defaulting to a blank string' "$check/compose.err"
    "$rdt" --json compose check -f "$check/legacy.yaml" --env-file "$check/empty.env" \
        > "$check/legacy.json" 2> "$check/rdt.err" || status=$?
    test "$status" -eq 1
    grep -Fq '"missing_variables":["RDT_SMOKE_UNSET_A","RDT_SMOKE_UNSET_Z"]' "$check/legacy.json"
    grep -Fq '"code":"missing_variables"' "$check/legacy.json"
    test ! -s "$check/rdt.err"

    status=0
    env -u POSTGRES_USER -u POSTGRES_PASSWORD -u POSTGRES_DB "$rdt" --json compose check \
        -f "$workspace/postgres.yaml" --env-file "$check/empty.env" > "$check/postgres.json" || status=$?
    test "$status" -eq 1
    grep -Fq '"code":"missing_variables"' "$check/postgres.json"
    grep -Eq '"missing_variables":\["POSTGRES_(USER|PASSWORD|DB)"\]' "$check/postgres.json"

    cat > "$check/base.yaml" <<'YAML'
services:
  app:
    image: alpine:3
    depends_on: [absent]
    environment:
      TOKEN: '${RDT_SMOKE_CHECK_TOKEN:?private diagnostic marker}'
YAML
    cat > "$check/overlay.yaml" <<'YAML'
services:
  app:
    depends_on: !reset []
YAML
    printf '%s\n' 'RDT_SMOKE_CHECK_TOKEN=synthetic-compose-secret' > "$check/project.env"
    cp "$check/base.yaml" "$check/original-base"
    cp "$check/overlay.yaml" "$check/original-overlay"
    cp "$check/project.env" "$check/original-env"

    status=0
    "$rdt" --json compose check -f "$check/base.yaml" -f "$check/overlay.yaml" --env-file "$check/empty.env" \
        > "$check/required.json" 2> "$check/rdt.err" || status=$?
    test "$status" -eq 1
    grep -Fq '"missing_variables":["RDT_SMOKE_CHECK_TOKEN"]' "$check/required.json"
    test ! -s "$check/rdt.err"

    cat > "$check/required.env" <<'ENV'
TOKEN=${RDT_SMOKE_MISSING_DOTENV:?private diagnostic marker}
ENV
    status=0
    "$rdt" --json compose check -f "$check/base.yaml" --env-file "$check/required.env" \
        > "$check/dotenv.json" 2> "$check/rdt.err" || status=$?
    test "$status" -eq 1
    grep -Fq '"missing_variables":["RDT_SMOKE_MISSING_DOTENV"]' "$check/dotenv.json"
    test ! -s "$check/rdt.err"

    env -u DOCKER_CONTEXT DOCKER_HOST="unix://$check/no-daemon.sock" "$rdt" --json compose check \
        -f "$check/base.yaml" -f "$check/overlay.yaml" --env-file "$check/project.env" > "$check/valid.json"
    grep -Fxq '{"schema_version":1,"ok":true,"result":{"valid":true}}' "$check/valid.json"
    status=0
    "$rdt" --json compose check -f "$check/overlay.yaml" -f "$check/base.yaml" --env-file "$check/project.env" \
        > "$check/invalid.json" 2> "$check/rdt.err" || status=$?
    test "$status" -eq 1
    grep -Fq '"code":"invalid_compose"' "$check/invalid.json"
    test ! -s "$check/rdt.err"
    if grep -Fq -e 'synthetic-compose-secret' -e 'private diagnostic marker' "$check"/*.json; then
        printf '%s\n' 'Compose check exposed a value or raw diagnostic.' >&2
        exit 1
    fi
    cmp "$check/original-base" "$check/base.yaml"
    cmp "$check/original-overlay" "$check/overlay.yaml"
    cmp "$check/original-env" "$check/project.env"

    cat > "$workspace/catalog.env" <<'ENV'
ELASTIC_PASSWORD=smoke
FILEBEAT_ELASTICSEARCH_USER=smoke
FILEBEAT_ELASTICSEARCH_PASSWORD=smoke
GRAFANA_USER=smoke
GRAFANA_PASSWORD=smoke
INFLUXDB_ADMIN_TOKEN=smoke
INFLUXDB_PASSWORD=smoke
INFLUXDB_USER=smoke
KEYCLOAK_ADMIN=smoke
KEYCLOAK_ADMIN_PASSWORD=smoke
KIBANA_ENCRYPTION_KEY=smoke
KIBANA_SYSTEM_PASSWORD=smoke
LOGSTASH_ELASTICSEARCH_USER=smoke
LOGSTASH_ELASTICSEARCH_PASSWORD=smoke
MARIADB_DATABASE=smoke
MARIADB_PASSWORD=smoke
MARIADB_ROOT_PASSWORD=smoke
MARIADB_USER=smoke
MONGO_EXPRESS_PASSWORD=smoke
MONGO_EXPRESS_USER=smoke
MONGO_PASSWORD=smoke
MONGO_URL=mongodb://smoke:smoke@mongodb:27017/
MONGO_USER=smoke
MSSQL_ACCEPT_EULA=Y
MSSQL_SA_PASSWORD=smoke
MYSQL_DATABASE=smoke
MYSQL_PASSWORD=smoke-app
MYSQL_ROOT_PASSWORD=smoke-root
MYSQL_USER=smoke
OPENSEARCH_PASSWORD=smoke
ORACLE_PASSWORD=smoke
PGADMIN_EMAIL=smoke@example.test
PGADMIN_PASSWORD=smoke
POSTGRES_DB=smoke
POSTGRES_PASSWORD=smoke
POSTGRES_USER=smoke
RABBITMQ_PASSWORD=smoke
RABBITMQ_USER=smoke
SEQ_ACCEPT_EULA=Y
SEQ_ADMIN_PASSWORD=smoke
ENV
    for compose in "$workspace/catalog"/*/compose.yaml "$alternate"/*.yaml; do
        docker compose --env-file "$workspace/catalog.env" -f "$compose" config --quiet
    done
    for id in elasticsearch mssql opensearch; do
        docker compose --env-file "$workspace/catalog.env" -f "$workspace/catalog/$id/compose.yaml" \
            config --format json > "$workspace/$id.json"
        probe=$(grep -E 'curl -fk?sS|/opt/mssql-tools18/bin/sqlcmd' "$workspace/$id.json")
        if printf '%s\n' "$probe" | grep -Fq '\n'; then
            printf '%s does not have a single healthcheck command.\n' "$id" >&2
            exit 1
        fi
    done
    docker compose -f "$workspace/example.yaml" config --quiet
    docker compose -f "$stdin_project/compose.yaml" config --quiet
    docker compose -f "$wizard_project/base.yaml" -f "$wizard_project/compose.yaml" config --quiet
    docker compose -f "$workspace/rabbit-rpc.yaml" config --quiet
    docker compose -f "$workspace/caddy-public.yaml" config --quiet
    docker compose -f "$workspace/jetstream.yaml" config --quiet
    docker compose -f "$project/compose.yaml" -f "$project/compose.dev.yaml" config --quiet
    services=$(docker compose -f "$project/compose.yaml" -f "$project/compose.dev.yaml" config --services)
    printf '%s\n' "$services" | grep -Fxq 'app'
    printf '%s\n' "$services" | grep -Fxq 'nginx-proxy'
    test "$(docker compose -f "$project/compose.yaml" -f "$project/compose.prod.yaml" config --images)" = 'nginx:alpine'
    docker compose -f "$project/compose.yaml" -f "$project/compose.prod.yaml" config --format json > "$project/merged.json"
    if grep -Fq '"ports":' "$project/merged.json"; then
        printf '%s\n' 'The service override did not remove the published ports.' >&2
        exit 1
    fi
    printf '%s\n' 'Docker Compose accepted the catalog and applied both generated overrides.'
elif [ "${RDT_REQUIRE_COMPOSE:-0}" = "1" ]; then
    printf '%s\n' 'Docker Compose CLI is required for Compose validation.' >&2
    exit 1
else
    printf '%s\n' 'Docker Compose CLI unavailable. Skipped Compose validation.'
fi
printf '%s\n' 'All shipped presets passed the compiled CLI smoke test with an empty PATH.'
