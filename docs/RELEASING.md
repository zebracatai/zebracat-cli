# Releasing the CLI

A release is a pushed `v*` tag. Releases are public and **user-gated**: tag only when
the owner asked for this release.

What one tag publishes (`.github/workflows/release.yml`):

| Channel | Real release `vX.Y.Z` | Staging `vX.Y.Z-rc.N` |
|---|---|---|
| GitHub Release (archives, `checksums.txt`, provenance) | latest release | pre-release (skipped by everything that follows "latest") |
| `install.sh` / `install.ps1` / `zebracat update` | get it | only when pinned: `ZEBRACAT_INSTALL_VERSION=vX.Y.Z-rc.N` |
| npm `@zebracat/cli` (`npm i -g`, `npx`) | `latest` tag | `next` tag: `npx @zebracat/cli@next` |
| Homebrew `zebracatai/tap/zebracat` | formula pushed to the tap | skipped |

## One-time setup (done once, by an org admin)

1. npm Trusted Publisher for `@zebracat/cli` → GitHub Actions, org `zebracatai`, repo
   `zebracat-cli`, workflow `release.yml` (already set up for 0.6.4 onwards).
2. Homebrew tap (done 2026-12-11): the public repo `zebracatai/homebrew-tap` has a **write
   deploy key** "zebracat-cli release (formula push)" whose private half is this repo's
   Actions secret `HOMEBREW_TAP_SSH_KEY`. The key opens that one repo and nothing else. To
   rotate it: `ssh-keygen -t ed25519 -N "" -f key`, add `key.pub` as a write deploy key on
   homebrew-tap, `gh secret set HOMEBREW_TAP_SSH_KEY --repo zebracatai/zebracat-cli < key`,
   delete the files and the old deploy key. Without the secret the release still works and
   prints the formula in the `homebrew` job's log. To write the formula for a release
   that is already out: `gh workflow run release.yml -f tag=vX.Y.Z`.

## Steps

1. Branch from `origin/main`; set the version in three places, the same everywhere:
   `internal/version/version.go`, `npm/package.json` (the npm job refuses a mismatch with
   the tag: `npm/install.js` downloads the release named after it), and a dated
   `## vX.Y.Z (YYYY-MM-DD)` heading in `CHANGELOG.md`.
2. `make fmt vet test`, `node --test npm/test/install.test.js`; PR, CI green on Linux,
   macOS and Windows (CI runs `install.sh` and `install.ps1` against a fake release).
3. Merge to `main` (owner's OK).
4. **Staging first:** set `npm/package.json` to `X.Y.Z-rc.1` on `main` (or tag a commit
   whose package.json says so), then
   `git tag vX.Y.Z-rc.1 && git push origin vX.Y.Z-rc.1`. Check it:
   - `curl -fsSL https://cli.zebracat.ai | ZEBRACAT_INSTALL_VERSION=vX.Y.Z-rc.1 bash && zebracat version`
   - `npx @zebracat/cli@next version`
   - `zebracat login` → Allow → `zebracat whoami` shows the plan and credit left
     (against DEV: `ZEBRACAT_BASE_URL=https://bc-dev.zebracat.ai`).
5. **Release:** package.json back to `X.Y.Z`, then `git tag vX.Y.Z && git push origin vX.Y.Z`.
6. After the run (all three jobs green):
   - `gh release view vX.Y.Z` lists the six archives and `checksums.txt`.
   - `npm view @zebracat/cli version` is `X.Y.Z`.
   - `brew update && brew install zebracatai/tap/zebracat && zebracat version` (or
     `brew upgrade zebracat`), and `brew test zebracat`.
   - Windows: `irm https://raw.githubusercontent.com/zebracatai/zebracat-cli/main/install.ps1 | iex`.

Re-publish an existing release to npm (an npm outage): `gh workflow run release.yml -f tag=vX.Y.Z`.
Re-write the formula by hand: `go run ./tools/brewformula -version X.Y.Z -checksums checksums.txt > Formula/zebracat.rb`
in the tap repo.

## Check the installers before a release (no publishing)

`docs/RELEASING.md` is backed by a container check that installs from a local copy of a
release; build one with `go build` per OS/arch, `tar`/`zip` named
`zebracat_<os>_<arch>`, and `sha256sum * > checksums.txt`, serve the folder over HTTP, then:

- `install.sh`: `ZEBRACAT_RELEASES_URL=http://<host>:<port> ZEBRACAT_INSTALL_VERSION=vX.Y.Z sh install.sh`
  (the folder laid out as `<repo>/releases/download/<tag>/…`).
- `install.ps1` (pwsh on Linux checks download + sum + unzip; the PATH step is Windows only):
  `ZEBRACAT_RELEASES_URL=… ZEBRACAT_INSTALL_VERSION=vX.Y.Z pwsh -File install.ps1`.
- npm / npx: `npm pack` in `npm/`, then install the tarball with `ZEBRACAT_RELEASES_URL` pointing at the folder.
- Homebrew: `go run ./tools/brewformula -base http://<host>:<port>/… -version X.Y.Z -checksums checksums.txt`
  into a local tap (`brew tap-new zebracatai/tap`), then `brew install zebracatai/tap/zebracat && brew test zebracat`
  in the `homebrew/brew` image.
