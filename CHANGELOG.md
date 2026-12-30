# Changelog

## v0.11.0 (2026-12-30)

### Added
- **Choose how to sign in.** `zebracat login` at a terminal and `/login` in the conversation
  ask: "Sign in with your Zebracat account (opens your browser)" or "Enter an API key", with
  what each one spends. ↑/↓ and Enter pick, Esc cancels.
- **Account sign-in inside the conversation.** `/login` opens the browser, shows the link too,
  and then says who is signed in and the credit left. On SSH or with no display it shows the
  link and a field for the code. Esc stops it at any point and closes the local port.
- After an account sign-in with `ZEBRACAT_API_KEY` set, the CLI says that the key still wins
  and how to unset it.

### Changed
- `zebracat login` with no flag asks first; `--web` goes straight to the browser as before.
  `--no-browser`, `--with-api-key`, `--api-key`, a piped key, `--json`, CI and runs with no
  terminal work as before and never show the choice.
- `/logout` ends an account sign-in on the server too, as `zebracat logout` does.
- Signing in again ends the sign-in it replaces on the server.

### Fixed
- A sign-in that fails, is refused, times out or is cancelled leaves the stored one as it was.

## v0.10.0 (2026-12-29)

### Added
- `zebracat video price`: about what a video costs, before you sign in or plan it.
- `zebracat post edit`: change the caption or hashtags of a scheduled post.

### Changed
- The API schema and the capability table match the live API (161 operations).
- `zebracat workflow --help` names the dashboard page Autopilot, as the dashboard does.
- README: today's prices, the price first in Quick start, and no winget line until the package is in winget.

### Fixed
- Arch install line and the `zebracat update` hint for Arch and rpm copies: download the
  package, then install the file (`pacman -U <url>` also fetches a `.sig` we don't publish).

## v0.9.1 (2026-12-11)

### Added
- **More ways to install** (README → Install has one table of all of them):
  - Linux packages on every release: `.deb`, `.rpm`, `.apk` and Arch `.pkg.tar.zst`,
    amd64 and arm64 (`/releases/latest/download/zebracat_linux_amd64.deb`).
  - **Scoop** (Windows): `scoop bucket add zebracat https://github.com/zebracatai/scoop-bucket`,
    `scoop install zebracat`; the release writes the manifest (`tools/scoopmanifest`).
  - **Docker**: `ghcr.io/zebracatai/zebracat` (amd64, arm64).
  - **winget** manifests (`Zebracat.ZebracatCLI`) written on every release, ready to submit.
- `zebracat update` on a Scoop, winget or Linux-package copy prints that manager's command
  instead of replacing a binary the manager owns.

### Changed
- The Homebrew tap (and the new Scoop bucket) commits are authored by Mohamad Liyaghi,
  not `zebracat-release`.

## v0.9.0 (2026-12-11)

### Added
- **Sign in with your Zebracat account:** `zebracat login` opens the browser, you press
  Allow, and the CLI is signed in. Videos then spend your **plan's credit**, the same as
  on zebracat.ai (an API key keeps spending the API dollar balance). OAuth 2.1 with PKCE
  against the API's own sign-in server, the one Claude and ChatGPT connect through.
  - On SSH or a machine with no display (or `--no-browser`) the CLI prints a link to open
    on any device and asks for the code that page shows.
  - The sign-in is renewed on its own before it runs out. Parallel runs share one renewal
    (a lock file): the server revokes a sign-in whose refresh token is used twice, so
    eight agents starting at once can't sign you out.
  - It is only sent to the server it was made for: a sign-in never goes to another server.
  - `zebracat logout` revokes it on the server, then removes it here.
- **`zebracat whoami`** (and `zebracat logout`) at the top level: email, plan, when it
  renews, plan credit left (`480 of 600`), API $ balance, and which of the two this
  sign-in spends. JSON adds `auth` (`account`|`api_key`) and `billing`
  (`plan_credit`|`api_dollar_balance`); `auth status` says the same without a network call.
- **Homebrew:** `brew install zebracatai/tap/zebracat` (macOS, Linux), with shell
  completions; the release writes the formula from its own `checksums.txt`
  (`tools/brewformula`). `zebracat update` on a Homebrew copy says `brew upgrade zebracat`.
- README: Homebrew, PowerShell (`irm … | iex`) and `npx @zebracat/cli` install lines.
- `docs/RELEASING.md`: the release steps, the tap and the checks after a release.

### Changed
- `zebracat login` / `auth login` at a terminal signs in with the account. A key given
  any way (`--api-key`, `--with-api-key`, piped on stdin, or no terminal) keeps the key
  login exactly as before, and `ZEBRACAT_API_KEY` still wins over anything stored.
- Signed in with the account, a refused token says the sign-in ended (`signed_out`, run
  `zebracat login`), and out of credit points at the plan upgrade page, not API credit.

## v0.8.0 (2026-12-08)

### Added
- **Media tools** (new help group, the API's category): `media models`, `media image`
  (the same command as `image`), `media clip`, `media reframe`, `media upscale`,
  `media remove-background`, `media captions`, `media transcribe`, `media remove-fillers`,
  `media lipsync`, `media avatar-talk`, `media reactions`, `media reaction`, `media clips`,
  `media music`, `media sound-effect`, `media virality` and `media get <media_id> [--wait]`.
  Every paid tool has `--dry-run` (the price, nothing spent), needs `--yes` off a terminal,
  sends an `Idempotency-Key` and can `--wait` on its `media_id`. A tool's file is
  `--task-id`, `--upload-id` or `--url` (a local file is uploaded first).
- **Video extras:** `video virality <task_id>`, `video rename <project_id> <name>`,
  `video delete <project_id>` (asks; `--yes` off a terminal), `video edits <task_id>`,
  `video edit <task_id> --ops <json|@file>` (reads the current rev with a dry run unless
  `--base-rev` is given; paid edits need `--yes`), `video from-link <url>` and
  `video from-link status <job_id>`.
- **Library:** `glossary list|create|get|update|delete` (terms from `--term` or
  `--terms-file`), `voice design <description>` (paid; `--dry-run`, `--wait`) and
  `voice design save <media_id> --candidate <id> --name <name>`, `avatar looks <avatar_id>`,
  `avatar look create <avatar_id> <description>` (paid), `avatar look use <avatar_id>
  <look_id|none>`, `avatar look delete <avatar_id> <look_id>`.
- **Workflows** (new help group): `workflow list|create|get|update|delete|pause|resume|run|
  runs|input|next|approve|auto-approve|drafts|draft|upcoming|approve-all|plan`, one per
  route of the API's Workflows category. The commands that can start a video now
  (`run`, `approve … make`, `auto-approve … on`, `draft … approve`, `approve-all`) ask on a
  terminal and need `--yes` off one; `workflow delete` too.
- The capability table copy maps every new command (`TestCapabilityTable` holds every row
  to a real command and every command to a row).

### Changed
- **Schema and capability table from the live API** (157 operations, was 122). The help text's
  allowed values follow it.
  Refreshed again on 2026-12-08: the paid `POST`s document `Idempotency-Key`,
  `GET /videos` its `limit`/`offset`/`status`, and the error codes the API answers.
- **Out of money says where to add it.** A `402` carries the server's `topup_url` /
  `upgrade_url` into the error envelope and the hint; without them the hint names
  `https://studio.zebracat.ai/developers` (where API credit is added), not the plan
  billing page. The conversation uses the same link.
- **A refused key says so.** The server's "Authentication failed. Please log in." and
  "Authentication credentials were not provided." print "The API key was not accepted."
  with a hint to check `ZEBRACAT_API_KEY` or run `zebracat auth login`. A typed answer from
  the server keeps its own words.
- **Keys are made at `https://studio.zebracat.ai/developers`**: login, the conversation's
  `/login`, the README and SKILL.md point there.
- **`zebracat image` uses `POST /images/generate`** when the server lists it, waits on
  `GET /media/{media_id}` and prints the image URL (`--no-wait` answers the `media_id`).
  New `--model`, `--aspect`, `--ref`, `--dry-run`, `--idempotency-key`, `--timeout`. The old
  flags (`--style`, `--width`, `--height`, `--n`) and an older server use `POST
  /generate_image`. Every image call sends an `Idempotency-Key`.
- **`zebracat video list --offset`** pages the list; the human view says where the next page
  starts. `--limit` is checked (1–100).
- README: the Commands block is generated from the binary (`make readme-commands`, kept
  equal by a test), npm install line, pin example `v0.8.0`, no Homebrew, Go 1.24+.
- `go.mod` says Go 1.24: Go 1.22 builds don't start on macOS 26.

## v0.7.0 (2026-11-20)

### Changed
- **Pictures upload to the public API.** `--image` and pasted/dropped pictures go to
  `POST /api/v1/public/uploads` (one multipart `file`, PNG/JPEG/WebP ≤ 12 MB) instead of the
  dashboard's `/api/user/upload_assets`, which `api.zebracat.ai` does not serve. A picture
  sent without a kind uses the server's `kind_hint`, else `other`.
- **`zebracat swap` checks the server first.** When the server's OpenAPI lists no
  `/character-swap` routes the swap says so (exit 1, "has no Character Swap API") instead of
  answering a 404, and nothing is analysed or charged. New `zebracat swap status <job_id>
  [--wait]` reads a swap job.
- **`zebracat update` refuses an unchecked download.** A release whose `checksums.txt` can't
  be read is no longer installed without a check.
- **`install.sh` verifies the archive** against the release's `checksums.txt` (`sha256sum`
  or `shasum`) and installs nothing on a mismatch or a missing line.

### Removed
- `zebracat studio script|hooks|voice|image|clip|job`: the Studio API was removed from the
  server. `zebracat script` and `zebracat image` keep using the classic endpoints and never
  call `/studio/*`.
