package main

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/agentnativeinc/v2/internal/media"
	"github.com/agentnativeinc/v2/internal/style"
	"github.com/spf13/cobra"
)

// A style guide is markdown, one numbered section per part of the look, so an agent can edit it
// and a mix of references is a copy of sections. The pixels answer five of the nine sections; the
// rest are marked for whoever looks at the frames (see docs/decisions.md, "Style guides").
const (
	stylesDir = "src/styles"
	toFill    = "_To fill in:"
	maxFrames = 24
)

func styleCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "style",
		Short: "Measure a reference video's look into a style guide the edit follows",
	}
	var name string
	extract := &cobra.Command{
		Use:   "extract <video>",
		Short: "Measure a reference video's format, pace and color into src/styles/<name>.md, with a frame per shot",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			if err := media.Need(); err != nil {
				return err
			}
			return runStyleExtract(".", args[0], name)
		},
	}
	extract.Flags().StringVar(&name, "name", "", "the style's name (default: the video's file name)")
	c.AddCommand(extract)
	return c
}

var notSlug = regexp.MustCompile(`[^a-z0-9]+`)

// styleName is name, or else the video's file name, as lowercase letters, digits and dashes.
func styleName(name, video string) (string, error) {
	raw := cmp.Or(name, strings.TrimSuffix(filepath.Base(video), filepath.Ext(video)))
	slug := strings.Trim(notSlug.ReplaceAllString(strings.ToLower(raw), "-"), "-")
	if slug == "" {
		return "", fmt.Errorf("%q has no letters or digits to name the style by; pass --name", raw)
	}
	return slug, nil
}

func runStyleExtract(dir, video, name string) error {
	dir, err := findProject(dir)
	if err != nil {
		return err
	}
	if info, err := os.Stat(video); err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a video file", video)
	}
	name, err = styleName(name, video)
	if err != nil {
		return err
	}
	guide := filepath.Join(dir, stylesDir, name+".md")
	if _, err := os.Stat(guide); err == nil {
		return fmt.Errorf("%s/%s.md already exists; pass --name <other> or delete it first", stylesDir, name)
	}

	info := media.Probe(video)
	if info.Width == 0 {
		return fmt.Errorf("ffmpeg can't read %s as a video", video)
	}
	w, h := style.Size(info.Width, info.Height)
	m, err := style.Analyze(video, w, h)
	if err != nil {
		return err
	}
	frames := filepath.Join(dir, "assets/scratch/styles", name)
	shown, err := writeFrames(video, frames, m.Pace.Shots, info.Width >= info.Height)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(guide), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(guide, []byte(styleGuide(name, filepath.Base(video), info, m)), 0o644); err != nil {
		return err
	}

	fmt.Printf("measured %s: %s\n", filepath.Base(video), paceRule(m))
	fmt.Printf("wrote %s/%s.md\n", stylesDir, name)
	fmt.Printf("frames: assets/scratch/styles/%s/ (sheet.jpg shows all %d, one per shot; v2 doesn't save them)\n", name, shown)
	fmt.Printf("look at the frames and replace each %q line: %s\n", strings.Trim(toFill, "_:"), strings.Join(openSections(), ", "))
	return nil
}

// writeFrames saves the middle frame of each shot (at most maxFrames, spread evenly) as
// shot-NN.jpg, and all of them tiled in sheet.jpg. It returns how many it saved.
func writeFrames(video, dir string, shots []style.Shot, landscape bool) (int, error) {
	if err := os.RemoveAll(dir); err != nil {
		return 0, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, err
	}
	pick := shots
	if len(shots) > maxFrames {
		pick = make([]style.Shot, maxFrames)
		for i := range pick {
			pick[i] = shots[i*len(shots)/maxFrames]
		}
	}
	n := 0
	for _, s := range pick {
		jpg := media.Poster(video, (s.Start+s.End)/2, 720)
		if jpg == nil {
			continue
		}
		n++
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("shot-%02d.jpg", n)), jpg, 0o644); err != nil {
			return 0, err
		}
	}
	if n == 0 {
		return 0, errors.New("ffmpeg couldn't take a single frame from the video")
	}
	cols, width := 6, 240
	if landscape {
		cols, width = 4, 360
	}
	cols = min(cols, n)
	rows := (n + cols - 1) / cols
	out, err := exec.Command("ffmpeg", "-v", "error", "-y", "-i", filepath.Join(dir, "shot-%02d.jpg"),
		"-vf", fmt.Sprintf("scale=%d:-2,tile=%dx%d", width, cols, rows), "-frames:v", "1",
		filepath.Join(dir, "sheet.jpg")).CombinedOutput()
	if err != nil {
		return 0, fmt.Errorf("ffmpeg couldn't tile the frames: %s", strings.TrimSpace(string(out)))
	}
	return n, nil
}

type section struct {
	title string
	body  func(style.Measure, media.Info) string // nil: only someone looking at the frames can say
	fill  string                                 // what to look for, when the pixels say little or nothing
}

var sections = []section{
	{
		title: "Layout & format", body: layoutBody,
		fill: "full frame, split screen (which part on top, the line's % from the top) or picture-in-picture, and when each is used",
	},
	{
		title: "B-roll & where it sits",
		fill:  "what the B-roll shows (screen recordings, footage, stills, cards), its share of the video, and where it sits: full screen, a top panel, a card over the speaker",
	},
	{
		title: "Subtitles & typography",
		fill:  "words on screen at a time, case, font style and weight, size as % of frame height, where they sit (% from the top), key words highlighted how; titles separately",
	},
	{
		title: "Text color",
		fill:  "caption, title and highlight colors as hex taken from the frames, and any outline, shadow or box behind them",
	},
	{title: "Pace & cuts", body: paceBody},
	{
		title: "Motion & transitions", body: motionBody,
		fill: "how shots change (hard cut, zoom, whip, slide, glitch), how graphics and text enter and leave, and the easing",
	},
	{
		title: "Person framing",
		fill:  "shot size (close-up, medium, wide), centred or off-centre, eyes' height as % from the top, looking into the lens or away",
	},
	{
		title: "Set & lighting",
		fill:  "where it is shot, the key light's side and softness, lights in the background, how deep or blurred the background is",
	},
	{title: "Color grade", body: gradeBody},
}

func openSections() []string {
	var out []string
	for i, s := range sections {
		if s.fill != "" {
			out = append(out, fmt.Sprintf("%02d %s", i+1, s.title))
		}
	}
	return out
}

func styleGuide(name, video string, info media.Info, m style.Measure) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Style: %s\n\n", name)
	fmt.Fprintf(&b, "Measured from `%s` by `v2 style extract` on %s. One frame per shot is in `assets/scratch/styles/%s/` (`sheet.jpg` shows them all).\n\n",
		video, time.Now().Format("2006-01-02"), name)
	b.WriteString("## How to use this\n")
	b.WriteString("- A human editor: follow each section's rules.\n")
	b.WriteString("- An AI editor: treat the rules as parameters. Take how the reference looks and moves, never its content: its words, footage, people, logos or brand.\n")
	b.WriteString("- To mix references, copy whole sections into `src/style.md`, keeping each one's `From:` line.\n")
	for i, s := range sections {
		fmt.Fprintf(&b, "\n## %02d %s\nFrom: %s\n\n", i+1, s.title, name)
		if s.body != nil {
			b.WriteString(s.body(m, info))
		}
		if s.fill != "" {
			if s.body != nil {
				b.WriteString("\n")
			}
			fmt.Fprintf(&b, "%s %s._\n", toFill, s.fill)
		}
	}
	return b.String()
}

func layoutBody(m style.Measure, info media.Info) string {
	var b strings.Builder
	fmt.Fprintf(&b, "**%s, %d×%d, %s fps, %s long.**\n", aspectName(info.Width, info.Height), info.Width, info.Height,
		strconv.FormatFloat(math.Round(info.FPS*100)/100, 'f', -1, 64), clock(info.Duration))
	for _, s := range m.Seams {
		fmt.Fprintf(&b, "- A hard line across the picture %s from the top, in %s of frames: a stacked split.\n", pct(s.Pos), pct(s.Share))
	}
	if len(m.Seams) == 0 {
		b.WriteString("- No hard line across the picture in the pixels. A split with soft edges or dark halves can still be there.\n")
	}
	return b.String()
}

func aspectName(w, h int) string {
	if w <= 0 || h <= 0 {
		return "Unknown shape"
	}
	r := float64(w) / float64(h)
	for _, a := range []struct {
		ratio float64
		name  string
	}{{9.0 / 16, "Vertical 9:16"}, {4.0 / 5, "Portrait 4:5"}, {1, "Square 1:1"}, {16.0 / 9, "Horizontal 16:9"}, {2.39, "Widescreen 2.39:1"}} {
		if math.Abs(r-a.ratio)/a.ratio < 0.03 {
			return a.name
		}
	}
	if r < 1 {
		return "Vertical " + strconv.FormatFloat(math.Round(r*100)/100, 'f', -1, 64) + ":1"
	}
	return "Horizontal " + strconv.FormatFloat(math.Round(r*100)/100, 'f', -1, 64) + ":1"
}

func paceRule(m style.Measure) string {
	p := m.Pace
	speed := "Slow"
	switch {
	case p.Mean < 1.5:
		speed = "Very fast"
	case p.Mean < 3:
		speed = "Fast"
	case p.Mean < 6:
		speed = "Steady"
	}
	if len(p.Cuts) == 0 {
		return "One shot, no cuts"
	}
	return fmt.Sprintf("%s: a new shot every %s s", speed, secs(p.Mean))
}

func paceBody(m style.Measure, _ media.Info) string {
	p := m.Pace
	var b strings.Builder
	fmt.Fprintf(&b, "**%s.**\n", paceRule(m))
	if len(p.Cuts) == 0 {
		return b.String()
	}
	perMin := float64(len(p.Cuts)) / m.Duration * 60
	fmt.Fprintf(&b, "- %d cuts in %s s (%s a minute).\n", len(p.Cuts), secs(m.Duration), secs(perMin))
	fmt.Fprintf(&b, "- Shots: median %s s, shortest %s s, longest %s s.\n", secs(p.Median), secs(p.Shortest), secs(p.Longest))
	first := 0
	for _, c := range p.Cuts {
		if c <= 3 {
			first++
		}
	}
	fmt.Fprintf(&b, "- The hook: first cut at %s s, %d cut(s) in the first 3 s.\n", secs(p.Cuts[0]), first)
	at := make([]string, len(p.Cuts))
	for i, c := range p.Cuts {
		at[i] = clock(c)
	}
	fmt.Fprintf(&b, "- Cuts at %s.\n", strings.Join(at, ", "))
	return b.String()
}

func motionBody(m style.Measure, _ media.Info) string {
	how := "Lots of movement inside shots: handheld, fast camera moves or animated graphics"
	switch {
	case m.Motion < 3:
		how = "Still inside shots: a locked-off camera and little movement"
	case m.Motion < 8:
		how = "Gentle movement inside shots"
	}
	return fmt.Sprintf("**%s.**\n- The picture changes %s/255 between frames inside a shot, on average (cuts left out).\n", how, secs(m.Motion))
}

func gradeBody(m style.Measure, _ media.Info) string {
	g := m.Grade
	key := "High-key (bright)"
	switch {
	case g.Luma < 0.3:
		key = "Low-key (dark)"
	case g.Luma < 0.55:
		key = "Mid-key"
	}
	contrast := "high contrast"
	switch {
	case g.Contrast < 0.15:
		contrast = "flat contrast"
	case g.Contrast < 0.25:
		contrast = "medium contrast"
	}
	sat := "vivid"
	switch {
	case g.Saturation < 0.2:
		sat = "muted"
	case g.Saturation < 0.45:
		sat = "natural saturation"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "**%s, %s, %s, %s shadows, %s highlights.**\n", key, contrast, sat, warmth(g.WarmShadow, 0.03), warmth(g.WarmHigh, 0.05))
	sw := make([]string, len(g.Palette))
	for i, s := range g.Palette {
		sw[i] = fmt.Sprintf("`%s` %s", s.Hex, pct(s.Share))
	}
	fmt.Fprintf(&b, "- Palette, biggest share first: %s.\n", strings.Join(sw, ", "))
	fmt.Fprintf(&b, "- Brightness %.2f, contrast %.2f, saturation %.2f (0 to 1).\n", g.Luma, g.Contrast, g.Saturation)
	return b.String()
}

func warmth(redMinusBlue, threshold float64) string {
	switch {
	case redMinusBlue > threshold:
		return "warm"
	case redMinusBlue < -threshold:
		return "cool"
	}
	return "neutral"
}

func pct(f float64) string { return strconv.Itoa(int(math.Round(f*100))) + "%" }

// secs is a number to one decimal place, without a trailing .0.
func secs(f float64) string { return strconv.FormatFloat(math.Round(f*10)/10, 'f', -1, 64) }

// clock is seconds as m:ss.s.
func clock(s float64) string {
	t := math.Round(s*10) / 10
	m := int(t) / 60
	rest := t - float64(m*60)
	out := fmt.Sprintf("%d:%04.1f", m, rest)
	return strings.Replace(out, ".0", "", 1)
}
