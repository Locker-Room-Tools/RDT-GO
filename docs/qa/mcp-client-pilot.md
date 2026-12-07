# MCP Inspector client pilot

MCP Inspector 2.18.0 connected to `rdt-mcp` over stdio on December 7, 2026. The CLI run used RDT-go commit `8522b2f`, Go 1.27.4, Node.js 26.13.0, and npm 11.20.0 on macOS arm64.

| Check | Observed result |
| --- | --- |
| Initialize | `rdt-mcp` (`dev`) negotiated MCP `2025-11-25` and advertised tools. |
| Discover tools and input schemas | Inspector listed `add_preview`, `preset_list`, `preset_show`, `preset_validate`, and `remove_preview`. The add schema requires `preset` and accepts a typed `params` object. The remove schema requires `service`. Both accept optional `compose_file` and `base_file`. |
| List and show preset | The local catalog listed `metrics-gateway`. Its `port` metadata showed integer bounds `1024`–`65535` and default `9091`. Its `token` showed `secret: true` and `has_default: true`, with the value omitted. |
| Preview add | Status `planned` with an update to `compose.dev.yaml` and creation of `metrics-gateway/gateway.env`. The diff showed file names and `[redacted]` lines. Both synthetic token values were absent from the returned results. |
| Preview remove | Status `planned` with an update to `compose.dev.yaml`, `scope: "override"`, `service_present: true`, and `dependents: ["api", "worker"]`. The base supplies `cache`, `api` depends on it in the base, and `worker` depends on it in the override. |
| Verify file state | Before and after CLI snapshots matched for the full fixture path inventory and all regular-file SHA-256 hashes, including both Compose files, the catalog, and the temporary client configuration. The planned gateway directory and file were absent. |

The file actions and removal fields are visible in the structured result. The CLI's JSON envelope also carries a text copy with escaped newlines. Reading `.result.structuredContent.diff` with `jq -r` makes the patch easier to scan. Redaction leaves file names and hunk sizes visible while hiding the edited content, including non-secret lines in these previews.

Inspector's strict schema check found zero errors and two warnings. `add_preview` and `preset_validate` declare a legal JSON Schema type array (`string`, `boolean`, `integer`) under `params.additionalProperties`. Inspector accepted the schemas and the add call. Clients that restrict a schema field to a single type may interpret these schemas differently. This pilot exercised `preset_validate` discovery. Calls to `preset_validate` and compatibility with other clients remain unverified.

## Reproduce the CLI run

Run the block in Bash from the repository root with Go, Node.js, npm, `jq`, and `shasum` installed. It creates a temporary fixture, builds the stdio adapter, and installs the pinned Inspector from the public npm registry. The Inspector reads the temporary client configuration through `--config`. The MCP calls use local stdio, and the Compose services serve as fixture data. [Inspector 2.18.0 CLI documentation](https://github.com/modelcontextprotocol/inspector/blob/2.18.0/clients/cli/README.md)

```bash
set -euo pipefail
scratch=$(mktemp -d "${TMPDIR:-/tmp}/rdt-mcp-pilot.XXXXXXXX")
project="$scratch/fixture/project"
catalog="$scratch/fixture/catalog"
config="$scratch/fixture/mcp.json"
storage="$scratch/inspector-state"
mkdir -p "$project" "$catalog/metrics-gateway" "$storage"
printf 'Pilot files are in %s\n' "$scratch"

go build -o "$scratch/rdt-mcp" ./cmd/rdt-mcp
npm install --prefix "$scratch/inspector" --cache "$scratch/npm-cache" \
  --registry=https://registry.npmjs.org --ignore-scripts --no-audit --no-fund \
  @modelcontextprotocol/inspector@2.18.0
inspector="$scratch/inspector/node_modules/.bin/mcp-inspector"
"$inspector" --cli --version

cat > "$project/compose.yaml" <<'YAML'
services:
  cache:
    image: redis:7-alpine
  api:
    image: ghcr.io/example/pilot-api:dev
    depends_on:
      - cache
YAML

cat > "$project/compose.dev.yaml" <<'YAML'
services:
  cache:
    command: [redis-server, --save, ""]
  worker:
    image: ghcr.io/example/pilot-worker:dev
    depends_on:
      cache:
        condition: service_started
YAML

cat > "$catalog/metrics-gateway/preset.yaml" <<'YAML'
format_version: 1
id: metrics-gateway
compose: compose.yaml.tmpl
parameters:
  port: {type: integer, min: 1024, max: 65535, default: 9091}
  token: {type: string, default: pilot-default-token-synthetic, secret: true}
files:
  gateway_config:
    source: gateway.env.tmpl
    path: metrics-gateway/gateway.env
YAML

cat > "$catalog/metrics-gateway/compose.yaml.tmpl" <<'YAML'
services:
  metrics-gateway:
    image: prom/pushgateway:v1.11.0
    ports:
      - "127.0.0.1:{{ .Params.port }}:9091"
    environment:
      PILOT_TOKEN: {{ .Params.token | quote }}
YAML

cat > "$catalog/metrics-gateway/gateway.env.tmpl" <<'TEXT'
PILOT_TOKEN={{ .Params.token }}
TEXT

jq -n --arg bin "$scratch/rdt-mcp" --arg project "$project" --arg catalog "$catalog" \
  '{mcpServers:{rdt:{command:$bin,args:["--project-dir",$project,"--preset-dir",$catalog]}}}' \
  > "$config"

snapshot() {
  (cd "$scratch/fixture" && LC_ALL=C find . -print | LC_ALL=C sort) > "$scratch/$1.paths"
  (cd "$scratch/fixture" && find . -type f -exec shasum -a 256 {} \; | LC_ALL=C sort) \
    > "$scratch/$1.sha256"
}

probe() {
  (cd "$scratch" && env -i "PATH=$PATH" "MCP_STORAGE_DIR=$storage" \
    MCP_INSPECTOR_SECRET_STORE=memory "$inspector" --cli \
    --config "$config" --server rdt --format json "$@")
}

snapshot before
probe --method initialize > "$scratch/initialize.json"
probe --method tools/list --strict > "$scratch/tools.json"
probe --method tools/call --tool-name preset_list > "$scratch/preset-list.json"
probe --method tools/call --tool-name preset_show --tool-args-json \
  '{"preset":"metrics-gateway"}' > "$scratch/preset-show.json"
probe --method tools/call --tool-name add_preview --tool-args-json \
  '{"preset":"metrics-gateway","params":{"port":9191,"token":"pilot-override-token-synthetic"},"base_file":"compose.yaml","compose_file":"compose.dev.yaml"}' \
  > "$scratch/add-preview.json"
probe --method tools/call --tool-name remove_preview --tool-args-json \
  '{"service":"cache","base_file":"compose.yaml","compose_file":"compose.dev.yaml"}' \
  > "$scratch/remove-preview.json"
snapshot after
cmp "$scratch/before.paths" "$scratch/after.paths"
cmp "$scratch/before.sha256" "$scratch/after.sha256"

jq -e '.result.serverInfo.name == "rdt-mcp" and (.result.capabilities | has("tools"))' \
  "$scratch/initialize.json" > /dev/null
jq -e '.result.tools as $tools |
  ($tools | map(.name) | sort) ==
    ["add_preview", "preset_list", "preset_show", "preset_validate", "remove_preview"] and
  ($tools | map(select(.name == "add_preview").inputSchema) | first |
    .required == ["preset"] and .properties.params.type == "object") and
  ($tools | map(select(.name == "remove_preview").inputSchema) | first |
    .required == ["service"] and (.properties | has("base_file") and has("compose_file")))' \
  "$scratch/tools.json" > /dev/null
jq -e '.result.structuredContent.presets == ["metrics-gateway"]' \
  "$scratch/preset-list.json" > /dev/null
jq -e '.result.structuredContent.parameters |
  any(.[]; .name == "port" and .type == "integer" and .default == 9091 and
    .min == 1024 and .max == 65535) and
  any(.[]; .name == "token" and .secret and .has_default and (has("default") | not))' \
  "$scratch/preset-show.json" > /dev/null
jq -e '.result.structuredContent |
  .status == "planned" and
  (.files | sort_by(.path)) == [{path:"compose.dev.yaml",action:"update"},
    {path:"metrics-gateway/gateway.env",action:"create"}] and
  (.diff | contains("[redacted]") and contains("+++ b/metrics-gateway/gateway.env"))' \
  "$scratch/add-preview.json" > /dev/null
jq -e '.result.structuredContent |
  .status == "planned" and .service == "cache" and .scope == "override" and
  .service_present == true and (.dependents | sort) == ["api", "worker"] and
  .files == [{path:"compose.dev.yaml",action:"update"}] and (.diff | contains("-[redacted]"))' \
  "$scratch/remove-preview.json" > /dev/null
jq -es 'all(.[]; tostring |
  (contains("pilot-default-token-synthetic") or contains("pilot-override-token-synthetic")) | not)' \
  "$scratch/"{preset-list,preset-show,add-preview,remove-preview}.json > /dev/null

jq -r '.result.structuredContent.diff' "$scratch/add-preview.json"
jq -r '.result.structuredContent.diff' "$scratch/remove-preview.json"
```

## Browser check

Inspector's web process started with default authentication, listened on `127.0.0.1:16274`, and served its entry page with HTTP 200. Browser navigation could not be completed because the browser automation host was unavailable and the native browser retry timed out. Browser rendering and form interaction remain unverified. [Inspector 2.18.0 launcher documentation](https://github.com/modelcontextprotocol/inspector/blob/2.18.0/clients/launcher/README.md)

With `scratch` set to the path printed by the CLI run, launch the same isolated web session in one terminal. Stop it with Ctrl+C when finished.

```bash
cd "$scratch"
env -i "PATH=$PATH" HOST=127.0.0.1 CLIENT_PORT=16274 MCP_SANDBOX_PORT=0 \
  MCP_AUTO_OPEN_ENABLED=false MCP_INSPECTOR_SECRET_STORE=memory \
  "MCP_STORAGE_DIR=$scratch/inspector-state" \
  "$scratch/inspector/node_modules/.bin/mcp-inspector" --web --config "$scratch/fixture/mcp.json"
```

Check the entry page from another terminal.

```bash
lsof -nP -iTCP:16274 -sTCP:LISTEN
curl --noproxy '*' --silent --show-error --output /dev/null --write-out '%{http_code}\n' \
  http://127.0.0.1:16274/
```
