# Contributing to RDT Go

For bug reports, include the RDT version, operating system, command, and steps to reproduce the problem. Remove credentials and other sensitive values from logs and Compose files before sharing them.

Report vulnerabilities privately using the [security policy](SECURITY.md).

## Develop and test

Use the Go toolchain declared in [go.mod](go.mod). Run the project's checks before opening a pull request.

```sh
make check
```

With Docker Compose installed, run `RDT_REQUIRE_COMPOSE=1 make check` to require the Compose validation steps used in CI. See the [development guide](docs/development.md) for additional commands and release instructions.

## Open a pull request

Create your working branch from the latest upstream `dev`, in the repository or in your fork. Set the pull request base to `dev` in this repository. In the GitHub CLI, use `gh pr create --base dev`. Maintainers use `main` for [releases](docs/development.md#publish-a-release).

Describe what changed, why it was needed, and how you verified it. Update the [user guides](docs/guide/) when a change affects how people use RDT.

## Website

Shared layouts, setup controls and release views come from [LRT Web Kit](https://github.com/Locker-Room-Tools/web-kit). Keep artwork, commands and release data in this repository. When upgrading, pin the exact published version in `site/` and commit both package files.

## Website release notes

RDT Go reads the same `docs/releases/<tag>.md` file used to publish the GitHub Release. Publish as usual. The Pages workflow rebuilds after a successful Release workflow. The overview and changelog use the same published versions. Drafts stay private and pre-releases stay off the overview.

The first `npm run dev` or `npm test` in `site/` loads public release data from GitHub. Run `npm run releases` to refresh the ignored local cache. CI refreshes it on every build. The deployed pages need no API access. To refresh after editing an existing GitHub Release, rerun the website workflow on `main`.

A headline and short first paragraph in the original notes work best. No separate website entry is required. An optional `site/src/art/<tag>.astro` illustration appears only while that version is featured.
