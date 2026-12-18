#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."
if (($# == 0)); then
    set -- cassandra opensearch pgadmin phpmyadmin kafka-ui mongo-express kibana filebeat keycloak oracle mssql seq
fi
for id in "$@"; do
    case "$id" in
        cassandra|opensearch|pgadmin|phpmyadmin|kafka-ui|mongo-express|kibana|filebeat|keycloak|oracle|mssql|seq) ;;
        *) printf 'Unsupported preset: %s\n' "$id" >&2; exit 2 ;;
    esac
done

docker compose version >/dev/null
docker info >/dev/null
make build
umask 077
export COMPOSE_PARALLEL_LIMIT=1
report=$(mktemp -d "${TMPDIR:-/tmp}/rdt-serial.XXXXXX")
report=$(cd "$report" && pwd -P)
run_id=$(printf '%s' "${report##*.}" | tr '[:upper:]' '[:lower:]')
printf 'Reports: %s\n' "$report"

# Use synthetic values with the minimum length and complexity required by the images.
export ELASTIC_PASSWORD='RdtSmoke!Elastic2026'
export KIBANA_SYSTEM_PASSWORD='RdtSmoke!Kibana2026'
export KIBANA_ENCRYPTION_KEY='RdtSmokeLocalKibanaEncryptionKey01'
export POSTGRES_DB=rdt_test POSTGRES_USER=rdt_test POSTGRES_PASSWORD='RdtSmoke!Postgres2026'
export KEYCLOAK_ADMIN=rdt_admin KEYCLOAK_ADMIN_PASSWORD='RdtSmoke!Keycloak2026'
export PGADMIN_EMAIL=rdt@example.com PGADMIN_PASSWORD='RdtSmoke!Pgadmin2026'
export MYSQL_DATABASE=rdt_test MYSQL_USER=rdt_test MYSQL_PASSWORD='RdtSmoke!Mysql2026'
export MYSQL_ROOT_PASSWORD='RdtSmoke!MysqlRoot2026'
export MONGO_USER=rdt_test MONGO_PASSWORD='RdtSmokeMongo2026'
export MONGO_URL='mongodb://rdt_test:RdtSmokeMongo2026@mongodb:27017/?authSource=admin'
export MONGO_EXPRESS_USER=rdt_test MONGO_EXPRESS_PASSWORD='RdtSmoke!MongoExpress2026'
export OPENSEARCH_PASSWORD='RdtSmoke!Search2026' ORACLE_PASSWORD='RdtSmokeOracle2026'
export MSSQL_SA_PASSWORD='RdtSmoke!SqlServer2026' SEQ_ADMIN_PASSWORD='RdtSmoke!Seq2026'

compose() {
    docker compose --env-file /dev/null -p "$project" -f "$base" -f "$override" "$@"
}

add_preset() {
    local service=$1 key image
    shift
    key=RDT_TEST_$(printf '%s' "$service" | tr '[:lower:]-' '[:upper:]_')_IMAGE
    image=${!key:-}
    if [[ -n "$image" ]]; then
        set -- "$@" --set "image=$image"
    fi
    bin/rdt add "$service" --no-history -f "$base" "$@"
}

start_service() {
    local service=$1 image
    image=$(compose config --images "$service")
    printf 'Starting %s (%s)\n' "$service" "$image"
    if ! docker image inspect "$image" >/dev/null 2>&1; then
        compose pull "$service" || return
    fi
    compose up -d --wait --wait-timeout 240 --pull never "$service"
}

wait_http() {
    local address=$1 path=$2 deadline=$((SECONDS + 90))
    shift 2
    until curl --noproxy '*' -fsS --max-time 4 "$@" "http://$address$path" > "$case_dir/response" &&
        { [[ -z "$probe" ]] || jq -e "$probe" "$case_dir/response" >/dev/null; }; do
        if ((SECONDS >= deadline)); then
            printf 'HTTP readiness timed out for %s\n' "$path" >&2
            return 1
        fi
        sleep 2
    done
}

check_delivery() {
    local marker="rdt$run_id" deadline=$((SECONDS + 90))
    # Filebeat fingerprints the first 64 bytes before ingesting a new file.
    printf '%s Filebeat delivery check through Logstash to the isolated Elasticsearch project\n' "$marker" > "$case_dir/filebeat/logs/check.log" || return
    chmod 644 "$case_dir/filebeat/logs/check.log" || return
    # shellcheck disable=SC2016
    until compose exec -T elasticsearch sh -ec '
        curl -fsS --max-time 5 -u "elastic:$ELASTIC_PASSWORD" \
            "http://127.0.0.1:9200/_search?q=message:$1&filter_path=hits.hits._source.message"
    ' sh "$marker" </dev/null | grep -Fq "$marker"; do
        if ((SECONDS >= deadline)); then
            printf 'Filebeat event did not reach Elasticsearch through Logstash.\n' >&2
            return 1
        fi
        sleep 2
    done
}

# Invoked by the EXIT trap in run_case.
# shellcheck disable=SC2329
cleanup() {
    local status=$?
    trap - EXIT
    compose ps -a || true
    if ((status != 0)); then
        compose logs --no-color --tail 80 || true
    fi
    if ! compose down --timeout 15 --volumes --remove-orphans; then
        printf 'Cleanup failed. Stopping the run to avoid overlapping projects.\n' >&2
        exit 125
    fi
    exit "$status"
}

run_case() (
    local id=$1 case_dir=$2 project="rdt-serial-$run_id-$1"
    local base="$case_dir/compose.yaml" override="$case_dir/override.yaml"
    local dep="" port="" path="" platform="" address probe=""
    local -a http_args=()

    case "$id" in
        pgadmin) port=80; path=/misc/ping ;;
        phpmyadmin) dep=mysql; port=80; path=/ ;;
        kafka-ui)
            dep=kafka; port=8080; path=/api/clusters
            probe='any(.[]; .name == "local" and .status == "ONLINE" and .brokerCount == 1)'
            ;;
        mongo-express)
            dep=mongodb; port=8081; path=/
            http_args=(--user "$MONGO_EXPRESS_USER:$MONGO_EXPRESS_PASSWORD")
            ;;
        kibana) dep=elasticsearch; port=5601; path=/api/status; probe='.status.overall.level == "available"' ;;
        filebeat) dep=elasticsearch ;;
        keycloak) dep=postgres; port=8080; path=/realms/master/.well-known/openid-configuration ;;
        oracle|mssql) platform=linux/amd64 ;;
        seq) port=80; path=/health ;;
    esac

    if [[ "$id" == mssql && ${MSSQL_ACCEPT_EULA:-} != Y ]] ||
       [[ "$id" == seq && ${SEQ_ACCEPT_EULA:-} != Y ]]; then
        printf 'License acceptance is required for %s.\n' "$id" >&2
        return 3
    fi

    if [[ "$id" == filebeat ]]; then
        export LOGSTASH_ELASTICSEARCH_USER=elastic LOGSTASH_ELASTICSEARCH_PASSWORD="$ELASTIC_PASSWORD"
        add_preset logstash --set publish=false --set elasticsearch_url=http://elasticsearch:9200 || return
        add_preset filebeat --set publish=false --set logstash_address=logstash:5044 || return
        # The non-root containers need to read these fixtures inside the private report directory.
        chmod 644 "$case_dir/logstash/logstash.conf" "$case_dir/filebeat/filebeat.yml" || return
        chmod 755 "$case_dir/filebeat/logs" || return
    else
        add_preset "$id" --set publish=false || return
    fi
    if [[ "$dep" == postgres ]]; then
        add_preset "$dep" || return
    elif [[ -n "$dep" ]]; then
        add_preset "$dep" --set publish=false || return
    fi
    if [[ -n "$probe" ]]; then
        command -v jq >/dev/null || { echo "jq is required for $id" >&2; return 1; }
    fi
    if [[ -n "$port" ]]; then
        printf 'services:\n  %s:\n    ports:\n      - target: %s\n        host_ip: 127.0.0.1\n' "$id" "$port" > "$override"
    elif [[ -n "$platform" ]]; then
        printf 'services:\n  %s:\n    platform: %s\n' "$id" "$platform" > "$override"
    else
        printf 'services: {}\n' > "$override"
    fi

    if [[ "$dep" == postgres ]]; then
        printf '  postgres:\n    ports: !reset []\n' >> "$override"
    fi

    trap cleanup EXIT
    trap 'exit 130' INT
    trap 'exit 143' TERM

    compose config --quiet || return
    if [[ -n "$dep" ]]; then
        start_service "$dep" || return
    fi
    if [[ "$id" == kibana ]]; then
        # The container shell expands the password variables.
        # shellcheck disable=SC2016
        compose exec -T -e KIBANA_SYSTEM_PASSWORD elasticsearch sh -ec '
            curl -fsS -u "elastic:$ELASTIC_PASSWORD" -H "Content-Type: application/json" \
                -d "{\"password\": \"$KIBANA_SYSTEM_PASSWORD\"}" \
                http://127.0.0.1:9200/_security/user/kibana_system/_password
        ' </dev/null || return
    elif [[ "$id" == filebeat ]]; then
        start_service logstash || return
    fi

    start_service "$id" || return
    if [[ "$id" == filebeat ]]; then
        check_delivery || return
    fi
    if [[ -n "$port" ]]; then
        address=$(compose port "$id" "$port") || return
        wait_http "$address" "$path" ${http_args[@]+"${http_args[@]}"} || return
        case "$id" in
            kafka-ui)
                probe='has("topics")'
                wait_http "$address" /api/clusters/local/topics || return
                ;;
            keycloak) grep -q '"issuer"' "$case_dir/response" || return ;;
        esac
    fi
)

failed=0
printf 'preset\tresult\tseconds\n' > "$report/summary.tsv"
for id in "$@"; do
    case_dir="$report/$id"
    mkdir "$case_dir"
    start=$SECONDS
    printf 'Testing %s\n' "$id"
    status=0
    run_case "$id" "$case_dir" > "$case_dir/run.log" 2>&1 || status=$?
    case "$status" in
        0) result=PASS ;;
        3) result=SKIP; failed=1 ;;
        *) result=FAIL; failed=1 ;;
    esac
    printf '%s\t%s\t%s\n' "$id" "$result" "$((SECONDS - start))" | tee -a "$report/summary.tsv"
    if ((status == 125 || status == 130 || status == 143)); then
        exit "$status"
    fi
done
printf 'Summary: %s/summary.tsv\n' "$report"
exit "$failed"
