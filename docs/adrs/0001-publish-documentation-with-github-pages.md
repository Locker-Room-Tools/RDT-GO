# 0001. Publish documentation with GitHub Pages

**Accepted**

## Context

RDT Go needs a documentation site with installation, Compose workflows, and integration guides. The original RDT repository is planned for archival, so RDT Go needs a publishing source it can maintain independently.

## Decision

Keep the guides with the implementation in RDT Go. Publish `docs/` from `main` using GitHub Pages and its built-in Jekyll build. Keep architecture decisions, contributor instructions, QA reports, and release notes in the repository. The Pages configuration excludes them from the site.

The manually triggered release workflow publishes binary archives, checksums, and versioned release notes. The packaging script selects the files for each binary archive explicitly. Git export attributes also omit the site sources from generated source archives.

## Consequences

Contributors can update a feature and its documentation in one pull request. The site follows `main` and can describe changes that are pending release. Version-specific changes are recorded in the release notes.

A separate site repository would require coordinating changes across repositories. Hosting the site in the original RDT repository would tie documentation updates to a repository planned for archival.
