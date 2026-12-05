package cmd

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/zebracatai/zebracat-cli/internal/clierr"
	"github.com/zebracatai/zebracat-cli/internal/ui"
)

// Workflows: videos made on a schedule (the dashboard's Workflows). Commands
// that can start a video now (run, approve make, auto-approve on, approving a
// draft) spend credits like a Generate: they ask on a terminal and need --yes
// off one.

const workflowsBase = pub + "/workflows"

var (
	wfName     string
	wfSettings string
	wfPaused   bool
	wfYes      bool
	wfPage     int
	wfKind     string
	wfText     string
	wfDrafts   []string
	wfPerWeek  int
	wfDays     []string
	wfTime     string
	wfTimezone string
	wfDelivery string
	wfVideo    string
)

// workflowPath is a workflow's route (and a sub-route); the id is a number.
func workflowPath(id string, sub ...string) (string, error) {
	if _, err := strconv.Atoi(id); err != nil {
		return "", clierr.Usage("workflow_id must be a number (id from `zebracat workflow list`), got %q", id)
	}
	p := workflowsBase + "/" + id
	for _, s := range sub {
		p += "/" + url.PathEscape(s)
	}
	return p, nil
}

// workflowSpend is the --yes rule for a command that starts a video now.
func workflowSpend(action, question string) (bool, error) {
	ok, err := confirmSpend(wfYes, action, func() (string, error) { return question, nil })
	if err == nil && !ok {
		_ = emit(map[string]any{"done": false}, func() { ui.Info("Nothing was started or charged.") })
	}
	return ok, err
}

// oneOf checks a word argument against its allowed values.
func oneOf(name, v string, allowed ...string) error {
	for _, a := range allowed {
		if v == a {
			return nil
		}
	}
	return clierr.Usage("%s must be %s, got %q", name, strings.Join(allowed, " or "), v)
}

var workflowCmd = &cobra.Command{
	Use:   "workflow",
	Short: "Workflows: videos made on a schedule, from ideas, your inputs, trends or a feed",
	Long: `A workflow makes a video on a schedule, like the dashboard's Workflows. Set one
up with ` + "`workflow create --settings <json>`" + ` or plan a week of drafts from one
ask with ` + "`workflow plan \"TikToks for my coffee shop, 3 a week\"`" + `.

Every video a workflow makes spends credits like a Generate, checked first.
Commands that start one now (run, approve make, auto-approve on, approving a
draft) ask on a terminal; scripts pass --yes.`,
}

var workflowListCmd = &cobra.Command{
	Use:     "list",
	Short:   "List your workflows",
	Example: `  zebracat workflow list`,
	Args:    cobra.NoArgs,
	RunE:    func(cmd *cobra.Command, args []string) error { return getAndEmit(workflowsBase) },
}

var workflowCreateCmd = &cobra.Command{
	Use:   "create --settings <json|@file>",
	Short: "Create a workflow (its source, schedule and delivery as JSON)",
	Example: `  zebracat workflow create --name "Our Instagram" --settings '{"source":"ideas","niches":["AI video tips"],
    "schedule":{"kind":"daily","time":"10:00","timezone":"Europe/Berlin"},"delivery":{"mode":"approve"}}'
  zebracat workflow create --settings @workflow.json --paused`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if wfSettings == "" {
			return clierr.Usage("pass --settings: the workflow's settings as JSON, or @file")
		}
		settings, err := jsonArg("--settings", wfSettings)
		if err != nil {
			return err
		}
		body := map[string]any{"settings": settings}
		if wfName != "" {
			body["name"] = wfName
		}
		if wfPaused {
			body["active"] = false
		}
		return postAndEmit(workflowsBase, body)
	},
}

var workflowGetCmd = &cobra.Command{
	Use:     "get <workflow_id>",
	Short:   "Show one workflow: its settings, state and next video",
	Example: `  zebracat workflow get 12`,
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		p, err := workflowPath(args[0])
		if err != nil {
			return err
		}
		return getAndEmit(p)
	},
}

var workflowUpdateCmd = &cobra.Command{
	Use:   "update <workflow_id>",
	Short: "Rename a workflow or change its settings",
	Example: `  zebracat workflow update 12 --name "Weekday tips"
  zebracat workflow update 12 --settings '{"schedule":{"kind":"weekly","days":["MON","THU"]}}'`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		p, err := workflowPath(args[0])
		if err != nil {
			return err
		}
		body := map[string]any{}
		if cmd.Flags().Changed("name") {
			body["name"] = wfName
		}
		if wfSettings != "" {
			if body["settings"], err = jsonArg("--settings", wfSettings); err != nil {
				return err
			}
		}
		if len(body) == 0 {
			return clierr.Usage("nothing to change: pass --name or --settings")
		}
		out, err := sendJSON("PATCH", p, body)
		if err != nil {
			return err
		}
		return emit(out, nil)
	},
}

var workflowDeleteCmd = &cobra.Command{
	Use:     "delete <workflow_id>",
	Short:   "Delete a workflow for good (asks; --yes off a terminal)",
	Example: `  zebracat workflow delete 12 --yes`,
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		p, err := workflowPath(args[0])
		if err != nil {
			return err
		}
		ok, err := confirmDelete(wfYes, fmt.Sprintf("Delete workflow %s for good?", args[0]))
		if err != nil {
			return err
		}
		if !ok {
			return emit(map[string]any{"deleted": false}, func() { ui.Info("Nothing was deleted.") })
		}
		return deleteAndEmit(p, args[0])
	},
}

// workflowPost is a POST to a workflow's sub-route with a body (nil = none).
func workflowPost(id string, body any, sub ...string) error {
	p, err := workflowPath(id, sub...)
	if err != nil {
		return err
	}
	return postAndEmit(p, body)
}

var workflowPauseCmd = &cobra.Command{
	Use:     "pause <workflow_id>",
	Short:   "Pause a workflow",
	Example: `  zebracat workflow pause 12`,
	Args:    cobra.ExactArgs(1),
	RunE:    func(cmd *cobra.Command, args []string) error { return workflowPost(args[0], nil, "pause") },
}

var workflowResumeCmd = &cobra.Command{
	Use:     "resume <workflow_id>",
	Short:   "Resume a workflow (the next run is the next slot from now)",
	Example: `  zebracat workflow resume 12`,
	Args:    cobra.ExactArgs(1),
	RunE:    func(cmd *cobra.Command, args []string) error { return workflowPost(args[0], nil, "resume") },
}

var workflowRunCmd = &cobra.Command{
	Use:     "run <workflow_id>",
	Short:   "Run a workflow now: makes a real video and spends credits (needs --yes)",
	Example: `  zebracat workflow run 12 --yes`,
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if _, err := workflowPath(args[0]); err != nil {
			return err
		}
		if ok, err := workflowSpend("workflow run", fmt.Sprintf("Run workflow %s now? It makes a video and spends credits like a Generate.", args[0])); !ok {
			return err
		}
		return workflowPost(args[0], nil, "run")
	},
}

var workflowRunsCmd = &cobra.Command{
	Use:     "runs <workflow_id>",
	Short:   "List a workflow's runs",
	Example: `  zebracat workflow runs 12 --page 2`,
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		p, err := workflowPath(args[0], "runs")
		if err != nil {
			return err
		}
		q := url.Values{}
		if wfPage > 1 {
			q.Set("page", strconv.Itoa(wfPage))
		}
		return getAndEmit(withQuery(p, q))
	},
}

var workflowInputCmd = &cobra.Command{
	Use:   "input <workflow_id> <text>",
	Short: "Give an input workflow its next link, idea or script",
	Example: `  zebracat workflow input 12 "5 mistakes new baristas make"
  zebracat workflow input 12 https://blog.example.com/post --kind url`,
	Args: cobra.MinimumNArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		body := map[string]any{"text": strings.Join(args[1:], " ")}
		if wfKind != "" {
			body["kind"] = wfKind
		}
		return workflowPost(args[0], body, "input")
	},
}

var workflowNextCmd = &cobra.Command{
	Use:   "next <workflow_id> another|edit",
	Short: "Swap the next video for another idea, or edit it in your words",
	Example: `  zebracat workflow next 12 another
  zebracat workflow next 12 edit --text "make it about cold brew"`,
	Args: cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := oneOf("the action", args[1], "another", "edit"); err != nil {
			return err
		}
		body := map[string]any{"action": args[1]}
		if wfText != "" {
			body["text"] = wfText
		}
		return workflowPost(args[0], body, "next")
	},
}

var workflowApproveCmd = &cobra.Command{
	Use:   "approve <workflow_id> make|skip",
	Short: "Make or skip the plan waiting for you (make spends credits: needs --yes)",
	Example: `  zebracat workflow approve 12 make --yes
  zebracat workflow approve 12 skip`,
	Args: cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := oneOf("the decision", args[1], "make", "skip"); err != nil {
			return err
		}
		if _, err := workflowPath(args[0]); err != nil {
			return err
		}
		if args[1] == "make" {
			if ok, err := workflowSpend("workflow approve make", "Make the waiting plan now? It spends credits like a Generate."); !ok {
				return err
			}
		}
		return workflowPost(args[0], map[string]any{"decision": args[1]}, "approval")
	},
}

var workflowAutoApproveCmd = &cobra.Command{
	Use:   "auto-approve <workflow_id> on|off",
	Short: "Make drafts at their time without asking (on can start a due draft now: needs --yes)",
	Example: `  zebracat workflow auto-approve 12 on --yes
  zebracat workflow auto-approve 12 off`,
	Args: cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := oneOf("the switch", args[1], "on", "off"); err != nil {
			return err
		}
		if _, err := workflowPath(args[0]); err != nil {
			return err
		}
		if args[1] == "on" {
			if ok, err := workflowSpend("workflow auto-approve on", "Auto-approve this workflow's drafts? A draft whose time came starts now and spends credits."); !ok {
				return err
			}
		}
		return workflowPost(args[0], map[string]any{"on": args[1] == "on"}, "auto-approve")
	},
}

var workflowDraftsCmd = &cobra.Command{
	Use:     "drafts <workflow_id>",
	Short:   "A workflow's upcoming videos (drafts)",
	Example: `  zebracat workflow drafts 12`,
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		p, err := workflowPath(args[0], "drafts")
		if err != nil {
			return err
		}
		return getAndEmit(p)
	},
}

var workflowDraftCmd = &cobra.Command{
	Use:   "draft <workflow_id> <draft_id> <action>",
	Short: "Approve, skip, regenerate or edit one draft (approve can start it now: needs --yes)",
	Long: `Act on one upcoming draft. Actions: approve, unapprove, skip, another (a new
idea), change, undo, edit (--text: your own words), restore, characters, keep,
assets, reason. Approving spends nothing now: the video is made at its time,
or at once when its time already came, so approve asks on a terminal and needs
--yes off one.`,
	Example: `  zebracat workflow draft 12 d-3 approve --yes
  zebracat workflow draft 12 d-3 edit --text "open on the latte art"`,
	Args: cobra.ExactArgs(3),
	RunE: func(cmd *cobra.Command, args []string) error {
		if _, err := workflowPath(args[0]); err != nil {
			return err
		}
		if args[2] == "approve" {
			if ok, err := workflowSpend("workflow draft approve", "Approve this draft? It is made at its time (now, if its time came) and spends credits."); !ok {
				return err
			}
		}
		body := map[string]any{"action": args[2]}
		if wfText != "" {
			body["text"] = wfText
		}
		return workflowPost(args[0], body, "drafts", args[1])
	},
}

var workflowUpcomingCmd = &cobra.Command{
	Use:     "upcoming",
	Short:   "Upcoming videos across all your workflows",
	Example: `  zebracat workflow upcoming`,
	Args:    cobra.NoArgs,
	RunE:    func(cmd *cobra.Command, args []string) error { return getAndEmit(workflowsBase + "/drafts") },
}

var workflowApproveAllCmd = &cobra.Command{
	Use:   "approve-all --draft <workflow_id>:<draft_id>…",
	Short: "Approve many drafts at once (a due one starts now: needs --yes)",
	Example: `  zebracat workflow approve-all --draft 12:d-3 --draft 12:d-4 --yes
  # the ids: zebracat workflow upcoming`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if len(wfDrafts) == 0 {
			return clierr.Usage("pass --draft <workflow_id>:<draft_id> for each draft (from `zebracat workflow upcoming`)")
		}
		items := []map[string]any{}
		for _, d := range wfDrafts {
			wid, did, found := strings.Cut(d, ":")
			n, err := strconv.Atoi(wid)
			if !found || err != nil || did == "" {
				return clierr.Usage("--draft must be <workflow_id>:<draft_id>, got %q", d)
			}
			items = append(items, map[string]any{"workflow_id": n, "draft_id": did})
		}
		if ok, err := workflowSpend("workflow approve-all", fmt.Sprintf("Approve %d drafts? Each is made at its time (now, if its time came) and spends credits.", len(items))); !ok {
			return err
		}
		return postAndEmit(workflowsBase+"/drafts", map[string]any{"items": items})
	},
}

var workflowPlanCmd = &cobra.Command{
	Use:   "plan <ask>",
	Short: "Plan my videos: a week of drafts from one ask (writing the plan is free)",
	Long: `Creates a planned workflow: every week it reads fresh research (trends in your
niche, your recent posts) and writes that week's drafts, one per slot. The
first week is written now, in the background. Writing the plan is free; each
video spends credits when it is made (approved, or auto-approved).`,
	Example: `  zebracat workflow plan "TikToks for my coffee shop, 3 a week" --day MON --day WED --day FRI --time 09:30 --timezone Europe/Berlin`,
	Args:    cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		body := map[string]any{"ask": strings.Join(args, " ")}
		if wfPerWeek > 0 {
			body["per_week"] = wfPerWeek
		}
		if len(wfDays) > 0 {
			days := make([]string, len(wfDays))
			for i, d := range wfDays {
				days[i] = strings.ToUpper(d)
			}
			body["days"] = days
		}
		for k, v := range map[string]string{"time": wfTime, "timezone": wfTimezone, "name": wfName} {
			if v != "" {
				body[k] = v
			}
		}
		for k, raw := range map[string]string{"delivery": wfDelivery, "video": wfVideo} {
			if raw == "" {
				continue
			}
			v, err := jsonArg("--"+k, raw)
			if err != nil {
				return err
			}
			body[k] = v
		}
		return postAndEmit(workflowsBase+"/plan", body)
	},
}

func init() {
	cf := workflowCreateCmd.Flags()
	cf.StringVar(&wfName, "name", "", "Shown in your workflow list")
	cf.StringVar(&wfSettings, "settings", "", "The settings as JSON, @file, or - for stdin (required): source, niches, schedule, delivery, video")
	cf.BoolVar(&wfPaused, "paused", false, "Create it paused")
	uf := workflowUpdateCmd.Flags()
	uf.StringVar(&wfName, "name", "", "A new name")
	uf.StringVar(&wfSettings, "settings", "", "Settings to change, as JSON, @file, or - for stdin")
	for _, c := range []*cobra.Command{workflowDeleteCmd, workflowRunCmd, workflowApproveCmd, workflowAutoApproveCmd, workflowDraftCmd, workflowApproveAllCmd} {
		c.Flags().BoolVar(&wfYes, "yes", false, "Don't ask; required when not on a terminal")
	}
	workflowRunsCmd.Flags().IntVar(&wfPage, "page", 1, "Page")
	workflowInputCmd.Flags().StringVar(&wfKind, "kind", "", "What the text is: idea|script|voiceover_script|script_with_scenes|url (default: read from it)")
	workflowNextCmd.Flags().StringVar(&wfText, "text", "", "edit: your own words for the next video")
	workflowDraftCmd.Flags().StringVar(&wfText, "text", "", "edit: your own words for this draft")
	workflowApproveAllCmd.Flags().StringArrayVar(&wfDrafts, "draft", nil, "A draft as <workflow_id>:<draft_id> (repeatable)")
	pf := workflowPlanCmd.Flags()
	pf.IntVar(&wfPerWeek, "per-week", 0, "Videos a week (default: read from the ask, else 3)")
	pf.StringArrayVar(&wfDays, "day", nil, "A day videos go out: MON|TUE|WED|THU|FRI|SAT|SUN (repeatable)")
	pf.StringVar(&wfTime, "time", "", "HH:MM on --timezone (default 10:00)")
	pf.StringVar(&wfTimezone, "timezone", "", "An IANA timezone, e.g. Europe/Berlin (default UTC)")
	pf.StringVar(&wfName, "name", "", "The workflow's name (default: the plan names itself)")
	pf.StringVar(&wfDelivery, "delivery", "", "Delivery as JSON or @file, e.g. {\"mode\":\"approve\"}")
	pf.StringVar(&wfVideo, "video", "", "Video settings as JSON or @file")
	workflowCmd.AddCommand(workflowListCmd, workflowCreateCmd, workflowGetCmd, workflowUpdateCmd, workflowDeleteCmd,
		workflowPauseCmd, workflowResumeCmd, workflowRunCmd, workflowRunsCmd, workflowInputCmd, workflowNextCmd,
		workflowApproveCmd, workflowAutoApproveCmd, workflowDraftsCmd, workflowDraftCmd, workflowUpcomingCmd,
		workflowApproveAllCmd, workflowPlanCmd)
	rootCmd.AddCommand(workflowCmd)
}
