# Python project rehearsal

On 2026-12-11, Python RDT 2.1.1 at `82cd9bf` (CPython 3.14.4) generated the project in `/private/tmp/rdt15/migration`. Go RDT v1.4.0 at `a45cbc4` was built with Go 1.26.2 on darwin/arm64. Docker Engine 29.1.3 and Compose v5.0.0-desktop.1 used linux/arm64 images.

| Image | Manifest digest |
| --- | --- |
| MariaDB 11.8.10, mariadb:11 | `sha256:f9c8e1499321d4fef75cd16828bfa6e64a108710ab50c27a27e27812f22afc24` |
| phpmyadmin:5 | `sha256:fdc649bd0f1aeef696807e6fe26fb727ccb82aea8505cf2740719b0132ab4fcd` |

Use an empty disposable directory. The Python checkout was installed with `uv run rdt add --help` in the sibling directory `legacy`. The Go binary was built with `go build -o /tmp/rdt140 ./cmd/rdt` from the Go checkout. The fixture changed just the MariaDB service key and removed the global container name to isolate this project. The generated `.env`, bridge network and named volume stayed in place.

```sh
export COMPOSE_PROJECT_NAME=rdt15migration
../legacy/.venv/bin/rdt add mariadb -y --no-ports
sed -i '' -e 's/^  mariadb:/  inventory-db:/' -e '/container_name:/d' docker-compose.yml
docker compose up -d --wait
docker compose exec -T inventory-db sh -c 'mariadb -uroot -p"$MARIADB_ROOT_PASSWORD" "$MARIADB_DATABASE" -e "CREATE TABLE proof(id INT); INSERT INTO proof VALUES(150); SELECT * FROM proof;"'

/tmp/rdt140 add phpmyadmin -f docker-compose.yml --set db_host=inventory-db --depends-on inventory-db --network rambo-net --set publish=false --dry-run
/tmp/rdt140 add phpmyadmin -f docker-compose.yml --set db_host=inventory-db --depends-on inventory-db --network rambo-net --set publish=false
docker compose config --services
docker compose up -d --wait
docker compose exec -T phpmyadmin php -r 'echo getenv("PMA_HOST"); var_dump((bool)fsockopen(getenv("PMA_HOST"),getenv("PMA_PORT")));'

/tmp/rdt140 remove phpmyadmin -f docker-compose.yml --dry-run
/tmp/rdt140 remove phpmyadmin -f docker-compose.yml
docker compose up -d --wait --remove-orphans
docker compose config --services
docker compose exec -T inventory-db sh -c 'mariadb -uroot -p"$MARIADB_ROOT_PASSWORD" "$MARIADB_DATABASE" -e "SELECT * FROM proof;"'
docker compose stop
```

The original query returned 150. Preview added phpMyAdmin with `PMA_HOST=inventory-db`, port 3306, `service_started` and `rambo-net`. Compose listed both services. Registry timeouts required retrying startup. PHP reported `inventory-dbbool(true)`, confirming TCP access. Interactive login still requires the database credentials from the original project. Removal preview redacted the removed lines. Reconciliation removed only the orphan phpMyAdmin container. Compose then listed only healthy `inventory-db` and the query returned 150 from `rdt15migration_mariadb_data`. The project and volume were retained.

## Flag migration

| Python | Go |
| --- | --- |
| `--port 5051` | `--set publish=true --set port=5051` where supported |
| `--no-ports` | `--set publish=false` |
| `--volume` | `--data-volume KEY` or `--data-bind PATH` for supported presets. In v1.4.0 only Redis and PostgreSQL supported these flags. Preserve existing mounts in place. |
| `--hc-interval`, `--hc-timeout`, `--hc-retries`, `--hc-start-period` | Use the same suffix with `--healthcheck-` on a preset with an enabled probe. |
| `--clean-env`, `--clean-artifacts` | Run `rdt compose cleanup-preview -f docker-compose.yml` and review each manual edit ([#32](https://github.com/Locker-Room-Tools/RDT-GO/issues/32)). |

Use [explicit file selection](../guide/compose.md#use-an-existing-python-era-project) from #35. [Launch commands](../adrs/0003-print-compose-launch-commands.md) are printed on request (#34, #67). Apply through the [CLI or TUI](../adrs/0004-keep-mcp-read-only.md) (#49). Configure [host or none](../adrs/0002-keep-host-and-none-network-modes-in-compose.md) directly in Compose (#41).
