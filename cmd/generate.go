package cmd

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/zebracatai/zebracat-cli/internal/client"
	"github.com/zebracatai/zebracat-cli/internal/clierr"
	"github.com/zebracatai/zebracat-cli/internal/ui"
	"github.com/zebracatai/zebracat-cli/internal/videos"
)

var (
	sgDuration    int
	sgMood        string
	sgPromptStyle string
	sgLanguage    string

	imgStyle  int
	imgWidth  int
	imgHeight int
	imgCount  int

	imgModel   string
	imgAspect  string
	imgRefs    []string
	imgDryRun  bool
	imgNoWait  bool
	imgTimeout time.Duration
	imgIdemKey string

	legacyYes bool
)

var scriptCmd = &cobra.Command{
	Use:   "script <idea>",
	Short: "Write a voice-over script from an idea (old call; spends API balance)",
	Long: `Write a ready-to-use voice-over script from a one-line idea, no video. This is
an old call kept working; for a video, zebracat create writes the script as
part of its plan.

It spends API balance: on a terminal you are asked first; scripts and agents
pass --yes.`,
	Example: `  zebracat script "benefits of morning walks" --duration 30 --yes`,
	Args:    cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if ok, err := legacySpend("script"); !ok {
			return err
		}
		c, err := newClient()
		if err != nil {
			return err
		}
		body := map[string]any{"idea": strings.Join(args, " ")}
		if sgDuration != 0 {
			body["duration"] = sgDuration
		}
		if sgMood != "" {
			body["mood"] = sgMood
		}
		if sgPromptStyle != "" {
			body["prompt_style"] = sgPromptStyle
		}
		if sgLanguage != "" {
			body["language"] = sgLanguage
		}
		ctx, cancel := ctxTimeout(90 * time.Second)
		defer cancel()
		var out map[string]any
		if _, err := c.Do(ctx, "POST", "/api/v1/public/script_generator", body, &out); err != nil {
			return err
		}
		return emit(out, func() {
			ui.Heading("Script")
			if s, ok := out["script"].(string); ok {
				fmt.Println(s)
			}
		})
	},
}

// imagePath is the current image route; legacyImagePath the old one, still
// served for an older server and for the old flags (--style, --width,
// --height, --n).
const (
	imagePath       = videos.Base + "/images/generate"
	legacyImagePath = videos.Base + "/generate_image"
	mediaBase       = videos.Base + "/media"
)

// mediaJobDone are the statuses a media job stops at (GET /media/{media_id}).
var mediaJobDone = map[string]bool{"done": true, "failed": true}

var imageCmd = &cobra.Command{
	Use:   "image <prompt>",
	Short: "Make an AI image from a prompt (spends API balance; --dry-run for the price)",
	Long: `Draw one image from a prompt and save it to your library. The CLI waits for
the image and prints its URL; --no-wait answers the media_id at once (read it
later with ` + "`zebracat media get <media_id> --wait`" + `). The same command
is ` + "`zebracat media image`" + `.

  zebracat image "a neon city skyline at dusk" --aspect 16:9 --yes
  zebracat image "the same cat, in snow" --ref https://…/cat.png --dry-run

It spends API balance: on a terminal you are asked first; scripts and agents
pass --yes. The old flags (--style, --width, --height, --n) still work and use
the old image call.`,
	Example: `  zebracat image "a neon city skyline at dusk" --yes`,
	Args:    cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if imgStyle != 0 || imgWidth != 0 || imgHeight != 0 || imgCount != 0 {
			return legacyImage(args)
		}
		if !imgDryRun {
			if ok, err := legacySpend("image"); !ok {
				return err
			}
		}
		c, err := newClient()
		if err != nil {
			return err
		}
		if !c.HasPath(cmd.Context(), "/images/generate") {
			if imgDryRun || imgModel != "" || imgAspect != "" || len(imgRefs) > 0 {
				return clierr.Usage("%s has no /images/generate: --dry-run, --model, --aspect and --ref need it", c.BaseURL)
			}
			return legacyImageCall(c, args)
		}
		body := map[string]any{"prompt": strings.Join(args, " ")}
		if imgModel != "" {
			body["model"] = imgModel
		}
		if imgAspect != "" {
			body["aspect_ratio"] = imgAspect
		}
		if len(imgRefs) > 0 {
			body["refs"] = imgRefs
		}
		if imgDryRun {
			body["dry_run"] = true
		}
		key := imgIdemKey
		if key == "" {
			key = newIdempotencyKey()
		}
		var out map[string]any
		if err := postIdempotent(c, imagePath, body, key, !imgNoWait, imgTimeout, &out); err != nil {
			return err
		}
		if out == nil {
			out = map[string]any{}
		}
		out["idempotency_key"] = key
		if dry, _ := out["dry_run"].(bool); dry {
			return emit(out, func() { printDryRunHuman(out) })
		}
		if id, _ := out["media_id"].(string); id != "" && !imgNoWait {
			final, err := waitJob(c, mediaBase+"/"+url.PathEscape(id), imgTimeout, mediaJobDone)
			if err != nil {
				return err
			}
			final["idempotency_key"] = key
			out = final
		}
		return emit(out, func() { printMediaHuman(out) })
	},
}

// printMediaHuman prints a media job: its file when done, its error when failed.
func printMediaHuman(out map[string]any) {
	res, _ := out["result"].(map[string]any)
	kind := fmt.Sprint(out["kind"])
	if out["kind"] == nil {
		kind = "media"
	}
	switch fmt.Sprint(out["status"]) {
	case "done":
		if u, _ := res["url"].(string); u != "" {
			ui.Success("%s ready: %s", kind, u)
		} else {
			ui.Success("%s ready.", kind)
		}
	case "failed":
		ui.Info("The %s job failed: %v. Nothing was charged.", kind, out["error"])
	default:
		ui.Info("%s %v is %v. Follow it: zebracat media get %v --wait", kind, out["media_id"], out["status"], out["media_id"])
	}
}

// legacyImage is the old call, for the old flags.
func legacyImage(args []string) error {
	if imgDryRun || imgModel != "" || imgAspect != "" || len(imgRefs) > 0 {
		return clierr.Usage("--style, --width, --height and --n use the old image call: drop them to use --dry-run, --model, --aspect or --ref")
	}
	if ok, err := legacySpend("image"); !ok {
		return err
	}
	c, err := newClient()
	if err != nil {
		return err
	}
	return legacyImageCall(c, args)
}

func legacyImageCall(c *client.Client, args []string) error {
	{
		body := map[string]any{"prompt": strings.Join(args, " ")}
		if imgStyle != 0 {
			body["style_id"] = imgStyle
		}
		if imgWidth != 0 {
			body["width"] = imgWidth
		}
		if imgHeight != 0 {
			body["height"] = imgHeight
		}
		if imgCount != 0 {
			body["images"] = imgCount
		}
		key := imgIdemKey
		if key == "" {
			key = newIdempotencyKey()
		}
		var out any
		if err := postIdempotent(c, legacyImagePath, body, key, false, 3*time.Minute, &out); err != nil {
			return err
		}
		return emit(out, nil)
	}
}

// legacySpend is D2 for script and image: --yes, or a y on a terminal.
func legacySpend(action string) (bool, error) {
	ok, err := confirmSpend(legacyYes, action, func() (string, error) {
		return "This spends API balance (see zebracat account pricing). Go ahead?", nil
	})
	if err == nil && !ok {
		_ = emit(map[string]any{"done": false}, func() { ui.Info("Nothing was made or charged.") })
	}
	return ok, err
}

func init() {
	sf := scriptCmd.Flags()
	sf.IntVar(&sgDuration, "duration", 0, "Target length in seconds: 15|30|60|120|180")
	sf.StringVar(&sgMood, "mood", "", "Mood (e.g. energetic, inspiring)")
	sf.StringVar(&sgPromptStyle, "prompt-style", "", "Narration style (see `zebracat video prompt-styles`)")
	sf.BoolVar(&legacyYes, "yes", false, "Don't ask; required when not on a terminal")
	sf.StringVar(&sgLanguage, "language", "", "Language")

	addImageFlags(imageCmd)

	rootCmd.AddCommand(scriptCmd, imageCmd)
}

// addImageFlags gives `image` and `media image` the same flags (one command
// under two names); the old call's flags are hidden under media.
func addImageFlags(c *cobra.Command) {
	gf := c.Flags()
	gf.StringVar(&imgModel, "model", "", "Image model key from GET /media/models; your plan's model when omitted")
	gf.StringVar(&imgAspect, "aspect", "", "Aspect ratio: 9:16|1:1|16:9 (default 9:16)")
	gf.StringArrayVar(&imgRefs, "ref", nil, "URL of an image in your library to draw from (repeatable, up to 4)")
	gf.BoolVar(&imgDryRun, "dry-run", false, "Show the price only: nothing is made or charged")
	gf.BoolVar(&imgNoWait, "no-wait", false, "Answer the media_id at once instead of waiting for the image")
	gf.DurationVar(&imgTimeout, "timeout", 5*time.Minute, "Max time to wait for the image")
	gf.StringVar(&imgIdemKey, "idempotency-key", "", "Reuse a key to retry without paying twice (default: a new key)")
	gf.IntVar(&imgStyle, "style", 0, "Old call: visual style ID (see `zebracat style list`)")
	gf.IntVar(&imgWidth, "width", 0, "Old call: width in px")
	gf.IntVar(&imgHeight, "height", 0, "Old call: height in px")
	gf.IntVar(&imgCount, "n", 0, "Old call: number of images")
	gf.BoolVar(&legacyYes, "yes", false, "Don't ask; required when not on a terminal")
	if c != imageCmd {
		for _, n := range []string{"style", "width", "height", "n"} {
			_ = gf.MarkHidden(n)
		}
	}
}
