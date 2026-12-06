#!/bin/sh
set -eu

rdt=$1
presets=$2
workspace=$(mktemp -d)
trap 'rm -rf "$workspace"' EXIT

for manifest in "$(dirname "$0")"/../internal/preset/builtin/*/preset.yaml; do
    directory=${manifest%/preset.yaml}
    env -i PATH= "$rdt" preset validate "${directory##*/}"
done
for manifest in "$presets"/*/preset.yaml; do
    directory=${manifest%/preset.yaml}
    env -i PATH= "$rdt" preset validate "${directory##*/}" --preset-dir "$presets"
done

env -i PATH= "$rdt" add example-web --preset-dir "$presets" -f "$workspace/example.yaml" \
    --set image=nginx:stable-alpine --set port=8181 --set config_dir=./example-config
test -s "$workspace/example-config/default.conf"
grep -Fq './example-config/default.conf' "$workspace/example.yaml"

env -i PATH= "$rdt" add postgres -f "$workspace/postgres.yaml"
grep -Fq '${POSTGRES_PASSWORD}' "$workspace/postgres.yaml"

env -i PATH= "$rdt" add nginx-proxy -f "$workspace/nginx.yaml" --set config_dir=./custom --dry-run > "$workspace/preview"
grep -Fq '+++ b/custom/nginx.conf' "$workspace/preview"
test ! -e "$workspace/custom"
test ! -e "$workspace/nginx.yaml"

env -i PATH= "$rdt" add nginx-proxy -f "$workspace/nginx.yaml" --set config_dir=./custom
test -s "$workspace/custom/nginx.conf"
grep -Fq './custom/nginx.conf' "$workspace/nginx.yaml"

if env -i PATH= "$rdt" add nginx-proxy -f "$workspace/invalid.yaml" \
    --set config_dir=./invalid --set port=70000 > "$workspace/invalid.out" 2> "$workspace/invalid.err"; then
    printf '%s\n' 'Expected an out-of-range port to fail.' >&2
    exit 1
fi
grep -Fq 'parameter "port" must be between 1 and 65535' "$workspace/invalid.err"
test ! -s "$workspace/invalid.out"
test ! -e "$workspace/invalid.yaml"
test ! -e "$workspace/invalid"

env -i PATH= "$rdt" add redis -f "$workspace/redis.yaml"
env -i PATH= "$rdt" add prometheus -f "$workspace/prometheus.yaml" --set config_dir=./prom-config
test -s "$workspace/prom-config/prometheus.yml"
grep -Fq './prom-config/prometheus.yml' "$workspace/prometheus.yaml"
grep -Fq '127.0.0.1:9090:9090' "$workspace/prometheus.yaml"

env -i PATH= "$rdt" add rabbitmq -f "$workspace/rabbitmq.yaml" --set config_dir=./rabbit-default
test -s "$workspace/rabbit-default/rabbitmq.conf"
grep -Fq '${RABBITMQ_PASSWORD:?set RABBITMQ_PASSWORD}' "$workspace/rabbitmq.yaml"
env -i PATH= "$rdt" add rabbitmq -f "$workspace/rabbit-rpc.yaml" \
    --set config_dir=./rabbit-rpc --set definitions_file=./rpc-definitions.json
grep -Fq 'definitions.local.path = /etc/rabbitmq/definitions.json' "$workspace/rabbit-rpc/rabbitmq.conf"
grep -Fq './rpc-definitions.json' "$workspace/rabbit-rpc.yaml"
test ! -e "$workspace/rpc-definitions.json"
if grep -Fq 'ports:' "$workspace/redis.yaml" "$workspace/rabbitmq.yaml" "$workspace/rabbit-rpc.yaml"; then
    printf '%s\n' 'Redis and RabbitMQ ports must be internal by default.' >&2
    exit 1
fi

mkdir "$workspace/project"
project="$workspace/project"
printf 'services:\n  app:\n    image: nginx:stable-alpine\n    ports: ["127.0.0.1:8080:80"]\n' > "$project/compose.yaml"
cp "$project/compose.yaml" "$project/base-before.yaml"
env -i PATH= "$rdt" add nginx-proxy --base "$project/compose.yaml" -f "$project/compose.dev.yaml" \
    --set config_dir=./proxy --set upstream=app:80 --dry-run > "$project/override.diff"
grep -Fq '+++ b/compose.dev.yaml' "$project/override.diff"
test ! -e "$project/compose.dev.yaml"
test ! -e "$project/proxy"
env -i PATH= "$rdt" add nginx-proxy --base "$project/compose.yaml" -f "$project/compose.dev.yaml" \
    --set config_dir=./proxy --set upstream=app:80
cmp "$project/base-before.yaml" "$project/compose.yaml"
test -s "$project/proxy/nginx.conf"
grep -Fq './proxy/nginx.conf' "$project/compose.dev.yaml"

env -i PATH= "$rdt" compose override app --base "$project/compose.yaml" -f "$project/compose.prod.yaml" \
    --image nginx:alpine --clear-ports --dry-run > "$project/service-override.diff"
grep -Fq 'ports: !reset []' "$project/service-override.diff"
test ! -e "$project/compose.prod.yaml"
env -i PATH= "$rdt" compose override app --base "$project/compose.yaml" -f "$project/compose.prod.yaml" \
    --image nginx:alpine --clear-ports
cmp "$project/base-before.yaml" "$project/compose.yaml"

if docker compose version >/dev/null 2>&1; then
    docker compose -f "$workspace/example.yaml" config --quiet
    docker compose -f "$workspace/nginx.yaml" config --quiet
    POSTGRES_USER=smoke POSTGRES_PASSWORD=smoke POSTGRES_DB=smoke \
        docker compose -f "$workspace/postgres.yaml" config --quiet
    docker compose -f "$workspace/redis.yaml" config --quiet
    docker compose -f "$workspace/prometheus.yaml" config --quiet
    RABBITMQ_USER=smoke RABBITMQ_PASSWORD=smoke \
        docker compose -f "$workspace/rabbitmq.yaml" config --quiet
    docker compose -f "$workspace/rabbit-rpc.yaml" config --quiet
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
else
    printf '%s\n' 'Docker Compose CLI unavailable. Skipped Compose validation.'
fi
printf '%s\n' 'All shipped presets passed the compiled CLI smoke test with an empty PATH.'
