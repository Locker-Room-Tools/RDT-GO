# Development and releases

Build with the Go toolchain declared in [go.mod](../go.mod).
Run `make build` for the CLI and `make build-mcp build-grpc` for the optional integration binaries. The binaries are written to `bin/`.

## Documentation

Edit the [documentation home](index.md) and its guides in `docs/guide/`. Astro and Starlight read these Markdown files directly. Keep relative links usable on GitHub. Put the page title in the frontmatter and the first heading. Add new guides to the sidebar in [astro.config.mjs](../site/astro.config.mjs).

Use Node.js 24 and run the following from the repository root.

```sh
cd site
npm ci
npm run check
npm test
npm run dev
```

Open [the local site](http://localhost:4321/). The [Pages workflow](../.github/workflows/pages.yml) checks changes on pull requests and publishes `site/dist/` from `main` to [rdt.lockertools.org](https://rdt.lockertools.org/) via GitHub Actions. Set `SITE_ORIGIN` and `SITE_BASE` together to test another host or base path. Old `guide/*.html` links redirect to the corresponding guides under `docs/`.

Record architectural decisions in [`docs/adrs/`](adrs/), keep QA reports in [`docs/qa/`](qa/), and write versioned release notes in [`docs/releases/`](releases/).

## Publish a release

Add release notes at `docs/releases/vMAJOR.MINOR.PATCH.md` through a pull request into `dev`. Open the release pull request from this repository's `dev` branch into `main`. Add a `Closes #<issue-number>` line to the release pull request description for each issue resolved by the release. GitHub interprets closing keywords in pull request descriptions only when the pull request targets the default branch.

Use a merge commit to preserve the shared history. After the pull request merges, open the [Release workflow](https://github.com/Locker-Room-Tools/RDT-GO/actions/workflows/release.yml), select **Run workflow**, choose `main`, and enter the version. The GitHub CLI can start the same workflow.

```sh
gh workflow run release.yml --ref main -f version=v0.1.0
```

GitHub Actions runs `make check` on the selected commit, builds the archives, and verifies their checksums. It then tags that commit and publishes the archives with the version's release notes in [GitHub Releases](https://github.com/Locker-Room-Tools/RDT-GO/releases).

To package the same version locally, choose a new output directory.

```sh
sh scripts/package-release.sh v0.1.0 dist/v0.1.0
```

The script creates archives for Linux, macOS and Windows on amd64 and arm64. Archive names use `x86_64` for Windows on amd64 and Go's architecture names for the other builds. Each contains `rdt`, `rdt-mcp`, `rdt-grpc`, the gRPC contract, the license, release notes and third-party notices. Use `SHA256SUMS` to verify the archives. The binaries report the archive version with `--version`.

## Repository branch rules

GitHub uses `main` as the default branch. Set the base branch to `dev` for development pull requests. In the GitHub CLI, use `gh pr create --base dev`. The manual Release workflow runs the portable updater tests on macOS alongside the Linux and Windows checks before publishing. Changes limited to the website, documentation and artwork skip the Go quality gate on pushes and pull requests.

The [Dependabot configuration](../.github/dependabot.yml) targets `dev` for version updates. Dependabot security updates target `main` because it is the default branch. The branch policy requires changes to go through `dev` before reaching `main`.

The [branch policy](../.github/workflows/branch-policy.yml) checks the source and target again on PR edits, including branch changes. Quality checks run when a PR opens, reopens, changes its base branch or receives new commits. Editing the PR description alone leaves the previous quality checks intact.

Both branches require pull requests and block force pushes and branch deletion. The ruleset for `main` also requires the `PR branch policy` check from GitHub Actions. With loose required checks, the next release PR can merge from `dev` even when `main` has a newer release merge commit.

The maintainer should inspect changes to `.github/workflows/` before merging because a PR can edit the check that validates its branches.

## Verify locally

```sh
make check
npx --yes --package=@fission-ai/openspec@2.3.0 openspec validate bootstrap-go-preset-engine --strict
```

The gate checks gofmt, go vet, Staticcheck, race-enabled tests, at least 80% statement coverage excluding generated Protobuf bindings, and reachable Go vulnerabilities via govulncheck. The smoke test runs the compiled CLI with an empty environment and validates generated files when Docker Compose is installed. Developer checks can download tools and vulnerability data. The executable does not download tools at runtime.

`make smoke` uses the compiled CLI with an empty `PATH` to generate the full catalog. When the Docker Compose CLI is available, the test also validates the generated files. `make mcp-smoke` exercises the compiled MCP adapter over stdio with a temporary local catalog and project. `make grpc-smoke` exercises the compiled gRPC server using a generated Go client over loopback. `make check` runs all three smoke tests.

Pull requests, pushes to `dev` and `main`, and manual releases from `main` run this gate on Ubuntu through GitHub Actions. CI installs and verifies the Docker Compose version pinned in the [CI workflow](../.github/workflows/ci.yml). Run `RDT_REQUIRE_COMPOSE=1 make check` locally to require the Compose validation steps.

### Docker runtime checks

[Docker runtime](../.github/workflows/runtime.yml) runs on Mondays at 04:17 UTC and on manual dispatch. Two independent Ubuntu 24.04 x86-64 jobs use the Go version from `go.mod` and the Compose version pinned in the workflow. The PR gate stays independent of service image downloads. See the [preset audit](qa/preset-runtime.md) for image tags, platform coverage and remaining gaps.

`make runtime-test` starts isolated Compose projects. It checks HTTP routing, PHP execution, SQL access, RabbitMQ RPC, Core NATS, Prometheus scraping and Kafka listeners. It also checks that Postgres and MariaDB rows, Redis and Valkey keys, a Kafka record and a JetStream message survive forced container recreation with new IDs. Cleanup removes test containers and volumes.

`./scripts/runtime-remaining.sh kafka-ui filebeat kibana` runs the connectivity job. It checks an online Kafka broker and topic listing, a unique event delivered through Logstash to Elasticsearch, and Kibana availability. These cases use Docker, Bash, curl and jq. Allow enough memory and disk for the Elastic images. The services start sequentially in isolated projects.

Both jobs need registry access to Docker Hub, GHCR and the Elastic registry between them. For local retries with a mirror, use `RDT_TEST_<SERVICE>_IMAGE`, such as `RDT_TEST_APACHE_PHP_IMAGE` for `apache-php`. The proxy and local example share `RDT_TEST_NGINX_IMAGE`. A successful override run verifies only the selected image.

Run the additional catalog smoke tests sequentially with `./scripts/runtime-remaining.sh`. Pass preset IDs to rerun selected cases. Each test starts its required dependency in an isolated Compose project, binds HTTP probes to a temporary loopback port, and removes its containers and volumes before continuing. The script prints the location of its TSV summary and per-preset logs. It accepts the same `RDT_TEST_<SERVICE>_IMAGE` overrides as the runtime suite. Set `MSSQL_ACCEPT_EULA=Y` and `SEQ_ACCEPT_EULA=Y` only after accepting the respective licenses. The SQL Server and Oracle XE cases request Linux amd64, which may require emulation on an ARM64 Docker host.

To run the Linux executable in a scratch container with networking disabled, use the commands below on an arm64 Docker host. Set `GOARCH=amd64` for an x86-64 Docker host.

```sh
scratch=$(mktemp -d)
mkdir "$scratch/image" "$scratch/project"
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -o "$scratch/image/rdt" ./cmd/rdt
printf 'FROM scratch\nCOPY rdt /rdt\nENTRYPOINT ["/rdt"]\n' > "$scratch/image/Dockerfile"
image=$(docker build --network=none --quiet "$scratch/image")
docker run --rm --network=none --read-only \
  --mount "type=bind,src=$PWD/examples/presets,dst=/presets,readonly" \
  --mount "type=bind,src=$scratch/project,dst=/project" \
  "$image" add example-web --preset-dir /presets -f /project/compose.yaml --set config_dir=./custom
test -s "$scratch/project/custom/default.conf"
docker compose -f "$scratch/project/compose.yaml" config --quiet
```
