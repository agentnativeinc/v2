# Rules, with sources

Gathered 2026-11-29. Numbers are for 1080×1920 unless noted. Re-check the platforms' safe zones now and then, because they change.

## Safe zones

- **Every platform at once:** keep out of the top 288 px, the bottom 672 px, the left 120 px and the right 192 px. TikTok's button rail also blocks x ≥ 780 below y = 840. The fully safe area is (120, 288)–(888, 1248).
  - Source: github.com/clipx-io/short-form-safe-zones, whose data cites TikTok's, Google's and Meta's own specs.
- **Per platform:**
  - TikTok: 240 top, 660 bottom, 120 each side.
  - Shorts: 288 top, 672 bottom, 48 left, 192 right.
  - Reels: 14% top, 35% bottom, 6% each side.
  - Source: same repository.
- **Only texture goes outside the safe area.** Labels sit below y = 130 at the least, and the kit uses 300.
  - Source: github.com/heygen-com/hyperframes (vertical and overlays references), and github.com/nateherkai/herk-edit-kit (docs/EDITING-PLAYBOOK.md).

## Layout and pace (measured on top Reels)

Source for this section: herk-edit-kit, EDITING-PLAYBOOK.md.

- B-roll on top at y 0–880, with the speaker below, for 30–42% of a reel.
- The speaker is on screen about 45% of the time, and off screen for no more than about 3.5 s. This skill keeps the speaker on screen throughout and uses layouts instead.
- Shots average 1.1–1.4 s, and none runs longer than about 2.8 s.
- The first cut lands 0.6–1.0 s in, on the first charged word. Each item of a spoken list gets its own beat.
- Layout changes are hard cuts.

## Cutting

- Cut between phrases, never inside a word. Pad 30–200 ms around speech.
  - Source: github.com/browser-use/video-use (SKILL.md).
- Pauses of 400 ms or more are the safest places to cut; under 150 ms is unsafe. Fade the audio over about 30 ms at each join.
  - Source: video-use.
- Keep natural pauses of 0.2–0.4 s, and drop a filler word only when there is silence on both sides. Never speed up the voice.
  - Source: herk-edit-kit.
- Render the cut in one pass. Extracting segments and concatenating them drifted lip sync by about a frame at half the joins.
  - Source: herk-edit-kit.

## Motion

Source for this section: hyperframes (motion reference), except where noted.

- Arrivals use a strong ease-out (expo or power4); camera moves use power2 in-out.
- Exits are 40–50% shorter than entrances.
- Springs with a damping ratio of 0.7–0.85 read as premium. Opacity and colour never bounce.
- Stagger words 60–120 ms apart. Fast moves take 0.3–0.6 s.
- Titles are 4–9% of the frame's height. A landed title holds dead still.
- Avoid floating or pulsing loops, the same fade on everything, and linear easing.
- Time each reveal so it lands on the spoken payoff word.
  - Source: video-use.

## Sound

- Every sound effect is tied to something visible, about 8 in 18 s and not 20.
  - Source: video-use.
- Rotate 2–3 takes of a repeated sound. Effects sit 3–6 dB over the bed, with their peak 1 frame after the picture.
  - Source: hyperframes (sound reference).
- Music sits about 11 dB under the voice (range 9–14). Master to −14 LUFS with true peaks at or below −1.5 dBTP, measured on the final file.
  - Source: herk-edit-kit.

## Choosing a style

- Pick a story shape from the transcript (for example hook → problem → solution → benefit → call to action) before planning visuals.
  - Source: video-use.
- Use a lighter "raw" style when the footage can't carry B-roll.
  - Source: herk-edit-kit.

## Render stack

This skill renders HTML in headless Chrome, frame by frame, encoded with ffmpeg: the motion-broll engine plus `kit.js`. Composition is ffmpeg plus numpy.

- **HyperFrames** (Apache-2.0) is the same idea at larger scale, with a registry of blocks and a safe-zone linter. Consider it for complex scenes.
  - Its skill asks agents to send usage beacons and check HeyGen plan usage. Skip those calls.
- **Remotion** needs a paid company license once a company has more than 3 employees.
  - Source: github.com/remotion-dev/remotion, LICENSE.md.
