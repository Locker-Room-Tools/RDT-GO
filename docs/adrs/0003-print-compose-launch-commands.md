# 0003. Print Compose launch commands after an explicit request

**Accepted**

## Context

RDT already knows which Compose files it changed. Passing the same files to Compose in merge order saves the user from reconstructing a launch command. The original RDT offered attached and detached startup. [Issue #34](https://github.com/Locker-Room-Tools/RDT-GO/issues/34)

## Options

| Option | Usability | Errors and maintenance |
| --- | --- | --- |
| Print the exact commands | Users choose an attached or detached launch and paste the command from the same directory. The command can also be inspected or edited before use. | Compose owns logs, exit status, interrupts, and environment-file discovery. RDT maintains file ordering and shell quoting for POSIX shells and PowerShell. |
| Wrap `docker compose up` | A single invocation saves the copy step. Attached mode streams logs until exit. Detached mode returns after startup and leaves the services running. | RDT would manage the child process, terminal streams, signal delivery, and exit status on each supported platform. A startup error belongs to Compose and occurs after the preset files have been applied. |

Docker Compose controls the lifecycle of the attached session and leaves services running after a detached launch. [Docker Compose up reference](https://docs.docker.com/reference/cli/docker/compose/up/)

## Decision

Keep the command-printing behavior shipped in v1.0.0. `rdt add --show-launch-command` prints both commands after a successful text-mode apply. The selected base precedes the write target, and Compose discovers the environment file. Startup remains a separate command the user runs. The current tests cover default output, JSON, dry runs, failed applies, file order, and shell quoting. [Issue #67](https://github.com/Locker-Room-Tools/RDT-GO/issues/67) · [Compose guide](../guide/compose.md#start-the-compose-project)

Revisit a wrapper if a concrete workflow needs a single invocation. Scope process control, startup errors, and platform-specific tests in that issue.
