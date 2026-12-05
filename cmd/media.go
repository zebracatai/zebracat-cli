package cmd

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/zebracatai/zebracat-cli/internal/client"
	"github.com/zebracatai/zebracat-cli/internal/clierr"
	"github.com/zebracatai/zebracat-cli/internal/ui"
)

// Media tools: one call each, the API's category of the same name. Every job
// answers a media_id that GET /media/{media_id} follows (`media get`).

// jobField is one flag of a job command and the body key it fills. Only flags
// the user set are sent, so the server's defaults apply.
type jobField struct {
	flag, key, usage string
	kind             string // str | int | float | bool | list | json | file (URL, or a local file uploaded first)
	use              string // file: what the upload is for (attach.Uses; "" = by its type)
}

// jobSpec is a paid media job: POST path with a JSON body → a media job.
type jobSpec struct {
	use, short, long, example string
	path                      string
	ids                       []string   // the first arguments fill these {names} of path, in order
	argKey                    string     // the positional words, joined, fill this key ("" = no arguments)
	fields                    []jobField // its own flags
	oneOf                     []string   // at least one of these flags is required
	what                      string     // "a clip", for the confirmation
	noWait                    bool       // the job waits by default (--no-wait)
}

// sourceFields are the three ways to name the video or file a tool works on.
func sourceFields(what string) []jobField {
	return []jobField{
		{flag: "task-id", key: "task_id", kind: "str", usage: "One of your Zebracat videos (its task_id)"},
		{flag: "upload-id", key: "upload_id", kind: "int", usage: what + " in your library (id from zebracat upload list)"},
		{flag: "url", key: "url", kind: "file", usage: "The url of " + strings.ToLower(what[:1]) + what[1:] + " in your library or of a Zebracat video, or a local file (uploaded first)"},
	}
}

var sourceFlags = []string{"task-id", "upload-id", "url"}

// speechFields are the words a face says: a script in a voice, or an audio.
var speechFields = []jobField{
	{flag: "script", key: "script", kind: "str", usage: "What the person says, voiced in --voice (up to about 2 minutes)"},
	{flag: "voice", key: "voice_id", kind: "str", usage: "The voice for --script (voice_id from zebracat voice list or voice clones)"},
	{flag: "language", key: "language", kind: "str", usage: "The script's language name (english when omitted)"},
	{flag: "audio-url", key: "audio_url", kind: "file", usage: "An audio to use as it is: its library url, or a local file (uploaded first)"},
	{flag: "audio-upload-id", key: "audio_upload_id", kind: "int", usage: "An audio in your library (id from zebracat upload list)"},
	{flag: "one-speaker", key: "one_speaker", kind: "bool", usage: "With an audio: only one person speaks in it"},
	{flag: "consent", key: "consent", kind: "bool", usage: "This is me, or I have the permission of the person shown (required for a real face)"},
}

// newJobCmd builds a paid job command: its own flags plus --dry-run, --yes,
// --wait (or --no-wait), --timeout and --idempotency-key.
func newJobCmd(s jobSpec) *cobra.Command {
	c := &cobra.Command{Use: s.use, Short: s.short, Long: s.long, Example: s.example}
	switch {
	case s.argKey != "":
		c.Args = cobra.MinimumNArgs(len(s.ids) + 1)
	case len(s.ids) > 0:
		c.Args = cobra.ExactArgs(len(s.ids))
	default:
		c.Args = cobra.NoArgs
	}
	f := c.Flags()
	for _, fl := range s.fields {
		switch fl.kind {
		case "int":
			f.Int(fl.flag, 0, fl.usage)
		case "float":
			f.Float64(fl.flag, 0, fl.usage)
		case "bool":
			f.Bool(fl.flag, false, fl.usage)
		case "list":
			f.StringArray(fl.flag, nil, fl.usage+" (repeatable)")
		default:
			f.String(fl.flag, "", fl.usage)
		}
	}
	f.Bool("dry-run", false, "Show the price only: nothing is made or charged")
	f.Bool("yes", false, "Don't ask; required when not on a terminal")
	if s.noWait {
		f.Bool("no-wait", false, "Answer the media_id at once instead of waiting for the result")
	} else {
		f.Bool("wait", false, "Block until the job is finished (else follow it with zebracat media get <media_id> --wait)")
	}
	f.Duration("timeout", 30*time.Minute, "Max time to wait")
	f.String("idempotency-key", "", "Reuse a key to retry without paying twice (default: a new key)")
	c.RunE = func(cmd *cobra.Command, args []string) error { return runJob(cmd, s, args) }
	return c
}

func runJob(cmd *cobra.Command, s jobSpec, args []string) error {
	f := cmd.Flags()
	body := map[string]any{}
	path := s.path
	for i, name := range s.ids {
		path = strings.Replace(path, "{"+name+"}", esc(args[i]), 1)
	}
	args = args[len(s.ids):]
	if s.argKey != "" {
		v := strings.TrimSpace(strings.Join(args, " "))
		if v == "" {
			return clierr.Usage("%s needs its text", cmd.CommandPath())
		}
		body[s.argKey] = v
	}
	if len(s.oneOf) > 0 {
		set := false
		for _, n := range s.oneOf {
			set = set || f.Changed(n)
		}
		if !set {
			return clierr.Usage("pass one of --%s", strings.Join(s.oneOf, ", --"))
		}
	}
	files := map[string]jobField{}
	for _, fl := range s.fields {
		if !f.Changed(fl.flag) {
			continue
		}
		v, err := flagValue(cmd, fl)
		if err != nil {
			return err
		}
		if fl.kind == "file" {
			if err := checkMedia("--"+fl.flag, v.(string)); err != nil {
				return err
			}
			files[fl.key] = fl
		}
		body[fl.key] = v
	}
	dry, _ := f.GetBool("dry-run")
	yes, _ := f.GetBool("yes")
	if !dry {
		ok, err := confirmSpend(yes, cmd.CommandPath(), func() (string, error) {
			return fmt.Sprintf("Make %s? It spends credits or API balance (--dry-run shows the price).", s.what), nil
		})
		if err != nil {
			return err
		}
		if !ok {
			return emit(map[string]any{"done": false}, func() { ui.Info("Nothing was made or charged.") })
		}
	}
	c, err := newClient()
	if err != nil {
		return err
	}
	for key, fl := range files {
		u, err := mediaURL(c, "--"+fl.flag, body[key].(string), fl.use, "")
		if err != nil {
			return err
		}
		body[key] = u
	}
	if dry {
		body["dry_run"] = true
	}
	wait := false
	if s.noWait {
		nw, _ := f.GetBool("no-wait")
		wait = !nw
	} else {
		wait, _ = f.GetBool("wait")
	}
	timeout, _ := f.GetDuration("timeout")
	key, _ := f.GetString("idempotency-key")
	return postJob(c, path, body, key, wait, timeout)
}

// postJob POSTs a job with an Idempotency-Key and, under wait, follows its
// media_id to the end. A dry run prints the price.
func postJob(c *client.Client, path string, body map[string]any, key string, wait bool, timeout time.Duration) error {
	if key == "" {
		key = newIdempotencyKey()
	}
	var out map[string]any
	if err := postIdempotent(c, path, body, key, wait, timeout, &out); err != nil {
		return err
	}
	if out == nil {
		out = map[string]any{}
	}
	out["idempotency_key"] = key
	if dry, _ := out["dry_run"].(bool); dry {
		return emit(out, func() { printDryRunHuman(out) })
	}
	if id, _ := out["media_id"].(string); id != "" && wait && !mediaJobDone[fmt.Sprint(out["status"])] {
		final, err := waitJob(c, mediaJobPath(id), timeout, mediaJobDone)
		if err != nil {
			return err
		}
		final["idempotency_key"] = key
		out = final
	}
	return emit(out, func() { printMediaHuman(out) })
}

// flagValue reads one job flag as the JSON value its body key takes.
func flagValue(cmd *cobra.Command, fl jobField) (any, error) {
	f := cmd.Flags()
	switch fl.kind {
	case "int":
		return f.GetInt(fl.flag)
	case "float":
		return f.GetFloat64(fl.flag)
	case "bool":
		return f.GetBool(fl.flag)
	case "list":
		return f.GetStringArray(fl.flag)
	case "json":
		raw, _ := f.GetString(fl.flag)
		return jsonArg("--"+fl.flag, raw)
	default:
		return f.GetString(fl.flag)
	}
}

// jsonArg parses a flag's JSON value; @file reads it from a file, - from stdin.
func jsonArg(flag, raw string) (any, error) {
	if raw == "-" || strings.HasPrefix(raw, "@") {
		s, err := readTextArg(flag, strings.TrimPrefix(raw, "@"))
		if err != nil {
			return nil, err
		}
		raw = s
	}
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return nil, clierr.Usage("%s must be JSON (or @file): %v", flag, err)
	}
	return v, nil
}

func mediaJobPath(id string) string { return mediaBase + "/" + url.PathEscape(id) }

var mediaCmd = &cobra.Command{
	Use:   "media",
	Short: "Media tools: images, clips, reframe, upscale, captions, lip-sync, music and more",
	Long: `One-call tools that make or change one file. Each answers a media_id; pass
--wait to block until the result is ready, or follow it later with
` + "`zebracat media get <media_id> --wait`" + `.

The video or file a tool works on is --task-id (one of your Zebracat videos),
--upload-id (from ` + "`zebracat upload list`" + `) or --url (a library url, or a local
file that is uploaded first). Paid tools ask on a terminal; scripts and agents
pass --yes, and --dry-run shows the price without spending.`,
}

var mediaModelsCmd = &cobra.Command{
	Use:     "models",
	Short:   "The image and clip models, their prices and what each takes",
	Example: `  zebracat media models`,
	Args:    cobra.NoArgs,
	RunE:    func(cmd *cobra.Command, args []string) error { return getAndEmit(mediaBase + "/models") },
}

var mediaReactionsCmd = &cobra.Command{
	Use:     "reactions",
	Short:   "The reaction library: people, your characters and the reactions (recipes)",
	Example: `  zebracat media reactions`,
	Args:    cobra.NoArgs,
	RunE:    func(cmd *cobra.Command, args []string) error { return getAndEmit(mediaBase + "/reactions") },
}

var (
	mgWait    bool
	mgTimeout time.Duration
)

var mediaGetCmd = &cobra.Command{
	Use:     "get <media_id>",
	Short:   "Read a media job (optionally --wait for its result)",
	Example: `  zebracat media get 4f1c… --wait`,
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		c, err := newClient()
		if err != nil {
			return err
		}
		var out map[string]any
		if mgWait {
			out, err = waitJob(c, mediaJobPath(args[0]), mgTimeout, mediaJobDone)
		} else {
			out, err = getMap(c, mediaJobPath(args[0]))
		}
		if err != nil {
			return err
		}
		return emit(out, func() { printMediaHuman(out) })
	},
}

// mediaImageCmd is `zebracat image` under its category: the same command.
var mediaImageCmd = &cobra.Command{
	Use:     "image <prompt>",
	Short:   "Make an AI image from a prompt (waits for it; --dry-run for the price)",
	Long:    imageCmd.Long,
	Example: `  zebracat media image "a neon city skyline at dusk" --aspect 16:9 --yes`,
	Args:    cobra.MinimumNArgs(1),
	RunE:    func(cmd *cobra.Command, args []string) error { return imageCmd.RunE(cmd, args) },
}

var mediaJobs = []jobSpec{
	{
		use: "clip <prompt>", short: "Generate one AI video clip from a prompt (paid; --dry-run for the price)",
		path: pub + "/clips/generate", argKey: "prompt", what: "the clip",
		example: `  zebracat media clip "a paper boat on a rainy street" --seconds 5 --dry-run`,
		fields: []jobField{
			{flag: "model", key: "model", kind: "str", usage: "A clip model key from zebracat media models; your plan's default when omitted"},
			{flag: "seconds", key: "seconds", kind: "int", usage: "Whole seconds, inside the model's range (default 5)"},
			{flag: "aspect", key: "aspect_ratio", kind: "str", usage: "Aspect ratio: 9:16|1:1|16:9 (default 9:16)"},
			{flag: "ref", key: "refs", kind: "list", usage: "URL of an image in your library the clip starts from"},
		},
	},
	{
		use: "reframe", short: "Reframe a video to 9:16 or 1:1, keeping the speaker in shot",
		path: mediaBase + "/reframe", what: "the reframed copy", oneOf: sourceFlags,
		example: `  zebracat media reframe --task-id <task_id> --aspect 1:1 --yes --wait`,
		fields: append(sourceFields("A video"),
			jobField{flag: "aspect", key: "aspect_ratio", kind: "str", usage: "Aspect ratio: 9:16|1:1 (default 9:16)"},
			jobField{flag: "speech-segments", key: "speech_segments", kind: "json", usage: "Who talks when, as JSON or @file: the camera follows the speaker"},
		),
	},
	{
		use: "upscale", short: "Upscale a video or picture to 1080p or 4K",
		path: mediaBase + "/upscale", what: "the upscaled copy", oneOf: sourceFlags,
		example: `  zebracat media upscale --url clip.mp4 --target 1080p --dry-run`,
		fields: append(sourceFields("A video or picture"),
			jobField{flag: "target", key: "target", kind: "str", usage: "1080p|4k (default 4k)"},
		),
	},
	{
		use: "remove-background", short: "Remove the background from a photo or video",
		path: mediaBase + "/remove-background", what: "the cut-out", oneOf: sourceFlags,
		example: `  zebracat media remove-background --url photo.png --yes --wait`,
		fields:  sourceFields("A picture or video"),
	},
	{
		use: "captions", short: "Burn captions into a video",
		path: mediaBase + "/captions", what: "the captioned copy", oneOf: sourceFlags,
		example: `  zebracat media captions --task-id <task_id> --style highlight --position middle --yes`,
		fields: append(sourceFields("A video"),
			jobField{flag: "language", key: "language", kind: "str", usage: "The spoken language as a two-letter code, or auto (default)"},
			jobField{flag: "style", key: "style", kind: "str", usage: "bold|clean|box|highlight (default bold)"},
			jobField{flag: "position", key: "position", kind: "str", usage: "bottom|middle|top (default bottom)"},
		),
	},
	{
		use: "transcribe", short: "Turn a video or audio into text",
		path: mediaBase + "/transcribe", what: "the transcript", oneOf: sourceFlags,
		example: `  zebracat media transcribe --url talk.mp3 --yes --wait`,
		fields: append(sourceFields("A video or audio file"),
			jobField{flag: "language", key: "language", kind: "str", usage: "The spoken language as a two-letter code, or auto (default)"},
		),
	},
	{
		use: "remove-fillers", short: "Cut filler words and long pauses out of a talking video or audio",
		path: mediaBase + "/remove-fillers", what: "the tightened copy", oneOf: sourceFlags,
		example: `  zebracat media remove-fillers --url talk.mp4 --pauses keep --yes`,
		fields: append(sourceFields("A video or audio file"),
			jobField{flag: "pauses", key: "pauses", kind: "str", usage: "trim (default: also shorten long silences)|keep"},
		),
	},
	{
		use: "lipsync", short: "Lip-sync a video to new words (a script or an audio)",
		path: mediaBase + "/lipsync", what: "the lip-synced video", oneOf: sourceFlags,
		example: `  zebracat media lipsync --url me.mp4 --script "Hi, I'm Sam." --voice <voice_id> --consent --dry-run`,
		fields:  append(sourceFields("A video"), speechFields...),
	},
	{
		use: "avatar-talk", short: "Make a photo or an avatar talk (a script or an audio)",
		path: pub + "/avatars/talk", what: "the talking video", oneOf: []string{"image", "upload-id", "avatar"},
		example: `  zebracat media avatar-talk --image me.jpg --script "Welcome!" --voice <voice_id> --consent --yes --wait`,
		fields: append([]jobField{
			{flag: "image", key: "image_url", kind: "file", usage: "A photo: its library url, or a local file (uploaded first)"},
			{flag: "upload-id", key: "upload_id", kind: "int", usage: "A photo in your library (id from zebracat upload list)"},
			{flag: "avatar", key: "avatar_id", kind: "int", usage: "An avatar (id from zebracat avatar list): one of ours or your own"},
			{flag: "quality", key: "quality", kind: "str", usage: "high|low"},
		}, speechFields...),
	},
	{
		use: "reaction", short: "Make a reaction video: a reaction, then your product video",
		path: mediaBase + "/reaction", what: "the reaction video", oneOf: []string{"recipe"},
		example: `  zebracat media reaction --recipe <recipe_id> --person <person_id> --hook "Wait for it…" --task-id <task_id> --dry-run`,
		fields: append([]jobField{
			{flag: "recipe", key: "recipe_id", kind: "str", usage: "The reaction (recipes[].id of zebracat media reactions, required)"},
			{flag: "hook", key: "hook_line", kind: "str", usage: "The line written on the reaction, under 120 characters (required)"},
			{flag: "person", key: "person_id", kind: "str", usage: "A person from the library (people[].id)"},
			{flag: "character", key: "character_id", kind: "str", usage: "One of your characters (mine[].id)"},
			{flag: "product", key: "product", kind: "str", usage: "Your product video: an upload id, its library url or a task_id"},
			{flag: "still-seconds", key: "still_seconds", kind: "float", usage: "How long the reaction shows: 1.5 to 5 seconds (default 2.5)"},
			{flag: "music-url", key: "music_url", kind: "str", usage: "A track of the music library (path from zebracat music list)"},
			{flag: "music-id", key: "music_id", kind: "str", usage: "Same as --music-url"},
		}, sourceFields("A video")...),
	},
	{
		use: "clips", short: "Cut a long video into short clips",
		path: pub + "/videos/clips", what: "the clips", oneOf: []string{"url", "upload-id"},
		example: `  zebracat media clips --url https://youtu.be/… --count 3 --max-seconds 45 --yes --wait`,
		fields: []jobField{
			{flag: "url", key: "url", kind: "file", usage: "A YouTube, TikTok, Instagram, X or Vimeo link, a library url, or a local file (uploaded first)"},
			{flag: "upload-id", key: "upload_id", kind: "int", usage: "A video in your library (id from zebracat upload list)"},
			{flag: "count", key: "count", kind: "int", usage: "How many clips at most, 1-10 (default 5)"},
			{flag: "max-seconds", key: "max_seconds", kind: "int", usage: "The longest a clip may be, 15-90 seconds (default 60)"},
			{flag: "aspect", key: "aspect_ratio", kind: "str", usage: "Aspect ratio: 9:16|1:1 (default 9:16)"},
		},
	},
	{
		use: "music <description>", short: "Make a music track from a description",
		path: pub + "/audio/music", argKey: "description", what: "the track",
		example: `  zebracat media music "calm lofi piano for a study vlog" --seconds 60 --instrumental --dry-run`,
		fields: []jobField{
			{flag: "seconds", key: "seconds", kind: "int", usage: "Length, 10 to 300 seconds (default 30)"},
			{flag: "instrumental", key: "instrumental", kind: "bool", usage: "No vocals"},
		},
	},
	{
		use: "sound-effect <description>", short: "Make a sound effect from a description",
		path: pub + "/audio/sound-effects", argKey: "description", what: "the sound effect",
		example: `  zebracat media sound-effect "a door creaks open slowly" --seconds 3 --yes --wait`,
		fields: []jobField{
			{flag: "seconds", key: "seconds", kind: "float", usage: "Length, 1 to 22 seconds (default 5)"},
		},
	},
	{
		use: "virality", short: "Score any video's virality (a link or a library video)",
		path: pub + "/virality", what: "the virality score", oneOf: []string{"url", "upload-id"},
		example: `  zebracat media virality --url https://www.tiktok.com/@…/video/… --yes --wait
  zebracat video virality <task_id>    # one of your Zebracat videos`,
		fields: []jobField{
			{flag: "url", key: "url", kind: "file", usage: "A video link, a library url, or a local file (uploaded first)"},
			{flag: "upload-id", key: "upload_id", kind: "int", usage: "A video in your library (id from zebracat upload list)"},
		},
	},
}

func init() {
	mediaGetCmd.Flags().BoolVar(&mgWait, "wait", false, "Block until the job is finished")
	mediaGetCmd.Flags().DurationVar(&mgTimeout, "timeout", 30*time.Minute, "Max time to wait with --wait")
	addImageFlags(mediaImageCmd)
	mediaCmd.AddCommand(mediaModelsCmd, mediaImageCmd, mediaReactionsCmd, mediaGetCmd)
	for _, s := range mediaJobs {
		mediaCmd.AddCommand(newJobCmd(s))
	}
	rootCmd.AddCommand(mediaCmd)
}
