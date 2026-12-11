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
| Linux packages `.deb` `.rpm` `.apk` `.pkg.tar.zst` (amd64, arm64) | release assets | pre-release assets |
| Scoop `zebracatai/scoop-bucket` | `bucket/zebracat.json` pushed | skipped |
| Docker `ghcr.io/zebracatai/zebracat` (amd64, arm64) | `:X.Y.Z` and `:latest` | `:X.Y.Z-rc.N` only |
| winget `Zebracat.ZebracatCLI` | manifests in the run's artifacts (`winget-manifests`); submitted by hand, see below | manifests only |

Every commit the workflow writes to another repo (tap, bucket) is authored by
`Mohamad Liyaghi` (`RELEASE_AUTHOR_NAME` / `RELEASE_AUTHOR_EMAIL` at the top of `release.yml`).
Each channel after the GitHub release is its own job: one failing (a registry outage)
does not stop the others.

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
3. Scoop bucket (done 2026-12-11): the public repo `zebracatai/scoop-bucket` has a write
   deploy key "zebracat-cli release (manifest push)" whose private half is this repo's
   Actions secret `SCOOP_BUCKET_SSH_KEY`. Rotate it the same way as the tap's. Without the
   secret the manifest is printed in the `scoop` job's log and nothing is pushed.
4. Docker: the `docker` job pushes with the workflow's own token (`packages: write`). The
   first push creates the package `zebracat` under the org; an org admin makes it
   **Public** once (github.com/orgs/zebracatai/packages/container/zebracat/settings →
   Change visibility), or anonymous `docker pull` is refused.

## Steps

1. Branch from `origin/main`; set the version in three places, the same everywhere:
   `internal/version/version.go`, `npm/package.json` (the npm job refuses a mismatch with
   the tag: `npm/install.js` downloads the release named after it), and a dated
   `## vX.Y.Z (YYYY-MM-DD)` heading in `CHANGELOG.md`.
2. `make fmt vet test`, `node --test npm/test/install.test.js`; PR, CI green on Linux,
   macOS and Windows (CI runs `install.sh` and `install.ps1` against a fake release).
3. Merge to `main` (owner's OK).
4. **Staging first:** `git tag vX.Y.Z-rc.1 && git push origin vX.Y.Z-rc.1` on the same
   commit (package.json stays `X.Y.Z`; the npm job publishes it as `X.Y.Z-rc.1`). Check it:
   - `curl -fsSL https://cli.zebracat.ai | ZEBRACAT_INSTALL_VERSION=vX.Y.Z-rc.1 bash && zebracat version`
   - `npx @zebracat/cli@next version`
   - `zebracat login` → Allow → `zebracat whoami` shows the plan and credit left
     (against DEV: `ZEBRACAT_BASE_URL=https://bc-dev.zebracat.ai`).
5. **Release:** `git tag vX.Y.Z && git push origin vX.Y.Z` on the same commit.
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

## Package channels

### Linux packages

GoReleaser's `nfpms` (`.goreleaser.yaml`) builds `zebracat_linux_<arch>.deb|.rpm|.apk|.pkg.tar.zst`
with the binary in `/usr/bin/zebracat` and the license in `/usr/share/licenses/zebracat/`.
`zebracat update` sees that file and prints the package command instead of replacing a
binary the package manager owns. The `.rpm` and `.apk` are not signed (a signing key would
be a new secret): `dnf install` warns, `apk add` needs `--allow-untrusted`.
Check a release in clean containers:

```bash
curl -LO https://github.com/zebracatai/zebracat-cli/releases/download/vX.Y.Z/zebracat_linux_amd64.{deb,rpm,apk,pkg.tar.zst}
docker run --rm -v "$PWD":/p debian:stable-slim sh -c 'dpkg -i /p/zebracat_linux_amd64.deb && zebracat --version'
docker run --rm -v "$PWD":/p fedora sh -c 'dnf install -y -q /p/zebracat_linux_amd64.rpm && zebracat --version'
docker run --rm -v "$PWD":/p alpine sh -c 'apk add --allow-untrusted /p/zebracat_linux_amd64.apk && zebracat --version'
docker run --rm -v "$PWD":/p archlinux sh -c 'pacman -U --noconfirm /p/zebracat_linux_amd64.pkg.tar.zst && zebracat --version'
```

### Scoop

`tools/scoopmanifest` writes `bucket/zebracat.json` from the release's `checksums.txt`
(both Windows zips, with `checkver`/`autoupdate`). By hand:
`go run ./tools/scoopmanifest -version X.Y.Z -checksums checksums.txt > bucket/zebracat.json`.

### Docker

`packaging/Dockerfile`: Alpine plus the released Linux binary for each arch; no compiler
runs in the image build. `docker run --rm ghcr.io/zebracatai/zebracat:X.Y.Z --version`.

### winget

GoReleaser writes the three manifests (`Zebracat.ZebracatCLI.yaml`, `.installer.yaml`,
`.locale.en-US.yaml`) to `dist/winget/manifests/z/Zebracat/ZebracatCLI/X.Y.Z/`, and the
release job keeps them as the `winget-manifests` artifact. Nothing is pushed:
`skip_upload: true` in `.goreleaser.yaml`. Getting into winget (owner, once):

1. Sign Microsoft's CLA: the bot asks on the first pull request to
   `microsoft/winget-pkgs`, from the GitHub account that opens it.
2. First submission by hand: fork `microsoft/winget-pkgs`, copy the three files to
   `manifests/z/Zebracat/ZebracatCLI/X.Y.Z/`, open the PR (`winget validate` on Windows
   checks them first). Review takes a few days.
3. Later releases automatically: a classic token with `public_repo` on the account that
   owns the fork, saved as this repo's secret `WINGET_GITHUB_TOKEN`; then in
   `.goreleaser.yaml` set `repository.owner` to that account, add
   `token: "{{ .Env.WINGET_GITHUB_TOKEN }}"` under `repository`, set `skip_upload: false`,
   and pass `WINGET_GITHUB_TOKEN` to the goreleaser step. GoReleaser then pushes a branch to
   the fork and opens the PR on each release. That step runs inside the release job, so
   try it on an `-rc` tag first: a failed PR there turns the release job red.

### Channels that need an account first (owner)

| Channel | Sign up | Secret to give us | What it buys |
|---|---|---|---|
| AUR (Arch) | https://aur.archlinux.org/register, then add an SSH public key under My Account | `AUR_SSH_KEY` (the private half) | `yay -S zebracat-bin` on Arch and Manjaro, with updates through the AUR helpers; GoReleaser's `aurs` writes the PKGBUILD on each release |
| Chocolatey | https://community.chocolatey.org/account/Register, then API Keys | `CHOCOLATEY_API_KEY` | `choco install zebracat` on Windows, the package manager many companies standardise on; each version is moderated (hours to days) |
| Snap Store | https://snapcraft.io/account (Ubuntu One), register the name `zebracat`, then `snapcraft export-login` | `SNAPCRAFT_STORE_CREDENTIALS` | `sudo snap install zebracat` on Ubuntu and most desktop distros, auto-updating, listed in Ubuntu's software store |
| Nix | no new account: a nixpkgs PR from the owner's GitHub account (https://github.com/NixOS/nixpkgs, `pkgs/by-name/ze/zebracat/package.nix`, the owner added to `maintainers/maintainer-list.nix`) | none (nixpkgs' update bot bumps versions) | `nix run nixpkgs#zebracat` / `nix-env -iA nixpkgs.zebracat` on NixOS and Nix on macOS |
