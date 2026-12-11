# 0002. Keep host and none network modes in Compose

**Accepted**

## Context

RDT's `--network` option attaches a generated service to a network declared by the project. Its built-in presets can rely on Compose service-name discovery and the port bindings they declare. Host networking and disabling networking change those assumptions. [Issue #26](https://github.com/Locker-Room-Tools/RDT-GO/issues/26) · [Issue #41](https://github.com/Locker-Room-Tools/RDT-GO/issues/41)

## Decision

Keep Compose's default and declared network attachments as the choices in RDT. Use an explicit service definition in Compose or a local preset when a workload needs `network_mode: host` or `network_mode: none`. Keep `rdt compose check` available for validating the resulting Compose model.

- **Host.** Leave this as a workload-specific choice for services that need direct host networking. Processes bind to host ports on Linux, and ordinary Compose service-name DNS is unavailable. Use the application's own bind address and port because port publishing is ineffective. Docker Engine supports this mode on Linux. Docker Desktop 4.34 and later supports it for Linux containers with host networking enabled, with TCP and UDP support. [Host network driver](https://docs.docker.com/engine/network/drivers/host/) · [Compose network modes](https://docs.docker.com/compose/how-tos/networking/#change-the-network-mode)
- **None.** Leave this as a workload-specific choice for jobs that can run with only loopback. A container in this mode cannot reach peer services or accept connections through published ports. Use a Compose internal network when services need to reach each other without access through the host's network interfaces. [None network driver](https://docs.docker.com/engine/network/drivers/none/) · [Compose internal networks](https://docs.docker.com/compose/how-tos/networking/#internal-networks)

Compose rejects a service definition that combines `network_mode` with `networks`. Docker Compose 5.0.0 accepted each standalone mode and rejected each combination with a declared network in a local configuration check. It accepted the models with `ports`, so successful validation alone cannot establish that the ports are reachable at runtime. [Compose container specification](https://docs.docker.com/reference/compose-file/container-spec/#network_mode)

## Revisit criteria

If a concrete built-in workload requires one of these modes, scope it separately. Require explicit selection, reject incompatible ports and network attachments in the merged Compose model, and verify service connectivity on the supported runtimes.
