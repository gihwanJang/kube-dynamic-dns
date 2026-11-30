# Releasing

Releases are cut by pushing a version tag. The [release workflow](../.github/workflows/release.yml) does the rest.

## Cut a release

1. Make sure `main` is green in CI and contains everything for the release.
2. Tag the commit with a [semantic version](https://semver.org) and push the tag:

   ```bash
   git switch main && git pull
   git tag -a v1.2.0 -m "v1.2.0"
   git push origin v1.2.0
   ```

   Use a suffix for a pre-release, for example `v1.2.0-rc.1`.
3. Watch the **Release** run in the Actions tab. When it finishes, the release appears on the Releases page.

If the run fails before publishing, fix the problem on `main`, delete the tag (`git push origin :refs/tags/v1.2.0 && git tag -d v1.2.0`), and tag again.

## What the workflow does

1. **CI**: runs the full [CI workflow](../.github/workflows/ci.yml) on the tagged commit (lint, Go and web tests with 100% coverage, E2E, image build). Nothing is published if it fails.
2. **Container image**: builds `linux/amd64` and `linux/arm64` images and pushes them to `ghcr.io/gihwanjang/kube-dynamic-dns` with an SBOM and build provenance.

   | Tag pushed | Image tags |
   |---|---|
   | `v1.2.3` | `1.2.3`, `1.2`, `1`, `latest` |
   | `v0.4.1` | `0.4.1`, `0.4`, `latest` (no major-only tag before 1.0) |
   | `v1.3.0-rc.1` | `1.3.0-rc.1` only |

3. **Binaries**: builds the server (with the web UI embedded) for `linux` and `darwin` on `amd64` and `arm64`, packages each as `kube-dynamic-dns_<tag>_<os>_<arch>.tar.gz` with `LICENSE` and `README.md`, and writes `checksums.txt` (SHA-256).
4. **GitHub Release**: creates the release with generated notes (from merged pull requests), attaches the archives and checksums, and records build provenance attestations. Tags with a suffix are marked as pre-releases.

The version is embedded in the binary (`-X kube-dynamic-dns/internal/version.Version=<tag>`). It is reported by `GET /healthz` (`"version"`) and in the startup log. Local builds report `dev`, or the `git describe` output when built with `scripts/build.sh`.

## Verify a release

```bash
# Binary checksums
sha256sum -c checksums.txt --ignore-missing

# Provenance (requires the GitHub CLI)
gh attestation verify kube-dynamic-dns_v1.2.3_linux_amd64.tar.gz --repo gihwanJang/kube-dynamic-dns
gh attestation verify oci://ghcr.io/gihwanjang/kube-dynamic-dns:1.2.3 --repo gihwanJang/kube-dynamic-dns
```

## One-time setup

- The container package is created on the first release. To let clusters pull it without credentials, make it public under the repository's **Packages** settings.
- The workflow uses the built-in `GITHUB_TOKEN`; no secrets are needed.
