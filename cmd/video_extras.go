package cmd

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/zebracatai/zebracat-cli/internal/clierr"
	"github.com/zebracatai/zebracat-cli/internal/ui"
)

// Video extras: rename, delete, edit a made video, its virality score, and ad
// variants from a product link.

var (
	veOps     string
	veBaseRev string
	veNoRndr  bool
	veDryRun  bool
	veYes     bool
	veIdemKey string
	vdYes     bool
	flVariant int
	flNoPlans bool
	flBrand   int
)

// confirmDelete is the rule for commands that remove something for good: --yes,
// or a "y" on a terminal; off a terminal without --yes it refuses (exit 2).
func confirmDelete(yes bool, question string) (bool, error) {
	if yes {
		return true, nil
	}
	if !interactive() {
		e := clierr.Usage("this deletes for good: pass --yes to confirm")
		e.Code = "confirmation_required"
		e.Hint = "Add --yes to go ahead."
		return false, e
	}
	return confirm(question), nil
}

// projectID checks a project id argument (the API takes a number).
func projectID(s string) (string, error) {
	if _, err := strconv.Atoi(s); err != nil {
		return "", clierr.Usage("project_id must be a number (project_id from `zebracat video list`), got %q", s)
	}
	return s, nil
}

var videoViralityCmd = &cobra.Command{
	Use:     "virality <task_id>",
	Short:   "Read one of your videos' virality score",
	Example: `  zebracat video virality <task_id>`,
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return getAndEmit(pub + "/videos/" + esc(args[0]) + "/virality")
	},
}

var videoRenameCmd = &cobra.Command{
	Use:     "rename <project_id> <name>",
	Short:   "Rename a video's project",
	Example: `  zebracat video rename 4821 "Spring launch, take 2"`,
	Args:    cobra.MinimumNArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		id, err := projectID(args[0])
		if err != nil {
			return err
		}
		name := strings.TrimSpace(strings.Join(args[1:], " "))
		if name == "" {
			return clierr.Usage("the new name is empty")
		}
		out, err := sendJSON("PUT", pub+"/projects/"+id, map[string]any{"name": name})
		if err != nil {
			return err
		}
		return emit(out, func() { ui.Success("Renamed %s to %q", id, name) })
	},
}

var videoDeleteCmd = &cobra.Command{
	Use:     "delete <project_id>",
	Short:   "Delete a video's project for good (asks; --yes off a terminal)",
	Example: `  zebracat video delete 4821 --yes`,
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		id, err := projectID(args[0])
		if err != nil {
			return err
		}
		ok, err := confirmDelete(vdYes, fmt.Sprintf("Delete project %s and its video for good?", id))
		if err != nil {
			return err
		}
		if !ok {
			return emit(map[string]any{"deleted": false}, func() { ui.Info("Nothing was deleted.") })
		}
		return deleteAndEmit(pub+"/projects/"+id, id)
	},
}

var videoEditsCmd = &cobra.Command{
	Use:     "edits <task_id>",
	Short:   "Read a made video for editing: its lines, scenes and rev",
	Example: `  zebracat video edits <task_id>`,
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return getAndEmit(pub + "/videos/" + esc(args[0]) + "/edits")
	},
}

var videoEditCmd = &cobra.Command{
	Use:   "edit <task_id> --ops <json|@file>",
	Short: "Edit a made video (captions, a line, re-animate a scene) and render it",
	Long: `Change a finished video with the editor's own edits, then render the new
version (rendering is free). --ops is a JSON list, or @file:

  [{"op": "captions", "on": false}, {"op": "change_line", "line": 2, "text": "…"}]

Ops: captions {on}, change_line {line, text} (free), reanimate {scene,
instruction} (the editor's re-animate price), change_voice and replace_image
(answered with the editor link). Read the lines and scenes with
` + "`zebracat video edits <task_id>`" + `.

--dry-run answers what the batch costs and changes nothing. Without --base-rev
the CLI reads the current rev with a dry run first. An edit can spend credits:
on a terminal you are asked; scripts pass --yes.`,
	Example: `  zebracat video edit <task_id> --ops '[{"op":"captions","on":false}]' --dry-run
  zebracat video edit <task_id> --ops @edits.json --yes`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if strings.TrimSpace(veOps) == "" {
			return clierr.Usage("pass --ops: a JSON list of edits, or @file")
		}
		ops, err := jsonArg("--ops", veOps)
		if err != nil {
			return err
		}
		if _, ok := ops.([]any); !ok {
			return clierr.Usage("--ops must be a JSON list of edits")
		}
		path := pub + "/videos/" + esc(args[0]) + "/edits"
		body := map[string]any{"ops": ops}
		if veNoRndr {
			body["render"] = false
		}
		c, err := newClient()
		if err != nil {
			return err
		}
		dryRun := func() (map[string]any, error) {
			ctx, cancel := ctxTimeout(2 * time.Minute)
			defer cancel()
			b := map[string]any{"dry_run": true}
			for k, v := range body {
				b[k] = v
			}
			var out map[string]any
			_, err := c.Do(ctx, "POST", path, b, &out)
			return out, err
		}
		if veDryRun {
			out, err := dryRun()
			if err != nil {
				return err
			}
			return emit(out, func() { printDryRunHuman(out) })
		}
		var preview map[string]any
		ok, err := confirmSpend(veYes, "an edit", func() (string, error) {
			out, err := dryRun()
			if err != nil {
				return "", err
			}
			preview = out
			return fmt.Sprintf("Apply these edits for %v credits?", out["credits"]), nil
		})
		if err != nil {
			return err
		}
		if !ok {
			return emit(map[string]any{"edited": false}, func() { ui.Info("Nothing was changed or charged.") })
		}
		rev := veBaseRev
		if rev == "" {
			if preview == nil {
				if preview, err = dryRun(); err != nil {
					return err
				}
			}
			rev = fmt.Sprint(preview["rev"])
			if preview["rev"] == nil {
				return clierr.API("the dry run answered no rev to edit from")
			}
		}
		body["base_rev"] = rev
		key := veIdemKey
		if key == "" {
			key = newIdempotencyKey()
		}
		var out map[string]any
		if err := postIdempotent(c, path, body, key, false, 2*time.Minute, &out); err != nil {
			return err
		}
		if out == nil {
			out = map[string]any{}
		}
		out["idempotency_key"] = key
		return emit(out, nil)
	},
}

var videoFromLinkCmd = &cobra.Command{
	Use:   "from-link <url>",
	Short: "Ad variants from a product link: up to 5 plans with different hooks",
	Long: `Paste a product page; get up to 5 ad plans with different hooks to A/B test.
The page is read first (about a minute), then each variant's plan starts as a
normal video that stops at the plan, so you can read, edit and Generate each
one with the video commands. Planning is free; each Generate costs its normal
credits. Follow the job with ` + "`zebracat video from-link status <job_id>`" + `.`,
	Example: `  zebracat video from-link https://brand.com/products/lavender-candle --variants 3`,
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if !isWebURL(args[0]) {
			return clierr.Usage("from-link needs a product page's http(s) URL, got %q", args[0])
		}
		body := map[string]any{"url": args[0]}
		if cmd.Flags().Changed("variants") {
			body["variants"] = flVariant
		}
		if flNoPlans {
			body["start_plans"] = false
		}
		if flBrand != 0 {
			body["brand_id"] = flBrand
		}
		return postAndEmit(pub+"/videos/from-link", body)
	},
}

var videoFromLinkStatusCmd = &cobra.Command{
	Use:     "status <job_id>",
	Short:   "Read an ad-variants job: its briefs and the variants' task ids",
	Example: `  zebracat video from-link status <job_id>`,
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return getAndEmit(pub + "/videos/from-link/" + esc(args[0]))
	},
}

func init() {
	ef := videoEditCmd.Flags()
	ef.StringVar(&veOps, "ops", "", "The edits as a JSON list, @file, or - for stdin (required)")
	ef.StringVar(&veBaseRev, "base-rev", "", "The rev you read (default: the current rev, read with a dry run)")
	ef.BoolVar(&veNoRndr, "no-render", false, "Don't render the new version now")
	ef.BoolVar(&veDryRun, "dry-run", false, "Show what the edits cost and do: nothing is changed or charged")
	ef.BoolVar(&veYes, "yes", false, "Don't ask; required when not on a terminal")
	ef.StringVar(&veIdemKey, "idempotency-key", "", "Reuse a key to retry without paying twice (default: a new key)")
	videoDeleteCmd.Flags().BoolVar(&vdYes, "yes", false, "Don't ask; required when not on a terminal")
	lf := videoFromLinkCmd.Flags()
	lf.IntVar(&flVariant, "variants", 5, "How many ad variants, 1-5 (a free plan makes one)")
	lf.BoolVar(&flNoPlans, "no-plans", false, "Answer the briefs only; start no plans")
	lf.IntVar(&flBrand, "brand", 0, "A brand kit id (from `zebracat brand list`)")
	videoFromLinkCmd.AddCommand(videoFromLinkStatusCmd)
	videoCmd.AddCommand(videoViralityCmd, videoRenameCmd, videoDeleteCmd, videoEditsCmd, videoEditCmd, videoFromLinkCmd)
}
