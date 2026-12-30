<div align="center">

# 🦓 Zebracat CLI

**Make AI videos from the command line. Drive Zebracat with code, not clicks.**

[![Release](https://img.shields.io/github/v/release/zebracatai/zebracat-cli?color=7c3aed)](https://github.com/zebracatai/zebracat-cli/releases)
[![Go](https://img.shields.io/badge/go-1.24+-7c3aed)](https://go.dev)
[![License](https://img.shields.io/badge/license-MIT-7c3aed)](LICENSE)
[![GitHub stars](https://img.shields.io/github/stars/zebracatai/zebracat-cli?style=flat&color=7c3aed)](https://github.com/zebracatai/zebracat-cli/stargazers)

<img src="docs/demo.gif" alt="Four short videos made with Zebracat: a product close-up, an anime-style animation, a street interview and a cinematic scene" width="688">

<sub>Example videos made with Zebracat.</sub>

</div>

---

`zebracat` turns ideas, scripts, blog posts, and audio into finished videos — from your
terminal, your CI pipeline, or an AI coding agent. JSON in, JSON out.

## Built for

- **Coding agents** — Claude Code, Cursor, Codex. Stable JSON + exit codes.
- **CI/CD** — generate release-note vlogs, weekly recaps, localized variants.
- **Bulk jobs** — translate 100 videos in a shell loop.
- **Humans** — `--human` gives you clean, colorful tables.

## Install

| Where | Command | Update with |
|---|---|---|
| macOS / Linux / WSL (one line, no dependencies) | `curl -fsSL https://cli.zebracat.ai \| bash` | `zebracat update` |
| Homebrew (macOS, Linux) | `brew install zebracatai/tap/zebracat` | `brew upgrade zebracat` |
| Windows, PowerShell 5.1 or 7+ | `irm https://raw.githubusercontent.com/zebracatai/zebracat-cli/main/install.ps1 \| iex` | `zebracat update` |
| Windows, Scoop | `scoop bucket add zebracat https://github.com/zebracatai/scoop-bucket` then `scoop install zebracat` | `scoop update zebracat` |
| npm (Node.js 18+; macOS, Linux, Windows) | `npm install -g @zebracat/cli` | `npm install -g @zebracat/cli@latest` |
| npx, no install | `npx @zebracat/cli login` | always the latest |
| Debian, Ubuntu (.deb) | `curl -LO https://github.com/zebracatai/zebracat-cli/releases/latest/download/zebracat_linux_amd64.deb && sudo dpkg -i zebracat_linux_amd64.deb` | the same line again |
| Fedora, RHEL, openSUSE (.rpm) | `sudo dnf install https://github.com/zebracatai/zebracat-cli/releases/latest/download/zebracat_linux_amd64.rpm` | the same line again |
| Alpine (.apk) | `curl -LO https://github.com/zebracatai/zebracat-cli/releases/latest/download/zebracat_linux_amd64.apk && sudo apk add --allow-untrusted zebracat_linux_amd64.apk` | the same line again |
| Arch, Manjaro (.pkg.tar.zst) | `curl -LO https://github.com/zebracatai/zebracat-cli/releases/latest/download/zebracat_linux_amd64.pkg.tar.zst && sudo pacman -U zebracat_linux_amd64.pkg.tar.zst` | the same line again |
| Docker (amd64, arm64) | `docker run --rm -e ZEBRACAT_API_KEY ghcr.io/zebracatai/zebracat video list` | `docker pull ghcr.io/zebracatai/zebracat` |
| Go 1.25+ | `go install github.com/zebracatai/zebracat-cli@latest` (the binary is named `zebracat-cli`) | the same line again |
| Any OS, by hand | a `zebracat_<os>_<arch>` archive from [Releases](https://github.com/zebracatai/zebracat-cli/releases/latest) | `zebracat update` |

On ARM Linux replace `amd64` with `arm64` in the package links. The `.rpm` and `.apk`
packages are not signed yet: `dnf` installs them with a warning, `apk` needs
`--allow-untrusted`, plain `rpm -i` needs `--nosignature`, and `pacman -U` takes the
downloaded file (given the URL it also looks for a `.sig`); each package's sum is in
the release's `checksums.txt` and its build provenance is attested
(`gh attestation verify <file> --repo zebracatai/zebracat-cli`).

```bash
# macOS / Linux / WSL — one line, no dependencies
curl -fsSL https://cli.zebracat.ai | bash

# Homebrew (macOS, Linux) — `brew upgrade zebracat` updates it
brew install zebracatai/tap/zebracat

# Windows (PowerShell 5.1 or 7+)
irm https://raw.githubusercontent.com/zebracatai/zebracat-cli/main/install.ps1 | iex

# Windows with Scoop
scoop bucket add zebracat https://github.com/zebracatai/scoop-bucket
scoop install zebracat

# no install at all: run it once through npx (Node.js 18+; fetches the right binary)
npx @zebracat/cli login

# pin a specific version
curl -fsSL https://cli.zebracat.ai | ZEBRACAT_INSTALL_VERSION=v0.11.0 bash

# or with npm (Node.js 18+; macOS, Linux, Windows)
npm install -g @zebracat/cli

# Debian / Ubuntu
curl -LO https://github.com/zebracatai/zebracat-cli/releases/latest/download/zebracat_linux_amd64.deb
sudo dpkg -i zebracat_linux_amd64.deb

# Docker: sign in with an API key from the environment
docker run --rm -e ZEBRACAT_API_KEY ghcr.io/zebracatai/zebracat whoami

# or with Go 1.25+ (older Go builds don't start on macOS 26)
go install github.com/zebracatai/zebracat-cli@latest   # installs as `zebracat-cli`

# or grab a binary from the Releases page
```

> The installer downloads binaries from GitHub Releases and checks each archive against the
> release's `checksums.txt` (with `sha256sum` or `shasum`) before installing it. `https://cli.zebracat.ai`
> (and `/install.sh`) serves this repo's `install.sh` live from `main`; the raw GitHub
> URL `https://raw.githubusercontent.com/zebracatai/zebracat-cli/main/install.sh` works too.

## Talk to it

Run `zebracat` (or `zebracat create "<idea>"`) and say what you want. It works like
the studio's chat (the same plan engine as /chat): Zebracat writes a **plan**, you
change it **in plain words**, and nothing is spent until you choose **Generate**.

```
 ▙               ▟
 █ ▖           ▗ █
 █ █           █ █    Zebracat v0.11.0
 █ █ █ █ █ █ █ █ █    you@example.com · $208.25 API balance
 █ █ █ █ █ █ █ █ █    ~/projects/coffee
 █ █ █ █ █ █ █ █ █
 █ █ █ █ █ █ █ █ █    Describe a video, paste a script or a link.
 █ █ █ █ █ █ █ █ █    /help for commands · ctrl+c twice to quit
 ▝ ▀ █ █ █ █ █ ▀ ▘
       ▀ █ ▀
───────────────────────────────────────────────────────────────────────
› hi
───────────────────────────────────────────────────────────────────────
● Hi! What should your video be about? Tell me the idea, a product, a story, or a topic.
› a 20-second video on why cats knock things off tables
▄▄ Writing the screenplay… (0:21 · esc to interrupt)
╭─────────────────────────────────────────────────────────────────────╮
│ Why cats knock things off tables                                    │
│ Type AI video · Style Cinematic · Format vertical · Length 20 s ·   │
│ Scenes 4                                                            │
│ Audio voice-over · Language english                                 │
│                                                                     │
│ 1. (5s) Ever wondered why your cat swipes your mug off the table?   │
│ …                                                                   │
│ Price  96 credits ($19.20) from your API balance                    │
│ Studio https://studio.zebracat.ai/chat/0b7e6a52-…                   │
╰─────────────────────────────────────────────────────────────────────╯
❯ Generate (96 credits)
  Discard
```

The mark is the real Zebracat logo (the striped cat-head shield from `logo.svg`), drawn
in `#6B3BF4` (nearest 256-colour on older terminals, plain with `NO_COLOR`). It follows
the window: 17×10 on a normal or full-screen terminal (never bigger), 9×5 on a small
one, a 1-row mark on a tiny one, and redraws when you resize.

The input stays on the **last lines of the terminal**, with the conversation scrolling
above it (your terminal's scrollback keeps everything). Under it, a two-line status
footer: what you can do now, then your **plan, balance, credits, account and version**
(cut from the end on a narrow terminal; the balance refreshes after you spend):

```
───────────────────────────────────────────────────────────────────────────────
› Describe your video, paste a script or a link
───────────────────────────────────────────────────────────────────────────────
  / for commands · alt+enter new line · ↑ history
  Cat Mode · $208.25 API balance · 1,240 credits · you@example.com · v0.11.0
```

- **Type an idea, paste a script, or paste a link.** A TikTok / YouTube / Reel link is
  read like the studio reads it: "clone this" copies it, "like this but about matcha"
  uses it as inspiration. A lone web-page link becomes a video about that page.
  Multi-line pastes keep their lines (Alt+Enter adds a line); `/script <file>` loads one.
- **When the plan asks something** ("What should your video be about?", or a question
  with options), that's Zebracat's turn — just answer; your first message goes with it.
- **The plan card** shows the video type (AI video, stock footage, brainrot…), style,
  format, length, scenes, voices and the price, and links the plan in the studio's /chat.
  A plan whose screenplay is written at Generate shows the studio's estimate and says
  the exact price comes then; stock footage says why it costs no scene credits.
- **Under the card: `❯ Generate (N credits)` / `Discard`.** ↑/↓ and Enter, or **g** /
  **d**. Generate is the studio's Generate (it writes the screenplay first when the plan
  has none yet). Discard lets the plan go (nothing is charged) and you start again.
  A balance that doesn't cover it is told so instead.
- **Or just type a change** in plain words ("use a female voice", "drop scene 3"): the
  plan is changed, and the card and the choice come back. (A change that starts with g
  or d: type a space first.)
- **The animated mark** shows what the server is doing (writing the screenplay, making
  the scenes, exporting the MP4), the elapsed time, and **Esc** to stop waiting.
  Esc and Ctrl+C never cancel anything: a paid video keeps being made.
- **Keys:** Enter send · Alt+Enter new line · ↑/↓ history · Tab completes `/` commands ·
  Ctrl+O opens the finished video · Ctrl+C clears the line, twice quits.
- **Commands:** `/help`, `/new`, `/generate`, `/plan`, `/open`, `/script`, `/videos`,
  `/status`, `/balance`, `/voices`, `/styles`, `/login`, `/logout`, `/update`, `/clear`, `/exit`.
- `NO_COLOR` turns colour off; output stays in your scrollback after you exit.

### Pictures: paste or drop them in

Attach pictures to your message (a product, a person, a place, a style). They show in
the input as chips, `[Image #1 · 1080×1920 · 240 KB]` (paste with **Ctrl+V**, or **Alt+V**); **Backspace** on an empty line
removes the last one. On send they're uploaded to the API (`POST /api/v1/public/uploads`),
and the plan uses them. PNG, JPEG or WebP, up to 12 MB each; several per message are fine.

| Where | Paste a picture | Drop a file |
|---|---|---|
| macOS (Terminal, iTerm2, Ghostty, WezTerm, Kitty) | copy the picture, press **Ctrl+V** (not Cmd+V: the terminal keeps Cmd+V for text) | drag the file into the window |
| Linux (Wayland) | **Ctrl+V**, needs `wl-clipboard` (`wl-paste`) | drag the file in |
| Linux (X11) | **Ctrl+V**, needs `xclip` | drag the file in |
| Windows (Windows Terminal, PowerShell) | **Alt+V** (Windows Terminal keeps Ctrl+V for its own text paste); read through PowerShell. WSL: use a drop or a path | drag the file in |
| over SSH, in tmux on a remote box, in containers | Ctrl+V reads the *remote* clipboard, which has no picture | paste the file's path instead |

A dropped or pasted path (`/Users/me/photo.png`, a quoted path, `my\ photo.png`,
`file://…`) becomes a chip when the file is a picture; any other text stays text.
Text pastes, even long multi-line scripts, go into the input as one paste.

Pictures go with a new video. The plan chat takes words only, so to add pictures to an
existing plan, start a new video (`/new`) with them.

**Scripts and agents never get a prompt.** Without a terminal (a pipe, CI) or with
`--json`, `zebracat` alone exits 2 (`needs_terminal`), and `zebracat create` writes the
plan and prints it with its quote as JSON:

```bash
zebracat create "why cats knock things off tables" --json   # plan + quote, never spends
zebracat create "…" --yes --json                            # plan, generate, wait (spends)
zebracat create --script script.txt --json
zebracat create "a launch video for this mug" --image mug.png:product --json   # pictures: <path>[:person|place|product|style|logo|other]
zebracat create https://youtu.be/abc123 --json              # a link, like the studio
```

Every older command below keeps working unchanged.

## Authentication

`zebracat login` at a terminal, and `/login` in the conversation, ask how you want to
sign in. ↑/↓ and Enter pick, Esc cancels:

```
❯ Sign in with your Zebracat account (opens your browser)
  Enter an API key
```

`zebracat whoami` always says which one pays:

| Sign-in | How | Videos spend |
|---|---|---|
| **Your Zebracat account** | a page in your browser asks you to Allow; your email and password (or Google) are typed only there | your **plan's credit**, the same as on zebracat.ai |
| **An API key** | pasted hidden, or `ZEBRACAT_API_KEY` | the **API dollar balance** (pay-as-you-go; keys at [studio.zebracat.ai/developers](https://studio.zebracat.ai/developers)) |

```bash
zebracat login                 # choose: your account or an API key
zebracat login --web           # your account, no question (browser, then Allow)
zebracat login --no-browser    # SSH / no display: open the link on any device, paste the code
zebracat whoami                # account, plan, plan credit left, API $ balance, what pays
zebracat logout                # revokes the sign-in on the server and removes it here

zebracat login --with-api-key  # an API key, no question (pasted hidden)
echo "$KEY" | zebracat login   # piped key (CI), checked before it is saved
export ZEBRACAT_API_KEY=sk-…   # …or just set the env var (CI/agents)
zebracat auth status           # how am I signed in? (no network call)
```

The sign-in is stored in `~/.zebracat/credentials.json` (readable only by you). It is
renewed on its own before it runs out (parallel runs share one renewal), it is only ever
sent to the server it was made for, and one sign-in is kept at a time: signing in one
way replaces the other, and a sign-in that fails or is cancelled leaves the stored one
alone. `ZEBRACAT_API_KEY` wins over a stored sign-in: to use the account you just signed
in with, run `unset ZEBRACAT_API_KEY`. Scripts and agents should set the key; the choice
is only shown to a person at a terminal, never with a flag, a pipe, `--json` or in CI.

## Quick start

Videos are made by **Director v2** — the same engine as the dashboard's `/chat`. It
writes a **plan** (the screenplay: scenes, words, voices, look), then generates it.

**See the price first** (no sign-in needed; nothing is made or spent):

```bash
zebracat video price --seconds 30                 # about what it costs
zebracat video price --seconds 30 --quality quick
```

**Plan first** — planning is free. Read the plan, change it, see the price, then generate:

```bash
id=$(zebracat video create --brief "Why cats knock things off tables" --seconds 20 --plan-only --wait | jq -r .task_id)
zebracat plan show "$id"                                   # the screenplay, scene by scene
zebracat plan chat "$id" "make it funnier"                 # change it in plain words…
zebracat plan edit "$id" --tool set_duration --args '{"seconds":15}'   # …or with a structured edit
zebracat video quote "$id"                                 # exactly what Generate charges
zebracat video generate "$id" --yes --wait                 # spend, make, render
zebracat video download "$id" -o out.mp4
```

**One call** — plan, generate and render, then print the finished video. In a script this
**spends without asking**:

```bash
zebracat video create "A 30-second explainer on compound interest" --wait
```

**What would it cost?** `--dry-run` validates and quotes; it creates and charges nothing:

```bash
zebracat video create --brief "…" --seconds 30 --quality cinematic --dry-run
zebracat video generate "$id" --dry-run
```

More ways in:

```bash
zebracat video create --script script.txt --audio dialogue --aspect horizontal
zebracat video create --url https://example.com/post --wait          # from a web page
zebracat video create --brief "coffee on the street" --preset street_interview \
  --upload https://…/me.png:person --upload https://…/cafe.jpg:place
zebracat video clone --url https://www.tiktok.com/@x/video/1 --mode generate_similar --topic "home coffee" --wait
zebracat video translate --url https://…/in.mp4 --to spanish --render --wait
```

Character Swap (paid plans, per second; on servers whose API lists it):

```bash
zebracat swap --video https://…/clip.mp4 --character https://…/face.jpg --consent --dry-run   # the quote
zebracat swap status <job_id> --wait
```

### Phases

`video status` (and every `--wait`) reads the task's **phase**:

| phase | meaning | `--wait` |
|---|---|---|
| `planning` | the plan is being written | keeps waiting |
| `needs_input` | the plan has a question — answer with `video answer` | **stops** (exit 0) |
| `plan_ready` | review, then `video generate` | **stops** with `--plan-only` / `video status` |
| `generating`, `rendering` | making the clips, exporting the MP4 | keeps waiting |
| `completed`, `failed`, `cancelled` | done | **stops** |

v1 task ids (older videos) keep their v1 `status`.

### Money

- `--dry-run` (on `video create`, `video generate`, `swap`) answers the quote and spends
  nothing.
- `video generate` and `swap` on a terminal show the quote and ask; scripts and agents
  are never asked and must pass `--yes`. `swap` also needs `--consent`: you state you
  have the right to use the face.
- Every paid POST sends an `Idempotency-Key` (a fresh UUID per run, printed as
  `idempotency_key`); re-run with `--idempotency-key <that key>` and the server
  answers the first result instead of spending twice.

## Commands

Every command, grouped as in `zebracat --help`. `[paid]` spends credits or API
balance and needs `--yes` off a terminal. Generated from the binary
(`make readme-commands`); `zebracat commands --json` has the flags too.

<!-- commands:start (make readme-commands writes this block) -->
```
# Videos
zebracat chat                     Open the interactive Zebracat conversation
zebracat create                   Make a video: writes the plan and its price; --yes also generates it  [paid]
zebracat plan chat                Change the plan in plain words (the dashboard's plan chat)
zebracat plan edit                Apply one structured edit to the plan
zebracat plan show                Show the plan (screenplay) as the dashboard card reads it
zebracat plan undo                Undo the last plan change (or go back to --to-rev)
zebracat video answer             Answer the question a plan stopped on (phase needs_input)
zebracat video cancel             Cancel a video before it generates
zebracat video create             Make a video: writes the plan and its price; --yes also generates it  [paid]
zebracat video delete             Delete a video's project for good (asks; --yes off a terminal)
zebracat video download           Download a finished video (or print its URL)
zebracat video edit               Edit a made video (captions, a line, re-animate a scene) and render it  [paid]
zebracat video edits              Read a made video for editing: its lines, scenes and rev
zebracat video from-link          Ad variants from a product link: up to 5 plans with different hooks
zebracat video from-link status   Read an ad-variants job: its briefs and the variants' task ids
zebracat video generate           Generate the video from its plan (spends credits or API balance)  [paid]
zebracat video get                Get a video's status and details
zebracat video list               List your videos
zebracat video price              About what a video costs, before you plan it (no sign-in needed)
zebracat video quote              What Generate will charge for the current plan
zebracat video rename             Rename a video's project
zebracat video status             Get a video's phase/status (optionally --wait)

# Remake a video
zebracat swap                     Character swap: put a face into a clip (paid per second; --dry-run for the quote)  [paid]
zebracat swap options             Price per second, length limits and whether your account can swap
zebracat swap status              Read a swap job (optionally --wait)
zebracat video clone              Make a new video from a reference video (spends credits)  [paid]
zebracat video translate          Translate and dub a video into another language (spends credits)  [paid]

# Media tools
zebracat media avatar-talk        Make a photo or an avatar talk (a script or an audio)  [paid]
zebracat media captions           Burn captions into a video  [paid]
zebracat media clip               Generate one AI video clip from a prompt (paid; --dry-run for the price)  [paid]
zebracat media clips              Cut a long video into short clips  [paid]
zebracat media get                Read a media job (optionally --wait for its result)
zebracat media image              Make an AI image from a prompt (waits for it; --dry-run for the price)  [paid]
zebracat media lipsync            Lip-sync a video to new words (a script or an audio)  [paid]
zebracat media models             The image and clip models, their prices and what each takes
zebracat media music              Make a music track from a description  [paid]
zebracat media reaction           Make a reaction video: a reaction, then your product video  [paid]
zebracat media reactions          The reaction library: people, your characters and the reactions (recipes)
zebracat media reframe            Reframe a video to 9:16 or 1:1, keeping the speaker in shot  [paid]
zebracat media remove-background  Remove the background from a photo or video  [paid]
zebracat media remove-fillers     Cut filler words and long pauses out of a talking video or audio  [paid]
zebracat media sound-effect       Make a sound effect from a description  [paid]
zebracat media transcribe         Turn a video or audio into text  [paid]
zebracat media upscale            Upscale a video or picture to 1080p or 4K  [paid]
zebracat media virality           Score any video's virality (a link or a library video)  [paid]
zebracat video virality           Read one of your videos' virality score

# Inspiration
zebracat inspiration search       Search viral videos by keyword (or trending for your brands)
zebracat inspiration transcript   What an Inspiration video says (its words or on-screen text)

# Catalogs
zebracat avatar list              List avatars
zebracat background list          List background clips (Subway, Minecraft, satisfying, …)
zebracat language list            List voice-over languages (--translate: translation targets)
zebracat model list               List qualities, their models and credits per 5 s
zebracat music list               List background music for a mood
zebracat music search             Search background music by words
zebracat preset list              List presets for `create --preset`
zebracat style list               List visual styles (id and name, by category)
zebracat template list            List video templates
zebracat template resolve         Fill a template's blanks; answers the brief that makes its video
zebracat video types              List video types: who can use each and how it is priced
zebracat voice list               List voices (50 by default; --search, --all)

# Library
zebracat avatar clone             Make your own avatar from a photo or a video
zebracat avatar clone status      Show whether your avatar is ready
zebracat avatar look create       Make new looks of your avatar: an outfit and a place (paid; --dry-run)  [paid]
zebracat avatar look delete       Delete one of your avatar's looks
zebracat avatar look use          Choose the look your avatar is filmed in (none = its own photos)
zebracat avatar looks             List one of your avatars' looks (outfits and places)
zebracat brand create             Create a brand kit
zebracat brand delete             Delete a brand kit
zebracat brand get                Show one brand kit
zebracat brand list               List your brand kits
zebracat brand update             Change a brand kit
zebracat character create         Save a character (a name, a description, a picture)
zebracat character delete         Delete a saved character
zebracat character get            Show one saved character
zebracat character list           List your saved characters
zebracat character suggest        Suggest characters for a video idea
zebracat character update         Change a saved character
zebracat glossary create          Create a glossary
zebracat glossary delete          Delete a glossary
zebracat glossary get             Show one glossary and its terms
zebracat glossary list            List your glossaries
zebracat glossary update          Rename a glossary or replace its terms
zebracat upload                   Upload a picture, video or audio file; answers its URL
zebracat upload list              List your uploads
zebracat voice clone              Clone a voice from an audio sample (counts against your plan's voices)  [paid]
zebracat voice clones             List your cloned voices
zebracat voice delete             Delete one of your cloned voices
zebracat voice design             Design a voice from a description: a few candidates to listen to (paid; --dry-run)  [paid]
zebracat voice design save        Keep one designed candidate as your own voice (no credits; uses a voice slot)
zebracat voice get                Show one of your cloned voices
zebracat voice rename             Rename one of your cloned voices

# Publish
zebracat post cancel              Cancel a scheduled post
zebracat post connect             Connect a social account: answers the link to open in your browser
zebracat post connected           List your connected social accounts
zebracat post disconnect          Disconnect a social account
zebracat post edit                Change the caption or hashtags of a post that has not gone out yet
zebracat post get                 Show one post and how it went on each platform
zebracat post list                List your posts
zebracat post schedule            Post a video now or at a time (posts publicly: needs --yes)  [paid]

# Account
zebracat account pricing          Show pay-as-you-go pricing
zebracat account show             Show your account, plan and credit balances
zebracat account usage            Show API usage: per key, or every charge with --detail
zebracat auth login               Sign in with your Zebracat account (or an API key)
zebracat auth logout              Sign out: revoke the account sign-in and remove stored credentials
zebracat auth status              Show how this CLI is signed in (no network call; whoami checks it)
zebracat auth whoami              Show the signed-in account, its plan, credit left and what pays
zebracat login                    Sign in with your Zebracat account (same as `zebracat auth login`)
zebracat logout                   Sign out (same as `zebracat auth logout`)
zebracat whoami                   Show your account, plan and credit left (same as `zebracat auth whoami`)

# Webhooks
zebracat webhook create           Create a webhook
zebracat webhook delete           Delete a webhook
zebracat webhook get              Show one webhook
zebracat webhook list             List webhooks
zebracat webhook test             Send a signed sample event to a webhook
zebracat webhook update           Change a webhook (URL, name, events, on/off, new secret)

# Workflows
zebracat workflow approve         Make or skip the plan waiting for you (make spends credits: needs --yes)  [paid]
zebracat workflow approve-all     Approve many drafts at once (a due one starts now: needs --yes)  [paid]
zebracat workflow auto-approve    Make drafts at their time without asking (on can start a due draft now: needs --yes)  [paid]
zebracat workflow create          Create a workflow (its source, schedule and delivery as JSON)
zebracat workflow delete          Delete a workflow for good (asks; --yes off a terminal)
zebracat workflow draft           Approve, skip, regenerate or edit one draft (approve can start it now: needs --yes)  [paid]
zebracat workflow drafts          A workflow's upcoming videos (drafts)
zebracat workflow get             Show one workflow: its settings, state and next video
zebracat workflow input           Give an input workflow its next link, idea or script
zebracat workflow list            List your workflows
zebracat workflow next            Swap the next video for another idea, or edit it in your words
zebracat workflow pause           Pause a workflow
zebracat workflow plan            Plan my videos: a week of drafts from one ask (writing the plan is free)
zebracat workflow resume          Resume a workflow (the next run is the next slot from now)
zebracat workflow run             Run a workflow now: makes a real video and spends credits (needs --yes)  [paid]
zebracat workflow runs            List a workflow's runs
zebracat workflow upcoming        Upcoming videos across all your workflows
zebracat workflow update          Rename a workflow or change its settings

# Legacy
zebracat image                    Make an AI image from a prompt (spends API balance; --dry-run for the price)  [paid]
zebracat script                   Write a voice-over script from an idea (old call; spends API balance)  [paid]
zebracat video prompt-styles      List narration styles of the old script command

# This CLI
zebracat api                      Call any public API route with your key (raw JSON in and out)
zebracat commands                 List every command, its flags and whether it spends (--json for agents)
zebracat config list              Show current settings
zebracat config set               Set a setting (base_url | mcp_url | output)
zebracat doctor                   Check this install: which zebracat runs, other copies on PATH, sign-in, updates
zebracat update                   Update the CLI to the latest release
zebracat version                  Print the CLI version, commit and install path
```
<!-- commands:end -->

Run `zebracat <command> --help` for full flags. The allowed values in the help text
(media types, audio modes, qualities, presets, clone modes, edit tools) are generated
from the API's OpenAPI schema.

Old flags still work and print a note on stderr: `--prompt` (= `--brief`),
`--type`/`--footage` (→ `--media-type`; `ai_avatar` → an AI video with the presenter
speaking, add them with `--upload <portrait>:person`), `--duration` (→ `--seconds`),
`--from` (→ `--input`). `--mood`/`--prompt-style` have no v2 meaning and are ignored.
Audio-to-video stays on v1: `--audio-file <url>`.

## Output: themed for you, JSON for scripts

In a terminal you get **themed, branded output** (purple tables, key/value blocks);
when piped or scripted it emits **JSON** automatically. Force either with `--human`
or `--json` (or set `ZEBRACAT_OUTPUT`). Finished videos print a **studio link**
(`studio.zebracat.ai/storyboard/<id>`) and the MP4 when rendered — never raw JSON.

## Output & exit codes (agent-friendly)

- **stdout** is JSON by default — pipe it into `jq`, scripts, or an agent.
- **stderr** carries the structured error envelope. API errors keep the server's
  typed fields:
  ```json
  { "error": { "code": "insufficient_funds", "message": "...", "hint": "...",
               "type": "insufficient_funds", "retryable": false, "request_id": "req_…" } }
  ```
- **exit codes**: `0` ok · `1` API/network · `2` usage · `3` auth · `4` timeout.

| error `type` | exit | what to do |
|---|---|---|
| `invalid_request` | 2 | fix the arguments (`field`, `allowed_values` in the message) |
| `authentication`, `permission` | 3 | set a valid `ZEBRACAT_API_KEY` |
| `insufficient_funds` | 1 | top up; the `hint` says where |
| `rate_limited` | 1 | `retryable: true` — wait and retry (`--wait` honours `Retry-After`) |
| `conflict` | 1 | the plan changed: re-read it and retry with its `rev` |
| `not_found`, `engine`, `unavailable` | 1 | see `message`; quote `request_id` to support |
| (local) timeout | 4 | the job is still running — `zebracat video status <id> --wait` |

Add `--human` for tables and color (auto-disabled when output isn't a terminal or `NO_COLOR` is set).

## Async pattern

Video generation is asynchronous. Either block:

```bash
zebracat video create --brief "..." --wait --timeout 45m
```

…or submit and poll yourself (exit `4` on timeout, with the task still running):

```bash
id=$(zebracat video create --brief "..." | jq -r .task_id)
zebracat video status "$id"          # .phase
```

## Configuration

`~/.zebracat/config.json` (settings) and `~/.zebracat/credentials.json` (secrets, `0600`).
Override per-invocation with `--base-url`, `--api-key`, or the `ZEBRACAT_API_KEY`,
`ZEBRACAT_BASE_URL`, `ZEBRACAT_OUTPUT` environment variables.

## Updating

```bash
zebracat update           # download the latest release, check it against checksums.txt, replace this binary, start it
zebracat update --check   # just tell me if an update is available
```

On launch the CLI checks GitHub's latest release at most **once a day** (cached in
`~/.zebracat/update.json`, 1.5 s at most, never blocking or failing a command). In the
conversation the welcome box offers it: **press `u`** and the new version installs and
opens in place ("✓ Updated from v0.3.0"). Other commands print one line on stderr:

```
↑ Zebracat CLI v0.4.1 is available — run `zebracat update`
```

`zebracat update` on a terminal starts the new version right away (`--no-relaunch`,
`--json` and scripts only update). The check is off with `ZEBRACAT_NO_UPDATE_CHECK=1`, in
CI, with `--quiet`, and when stderr is not a terminal. Copies a package manager owns
(npm, Homebrew, `go install`, Scoop, winget, the .deb/.rpm/.apk/Arch packages) are not
replaced: `zebracat update` prints that manager's own command (`npm install -g @zebracat/cli@latest`,
`brew upgrade zebracat`, `scoop update zebracat`, …).

**Two copies?** `zebracat doctor` lists every `zebracat` on your PATH, which one runs,
its version and how to remove the others (an old `npm install -g @zebracat/cli` copy
can shadow the one `install.sh` put in `~/.local/bin`). `zebracat --version` prints the
path of the binary that answered.

## Development

`make build` · `make test` · `make vet` · `make openapi` (refresh the schema copy and
the generated enums from the live server). How the code is laid out and how a request
flows through it: [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md).

## License

MIT © Zebracat
