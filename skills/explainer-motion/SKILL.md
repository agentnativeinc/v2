---
name: explainer-motion
description: Edit a talking-head video into a high-budget, high-energy explainer with motion graphics that carry the story while the speaker stays in frame (kallaway-style splits, punch-ins, a circle picture-in-picture, animated numbers, comparison tables, kinetic type), for TikTok, Reels, Shorts or YouTube. Picks the edit style from the footage and what the user describes, cuts dead air, times every graphic to the spoken word, and saves each version with v2 so the user can watch and comment before posting. Use it whenever someone hands over a video (file, Drive link, upload) and wants it edited, wants motion graphics, B-roll, overlays, "make it look high budget", "edit it like <creator>", or a TikTok/Reels/Shorts explainer, even if they don't say "motion graphics".
---

# Explainer motion

You turn a raw talking-head take into an edit where graphics explain what the speaker is saying, on the word they say it, and the speaker never leaves the frame. The user hands you a video and says what they want. You pick the edit style, build version 1 without waiting for sign-off, save it with v2 and give them a link. They tweak it from there with comments.

Everything is code and data, so every version can be rebuilt and compared:

```
project/
├── assets/imported/source.mov     the footage (v2 import)
├── src/words.json                 word-level transcript
├── src/edl.json                   what to keep  → cut.py →  assets/scratch/work/cut.mp4
├── src/words.cut.json             the words on the cut's clock (time every graphic from this)
├── src/style.md                   the look (from a reference, or a style in references/styles.md)
├── src/clips/NN-name.html         one graphics clip per beat (+ _shared.js / _shared.css)
├── src/timeline.json              speaker layouts + which clip plays when → compose.py
├── scripts/build.sh               cut → render changed clips → compose
└── out/final.mp4                  the render v2 saves and pushes
```

`$SKILL` below is this skill's folder. Clip renders go in `assets/scratch/` because they rebuild from `src/clips/` (ProRes with alpha is ~15 MB a second; v2 must not store or upload it).

## 0. Tools (check once)

- `ffmpeg`, `node` with `playwright` (Chromium), `python3` with `numpy` and `Pillow`, `faster-whisper` for transcripts, and `v2` (git + ffmpeg version control for video projects; `v2 --help`).
- Make a venv if those Python packages are missing: `python3 -m venv .venv && .venv/bin/pip install faster-whisper numpy pillow`.
- If `require('playwright')` fails, `npm i playwright` in a scratch folder and set `NODE_PATH`. Don't reinstall browsers that already exist.
- Network a cloud sandbox may block, and what needs it: the Drive download host, `huggingface.co` plus its CDN for the whisper model (set `HF_HUB_DISABLE_XET=1` if only those are allowed), and `v2.video` plus v2's API host for `v2 push`.

## 1. Intake

You need two things, and the user has usually given both already:

- **The video.** For big files, take a Drive or Dropbox link and download it straight into the project. Don't pass a large file through a chat upload or a connector that returns base64 into the conversation.
- **What they want:** audience, platform, the one point to land, and how loud the edit should be. A reference creator ("like kallaway") or a reference video file goes through `v2 style extract`.

Ask once, in one round, only for what is missing. "You pick" is a valid answer: the edit-style choice is your job.

## 2. Set up the project

```bash
mkdir <video-slug> && cd <video-slug> && v2 init
v2 import /path/to/source.mov --as source.mov
```

One video, one project folder. Never run `v2 init` in `~`, Desktop or Downloads.

## 3. Look and listen

```bash
python3 $SKILL/scripts/transcribe.py assets/imported/source.mov src/words.json      # word timings
python3 $SKILL/scripts/phrases.py src/words.json                                    # read it as phrases
ffmpeg -v error -i assets/imported/source.mov -vf "fps=1/6,scale=270:-2,tile=8x3" -frames:v 1 assets/scratch/contact.jpg
```

Look at the contact sheet yourself, and note four things:

- Where the speaker's eyes are, as `[x, y]` from 0 to 1 of the frame. This becomes `focus` in the timeline. Measure it on a frame with a grid; don't guess.
- Whether the background is bright or dark.
- How much empty space surrounds the speaker.
- Whether the shot is one take or already cut.

Read the whole transcript before planning. Whisper mishears names and numbers ("what hospitals build" when the speaker said "bill"). Put what the speaker *said* on screen, corrected, and never a number they didn't say.

## 4. Pick the edit style

Read `references/styles.md` and choose one style. Choose from the content first, then the footage and the user's words:

| The video is mostly… | Style |
|---|---|
| numbers, comparisons, a system or process (finance, policy, science, how-it-works) | **Data split** |
| a tool, product or app being explained | **Product split** |
| an opinion, a story or a hot take, with few facts | **Punch & pop** |
| personal or emotional, or the footage is the point | **Raw** |

If the user named a reference creator or gave a reference video, run `v2 style extract <ref>`. Fill in its guide (see v2's agent notes) and let it set the layout mix, pace and colours. Write the chosen look into `src/style.md`: the style's name, the colours and what each one means, the type sizes, the layout mix, the pace, and anything the user asked for. Every clip follows this file.

## 5. Cut

Write `src/edl.json` and run `python3 $SKILL/scripts/cut.py src/edl.json`. The script tightens pauses to `max_gap`. Ranges in `drop` remove false starts, retakes and stumbles.

- Cut between phrases, never inside a word. Keep natural beats of 0.2 to 0.4 s, and never speed up the voice.
- Drop a filler word only when there is silence on both sides of it.
- Remove only dead air and mistakes on your own. Cutting content (an aside, a sponsor line, a whole point) is the user's call: suggest it in your summary instead.
- `cut.py` renders in a single pass that picks frames by time. Don't split the video into segments and join them with concat: that drifts lip sync by about a frame at half the joins.

Time every graphic from `src/words.cut.json`, never from `words.json`.

## 6. Plan the beats

A beat is one idea, usually 5 to 20 s long. For each beat, decide:

- **The speaker's layout.** Read `references/layouts.md`.
  - `full`, the plain shot, is for the first 0.6 to 1 s of the hook and for personal lines.
  - `split` puts graphics in the top 0 to 880 px and the speaker below. It is the explainer workhorse.
  - `punch` is a 1.15 to 1.25× zoom for emphasis, asides and the closing question.
  - `pip`, the circle, is for when a graphic needs the whole frame, such as a table.
  - `card` and custom rects cover the rest.
- **The graphic.** Choose what makes the idea visible: a number that counts up, two bars, a table, a checklist, a flow of steps, a strike-through, kinetic words. Read `references/graphics.md` for the kit and patterns.
- **The words it lands on.** Every element enters on its spoken word.

Rules worth keeping. They are measured on top Reels or taken from the platforms' specs; sources are in `references/rules.md`.

- **The speaker always stays on screen.** Change their layout instead of cutting away.
- **Hook:** frame 0 is the speaker or a strong visual, never black or a logo. The first layout change lands at about 0.6 to 1.0 s, on the first charged word.
- **Pacing:** something changes every 2 to 4 s, whether a new element, a layout change or a punch-in. Layout changes are hard cuts. Ease the speaker between layouts (`"move": "spring"`) only now and then.
- **Safe zones at 1080×1920:**
  - The app's chrome covers the top 288 px, the bottom 672 px and the right 192 px. TikTok's buttons block x ≥ 780 below y = 840.
  - Graphics in a split live in y 300 to 860 and x 60 to 1020. Text in the lower part of the frame stays within x 120 to 888 and above y 1248.
- **Captions get added on the platform later.** Keep the seam (y ≈ 880 in a split) and y 1150 to 1450 in full-frame shots free of graphic text.
- **Colour means something.** One colour per side of a comparison (for example US orange, other country green), one for structure, one for highlights, and red only for warnings or "falling". Keep the same meaning across the whole video.

Save the plan as a table (time, line, layout, graphic, the words it lands on) in your summary to the user. Don't wait for approval. v2 is the review loop.

## 7. Build the clips

Write one HTML fragment per beat in `src/clips/NN-name.html`, using the kit (`references/graphics.md`). Shared helpers for this video, such as a recurring tab header, go in `src/clips/_shared.js`; the build includes every `_*.js` and `_*.css` file in every clip. Clip-local time = cut time − the clip's `in`. Write that offset in a comment at the top of each clip.

Check stills before rendering. That's quick, and it's where nearly every bug shows:

```bash
python3 $SKILL/engine/build.py assets/scratch/dist src/clips/*.html
node $SKILL/engine/beats.js assets/scratch/dist/NN-name.html assets/scratch/NN.png 1.2 4.0 9.5
```

Look at every sheet, at the moments where each state has settled. Fix overlaps, clipped text, things that appear before their word, anything outside the safe zones, and names shown before they're introduced. If a page throws, `seek` won't exist; load it and read the page error.

## 8. Render and compose

```bash
$SKILL/scripts/render_clips.sh src/clips assets/scratch/gfx 30 3        # only the clips that changed
python3 $SKILL/scripts/compose.py src/timeline.json 0 15                 # a quick look at 0–15 s
python3 $SKILL/scripts/compose.py src/timeline.json                      # the whole video → out/final.mp4
```

- `timeline.json` holds the speaker's layouts and the clip layers (`"z": "under"` for a full-frame graphic behind a pip). Its format is in the docstring at the top of `compose.py`.
- Clips render at about 10× real time, so run three at once on four cores. Composing runs at about 2× real time.
- Pull frames from `out/final.mp4` at each layout change and each graphic's landing moment, and look at them on your footage. Check the framing: the eyes sit on the eye line in every panel, and no chin is cut off at the seam.

**Optional sound pass:** the `sound-effects` skill from github.com/Barty-Bart/motion-graphics (MIT) places real CC0 whooshes and pops on the cuts and mixes to −14/−16 LUFS. Give each effect something visible to sync with, about one every 2 s at most. Pass its mix to `compose.py` as `"audio"`.

## 9. Save, share, iterate

```bash
v2 save -m "<one line>" --prompt "<the user's words>" --model <your model id> \
  --change "0:00.7-0:11.9 added graphics src/clips/01-hook.html: 'Learn from others' then SINGAPORE" ...
v2 push        # prints the private link: give it to the user
```

- Set `.v2/config.json` → `"assemble": "scripts/build.sh"` and `"render": "out/final.mp4"`.
- Write one `--change` per beat, in words the viewer would use.
- Then the user watches on v2.video, on their phone too, and leaves timed comments. Run `v2 comments`, fix only what each comment asks, re-render only the clips that changed, then save with `--resolves <id>` and push again.

In your summary, tell the user:
- the style you picked and why, in one line;
- the beat table;
- what you cut;
- content you'd cut but didn't;
- anything illustrative rather than factual, such as placeholder rows;
- the link.

## Gotchas

- `base.css` already uses the class names `.a`, `.row`, `.L`, `.blend` and `.mono` with absolute positioning or blend modes. Don't reuse them for your own elements.
- Avoid browser globals as top-level names in clips (`top`, `name`, `status`, `parent`); the clip won't load.
- `K.show` hides elements with `visibility`, so inline `display:flex` survives.
- `M.setText` sets text only. Use `innerHTML` in a `K.on` for coloured spans.
- An element made with `K.el` without a parent lands at the stage origin; pass the card as the parent.
- Give a tab its real name only once the speaker has said it (`deck(..., names, ...)` in the example).
- iPhone footage is often HEVC with rotation metadata; `compose.py` reads the shape as displayed.
- Rendering ProRes 4444 needs `prores_ks` in ffmpeg.

## Credits

`engine/motion.js`, `render.js`, `beats.js` and `build.py` come from Bart's motion-broll skill (github.com/Barty-Bart/motion-graphics, MIT, see `engine/LICENSE-motion-broll` and `engine/UPSTREAM`), adapted for portrait clips and the kit. Geist fonts are under the SIL OFL.
