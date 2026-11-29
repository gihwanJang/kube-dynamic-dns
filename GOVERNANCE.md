# Governance

This document describes how the kube-dynamic-dns project is run. It is intentionally lightweight and will evolve as the community grows.

## Roles

- **Users** run kube-dynamic-dns and report issues or ideas.
- **Contributors** open issues, review changes, write documentation, or submit pull requests. Anyone can be a contributor.
- **Maintainers** are listed in [MAINTAINERS.md](MAINTAINERS.md). They have write access to the repository and are responsible for reviews, releases, and the project's direction.

## Decision making

- Day-to-day changes are decided in pull requests. A pull request needs approval from at least one maintainer who is not its author, when more than one maintainer exists.
- Larger changes (new DNS providers, breaking API or configuration changes, new dependencies with a large footprint) should start as a GitHub issue describing the proposal, so that others can comment before implementation.
- Maintainers aim for consensus. If consensus cannot be reached, the maintainers decide by simple majority.

## Becoming a maintainer

A contributor who has made sustained, high-quality contributions (code, reviews, or documentation) can be nominated by an existing maintainer in a pull request that adds them to MAINTAINERS.md. The nomination is accepted when a majority of current maintainers approve it.

Maintainers who are inactive for six months may be moved to an emeritus list after a discussion with them.

## Code of conduct

All participants follow the [Code of Conduct](CODE_OF_CONDUCT.md).

## Changes to this document

Changes to this governance document require approval from a majority of maintainers.
