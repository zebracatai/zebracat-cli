---
name: zebracat-cli
version: 0.8.0
description: |
  Make AI videos from the terminal with the Zebracat CLI. Use when the user wants to
  generate, plan, edit, price, translate, clone, list or download Zebracat videos, swap a
  face into a clip (Character Swap), or manage voices/avatars/account from a shell or an
  agent. Wraps `zebracat` (JSON out, stable exit codes).
argument-hint: "[idea or topic]"
allowed-tools: Bash, Read, Write
metadata:
  openclaw:
    requires:
      env:
        - ZEBRACAT_API_KEY
    primaryEnv: ZEBRACAT_API_KEY
---

# Zebracat CLI skill

> 🦓 **Using: zebracat-cli** — driving Zebracat from the terminal.

## Preflight

1. Is the CLI installed? `zebracat version` (exit 0 = yes). If not:
   `curl -fsSL https://raw.githubusercontent.com/zebracatai/zebracat-cli/main/install.sh | bash`
2. Are we authenticated? `zebracat auth status`. `auth` is `account` (the person ran
   `zebracat login`; videos spend the plan's credit) or `api_key` (`ZEBRACAT_API_KEY`;
   paid from the API dollar balance); `zebracat whoami` shows the balance that pays. Otherwise stop and ask
   the user to run `zebracat login` themselves: it asks them to pick their Zebracat account
   (their browser opens) or an API key (https://studio.zebracat.ai/developers). In the
   `zebracat` conversation the same choice is `/login`. Never run `zebracat login` for them
   unasked, and never ask for their password: it is typed only on the Zebracat page.

## Make a video: plan first, one command (preferred)

```bash
zebracat create "<the user's idea, script or link>" --json   # never prompts, never spends
```

Answers `{task_id, phase: "plan_ready", plan, quote, next}` (or `phase: "needs_input"` with
`.question`). Show the user the plan and `quote`; change it with `zebracat plan chat`;
generate only after they agree: `zebracat video generate <task_id> --yes --wait`.
A video link (TikTok/YouTube/Reel) in the text is sent like the studio sends it: the
plan decides whether to clone it or use it as the topic. `--yes` on `create` plans AND
generates (spends) — only when the user already agreed.

Pictures the user gives you: `--image <path>[:person|place|product|style|logo|other]`
(repeatable; PNG/JPEG/WebP ≤12 MB). They are uploaded to `POST /api/v1/public/uploads`
and sent as the plan's `uploads` (no kind given: the server's `kind_hint`, else `other`).

Don't run bare `zebracat` from an agent: it is the human conversation and, without a
terminal, exits 2 (`needs_terminal`). A brief with nothing to film ("hi") ends with
`phase: "failed"`, `error.code: "plan_blocked"` and the plan's question in
`error.message`: ask the user that question and send their answer (with the first
message) as a new `zebracat create`. `zebracat doctor --json` shows which binary runs.

## Make a video: one line

```bash
zebracat video create "<the user's idea>" --wait --timeout 45m
```

Director v2 writes a plan, generates it and renders the MP4. With `--wait` the JSON has
`phase: "completed"` and `video_url`. If it stops at `phase: "needs_input"`, read
`.question` and answer (below).

## Make a video: plan first (preferred when money matters or the brief is vague)

```bash
id=$(zebracat video create --brief "<idea>" --plan-only --wait | jq -r .task_id)   # stops at plan_ready
zebracat plan show "$id"                       # show the user .screenplay / summary_lines
zebracat video quote "$id"                     # .credits, .usd, .why — tell the user the price
# change it if the user asks:
zebracat plan chat "$id" "<the user's words>"  # free, 20/hour
zebracat plan edit "$id" --tool set_duration --args '{"seconds":15}'
# only after the user says yes:
zebracat video generate "$id" --yes --wait
zebracat video download "$id" -o out.mp4
```

- `--dry-run` on `video create` / `video generate` returns the quote and spends nothing.
- `video generate` without `--yes` refuses in scripts (exit 2, `confirmation_required`):
  never pass `--yes` before the user agreed to the quote.
- Plan questions: `zebracat video status "$id"` shows `.question.id`; answer with
  `zebracat video answer "$id" --question <id> --answer "<text>"`, then wait again.

## Flags that matter

- What the brief is: `--input idea|script|vo-script|script-scenes|url`; `--script <file>`,
  `--url <page>`, `--file <brief-file>` set it for you.
- Look and sound: `--media-type ai_video|ai_image_video|brainrot|stock`,
  `--audio narration|dialogue|silent`, `--aspect vertical|horizontal|square`,
  `--quality quick|balanced|cinematic|auto`, `--seconds N`, `--language`.
- Assets: `--voice <id>`, `--style <id>`, `--preset <slug>` (`zebracat presets list`),
  `--upload <url>[:person|place|product|style|other]` (repeatable), `--brand <id>`.
- `--no-render` keeps an editable project; `--idempotency-key <k>` makes a retry safe
  (the default key is printed as `idempotency_key`).

Only pass what the user said; Director v2 decides the rest from the brief.

## Other jobs

```bash
zebracat video status <task_id> --wait        # .phase
zebracat video clone --url <video> --mode remix|generate_similar|recreate_script [--topic] --wait
zebracat video translate --url <mp4-url> --to spanish --render --wait
zebracat swap --video <clip-url> --character <face-url> --consent --dry-run   # paid plans: quote first
# --consent only when the user confirmed they may use that face; never add it yourself
zebracat swap status <job_id> --wait                     # .result.video_url
zebracat models list ; zebracat presets list ; zebracat voice list --language english
zebracat account show                                    # balances
```

## Rules

- Parse stdout as JSON; **don't** add `--human`. Errors are JSON on stderr:
  `{"error":{code,message,hint,type,retryable,request_id}}`.
- Exit codes: `2` → fix the arguments (or `confirmation_required`: ask the user);
  `3` → ask the user to run `zebracat login` (code `signed_out`: the sign-in ended; it offers their account or an API key) or set a valid API key; `1` with `type: insufficient_funds` → show
  the `hint` verbatim (it says where to top up); `1` with `retryable: true` → wait and
  retry; `4` → the job is still running, poll later with `zebracat video status`.
- Tell the user the quote before any paid step (`video generate`, `swap`); `video clone`
  has no quote, so confirm it with the user first. Plans and plan edits are free.
- There is no `zebracat studio` command any more (the Studio API was removed); for a
  script without a video use `zebracat script "<idea>"`.
- Log finished videos to `zebracat-video-log.jsonl` (one JSON line: task_id, phase, video_url, topic).
