#!/bin/sh
set -eu

pilot=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$pilot/../.." && pwd)
scratch=$(mktemp -d)
server_pid=
cleanup() {
    if [ -n "$server_pid" ]; then
        kill "$server_pid" 2>/dev/null || true
        wait "$server_pid" 2>/dev/null || true
    fi
    rm -rf "$scratch"
}
trap cleanup EXIT

mkdir "$scratch/project"
printf 'services:\n  app: {image: alpine:3}\n' > "$scratch/expected.yaml"
cp "$scratch/expected.yaml" "$scratch/project/compose.yaml"

go -C "$repo" build -trimpath -o "$scratch/server" ./cmd/rdt-grpc
dotnet build "$pilot/client/Client.csproj" --artifacts-path "$scratch/dotnet" "$@"

"$scratch/server" --project-dir "$scratch/project" --preset-dir "$pilot/presets" > "$scratch/endpoint" &
server_pid=$!
tries=0
while [ ! -s "$scratch/endpoint" ]; do
    if ! kill -0 "$server_pid" 2>/dev/null || [ "$tries" -ge 50 ]; then
        printf '%s\n' 'The pilot server did not publish its endpoint.' >&2
        exit 1
    fi
    tries=$((tries + 1))
    sleep 0.1
done

dotnet "$scratch/dotnet/bin/Client/debug/Client.dll" "$(cat "$scratch/endpoint")"
cmp "$scratch/expected.yaml" "$scratch/project/compose.yaml"
test ! -e "$scratch/project/compose.dev.yaml"
test "$(ls -A "$scratch/project")" = compose.yaml
printf '%s\n' 'The project files are unchanged.'
