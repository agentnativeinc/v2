#!/usr/bin/env python3
"""Compose the final video: the speaker moved between layouts, with graphics under and over them.

usage: python3 compose.py timeline.json [from to]    (from/to: render only that stretch, for a quick look)

timeline.json (paths relative to it; times in seconds of the OUTPUT video):
{
  "video": "work/cut.mp4",            # the speaker footage, already cut (cut.py)
  "out": "../out/final.mp4",
  "size": [1080, 1920], "fps": 30,
  "bg": "#0B0B0D",                    # canvas where the speaker doesn't cover the frame
  "focus": [0.5, 0.37],               # the speaker's eyes in the source, 0..1 (crops put them on the eye line)
  "layouts": [                        # what the speaker does; each holds until the next
    {"t": 0,    "name": "full"},
    {"t": 3.2,  "name": "split"},                     # hard cut (default)
    {"t": 9.5,  "name": "punch", "zoom": 1.25, "move": "spring"},   # spring move
    {"t": 14.0, "name": "pip", "rect": [120, 300, 340, 340]}        # any field can be overridden
  ],
  "layers": [                         # rendered graphics; .mov with alpha or opaque .mp4
    {"file": "gfx/01-hook.mov", "in": 3.2, "out": 9.5, "z": "over"},   # z: over (default) | under
  ],
  "audio": "work/mix.wav"             # optional: replaces the video's own sound (e.g. voice + sfx mix)
}

Layout fields: rect [x, y, w, h] in output pixels, zoom (1 = the source just covers rect), focus,
radius (px; half the short side = a circle), outline [width, "#hex"]. Presets fill in the rest.
A layer shorter than its slot holds its last frame. Needs ffmpeg, numpy and Pillow.
"""
import json, math, pathlib, subprocess, sys

import numpy as np
from PIL import Image, ImageDraw

W0, H0 = 1080, 1920
# Presets for 1080x1920. Split puts graphics in 0..880 and the speaker below (measured on top
# Reels: B-roll on top at y 0-880). The circle sits inside the cross-platform safe zone.
PRESETS = {
    "full":  {"rect": [0, 0, 1080, 1920], "zoom": 1.0, "radius": 0, "outline": [0, "#ffffff"]},
    "punch": {"rect": [0, 0, 1080, 1920], "zoom": 1.22, "radius": 0, "outline": [0, "#ffffff"]},
    "split": {"rect": [0, 880, 1080, 1040], "zoom": 1.25, "radius": 0, "outline": [0, "#ffffff"]},
    "card":  {"rect": [48, 900, 984, 960], "zoom": 1.3, "radius": 44, "outline": [3, "#ffffff"]},
    "pip":   {"rect": [120, 300, 340, 340], "zoom": 2.4, "radius": 170, "outline": [6, "#ffffff"]},
}
EYE_LINE = 0.38       # where the eyes sit in any speaker panel, from its top
SPRING = (15.0, 0.84)  # stiffness w, damping z: a small overshoot that settles in ~0.5 s


def spring(tau, w=SPRING[0], z=SPRING[1]):
    if tau <= 0:
        return 0.0
    wd = w * math.sqrt(1 - z * z)
    return 1 - math.exp(-z * w * tau) * (math.cos(wd * tau) + z * w / wd * math.sin(wd * tau))


def hexrgb(h):
    h = h.lstrip("#")
    return [int(h[i:i + 2], 16) for i in (0, 2, 4)]


def layout_track(spec, base_focus, sx, sy):
    """Per-frame layout: each key holds until the next; 'move':'spring' eases into it."""
    keys = []
    for k in spec:
        p = dict(PRESETS[k.get("name", "full")])
        p = {**p, **{f: k[f] for f in ("rect", "zoom", "radius", "outline", "focus") if f in k}}
        p.setdefault("focus", base_focus)
        if (sx, sy) != (1, 1):
            p["rect"] = [p["rect"][0] * sx, p["rect"][1] * sy, p["rect"][2] * sx, p["rect"][3] * sy]
        keys.append((k["t"], k.get("move", "cut"), p))
    keys.sort(key=lambda k: k[0])
    num = lambda p: [*p["rect"], p["zoom"], p["radius"], p["outline"][0], *p["focus"]]

    def at(t):
        cur = num(keys[0][2])
        color = keys[0][2]["outline"][1]
        for t0, move, p in keys[1:]:
            if t < t0:
                break
            target = num(p)
            u = spring(t - t0) if move == "spring" else 1.0
            cur = [a + (b - a) * u for a, b in zip(cur, target)]
            color = p["outline"][1]
        x, y, w, h, zoom, r, ow, fx, fy = cur
        return dict(rect=(x, y, w, h), zoom=zoom, radius=r, outline=(ow, color), focus=(fx, fy))
    return at


class Reader:
    """Reads frames from a video through ffmpeg: rgb24, or rgba for layers."""

    def __init__(self, path, w, h, fps, alpha=False, start=0.0):
        self.w, self.h, self.ch = w, h, 4 if alpha else 3
        seek = ["-ss", f"{start:.3f}"] if start > 0 else []
        self.p = subprocess.Popen(["ffmpeg", "-v", "error", *seek, "-i", str(path), "-vf", f"fps={fps},scale={w}:{h}",
                                   "-f", "rawvideo", "-pix_fmt", "rgba" if alpha else "rgb24", "-"],
                                  stdout=subprocess.PIPE)
        self.last = None

    def next(self):
        n = self.w * self.h * self.ch
        b = self.p.stdout.read(n)
        if len(b) == n:
            self.last = np.frombuffer(b, np.uint8).reshape(self.h, self.w, self.ch)
        return self.last

    def close(self):
        self.p.stdout.close()
        self.p.kill()
        self.p.wait()


def probe(path):
    out = subprocess.run(["ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries",
                          "stream=width,height:stream_side_data=rotation:format=duration", "-of", "json", str(path)],
                         capture_output=True, text=True, check=True).stdout
    j = json.loads(out)
    s = j["streams"][0]
    w, h = s["width"], s["height"]
    for sd in s.get("side_data_list", []):
        if abs(int(sd.get("rotation", 0))) % 180 == 90:
            w, h = h, w
    return w, h, float(j["format"]["duration"])


_masks = {}


def mask(w, h, r, ow):
    """Rounded-rect alpha (4x supersampled edges) and the outline ring, cached by size."""
    key = (w, h, round(r), round(ow))
    if key not in _masks:
        S = 4
        big = Image.new("L", (w * S, h * S), 0)
        d = ImageDraw.Draw(big)
        rr = min(r, w / 2, h / 2) * S
        d.rounded_rectangle([0, 0, w * S - 1, h * S - 1], radius=rr, fill=255)
        m = np.asarray(big.resize((w, h), Image.LANCZOS), np.float32) / 255
        ring = None
        if ow >= 1:
            inner = Image.new("L", (w * S, h * S), 0)
            o = ow * S
            ImageDraw.Draw(inner).rounded_rectangle([o, o, w * S - 1 - o, h * S - 1 - o], radius=max(0, rr - o), fill=255)
            ring = np.clip(m - np.asarray(inner.resize((w, h), Image.LANCZOS), np.float32) / 255, 0, 1)
        _masks[key] = (m[..., None], None if ring is None else ring[..., None])
    return _masks[key]


def place_speaker(canvas, src, L):
    """Crop src around the focus so it covers rect at L['zoom'], and paste it with its mask."""
    H, W = canvas.shape[:2]
    sh, sw = src.shape[:2]
    x, y, w, h = L["rect"]
    xi, yi, wi, hi = int(round(x)), int(round(y)), max(2, int(round(w))), max(2, int(round(h)))
    s = max(wi / sw, hi / sh) * max(L["zoom"], 1e-3)
    cw, chh = wi / s, hi / s
    fx, fy = L["focus"]
    cx = min(max(fx * sw, cw / 2), sw - cw / 2)
    # put the eyes (focus) on the eye line, EYE_LINE of the way down the panel, not in its centre
    cy = min(max(fy * sh + (0.5 - EYE_LINE) * chh, chh / 2), sh - chh / 2)
    box = (cx - cw / 2, cy - chh / 2, cx + cw / 2, cy + chh / 2)
    img = np.asarray(Image.fromarray(src).resize((wi, hi), Image.BILINEAR, box=box), np.float32)
    m, ring = mask(wi, hi, L["radius"], L["outline"][0])
    if ring is not None:
        img = img * (1 - ring) + np.array(hexrgb(L["outline"][1]), np.float32) * ring
    # clip to the canvas
    x0, y0, x1, y1 = max(0, xi), max(0, yi), min(W, xi + wi), min(H, yi + hi)
    if x1 <= x0 or y1 <= y0:
        return
    sub = (slice(y0 - yi, y1 - yi), slice(x0 - xi, x1 - xi))
    region = canvas[y0:y1, x0:x1].astype(np.float32)
    a = m[sub]
    canvas[y0:y1, x0:x1] = (img[sub] * a + region * (1 - a)).astype(np.uint8)


def over(canvas, rgba):
    a = rgba[..., 3:4]
    nz = np.nonzero(a[..., 0])
    if len(nz[0]) == 0:
        return
    y0, y1, x0, x1 = nz[0].min(), nz[0].max() + 1, nz[1].min(), nz[1].max() + 1
    af = a[y0:y1, x0:x1].astype(np.float32) / 255
    region = canvas[y0:y1, x0:x1].astype(np.float32)
    canvas[y0:y1, x0:x1] = (rgba[y0:y1, x0:x1, :3] * af + region * (1 - af)).astype(np.uint8)


def main():
    tl_path = pathlib.Path(sys.argv[1]).resolve()
    T = json.loads(tl_path.read_text())
    base = tl_path.parent
    rel = lambda p: p if pathlib.Path(p).is_absolute() else str(base / p)
    W, H = T.get("size", [W0, H0])
    fps = T.get("fps", 30)
    sw, sh, dur = probe(rel(T["video"]))
    at = layout_track(T["layouts"], T.get("focus", [0.5, 0.3]), W / W0, H / H0)
    bg = np.array(hexrgb(T.get("bg", "#0B0B0D")), np.uint8)
    out = rel(T["out"])
    pathlib.Path(out).parent.mkdir(parents=True, exist_ok=True)

    t_from = float(sys.argv[2]) if len(sys.argv) > 3 else 0.0
    t_to = float(sys.argv[3]) if len(sys.argv) > 3 else dur
    if len(sys.argv) > 3:
        out = str(pathlib.Path(out).with_name(pathlib.Path(out).stem + f"-{t_from:g}-{t_to:g}.mp4"))
    audio = rel(T["audio"]) if T.get("audio") else rel(T["video"])
    enc = subprocess.Popen(["ffmpeg", "-v", "error", "-y", "-f", "rawvideo", "-pix_fmt", "rgb24", "-s", f"{W}x{H}",
                            "-r", str(fps), "-i", "-", "-ss", f"{t_from:.3f}", "-i", audio, "-map", "0:v", "-map", "1:a?",
                            "-c:v", "libx264", "-crf", "17", "-preset", "medium", "-pix_fmt", "yuv420p",
                            "-c:a", "aac", "-b:a", "192k", "-shortest", "-movflags", "+faststart", out],
                           stdin=subprocess.PIPE)
    speaker = Reader(rel(T["video"]), sw, sh, fps, start=t_from)
    layers = [dict(L, reader=None) for L in T.get("layers", [])]
    n = int(round((min(t_to, dur) - t_from) * fps))
    for f in range(n):
        t = t_from + f / fps
        src = speaker.next()
        if src is None:
            break
        canvas = np.empty((H, W, 3), np.uint8)
        canvas[:] = bg
        live = []
        for L in layers:
            if L["in"] <= t < L["out"]:
                if L["reader"] is None:
                    L["reader"] = Reader(rel(L["file"]), W, H, fps, alpha=True, start=t - L["in"])
                live.append(L)
            elif L["reader"] is not None and t >= L["out"]:
                L["reader"].close()
                L["reader"] = None
        frames = {id(L): L["reader"].next() for L in live}
        for L in live:
            if L.get("z") == "under" and frames[id(L)] is not None:
                over(canvas, frames[id(L)])
        place_speaker(canvas, src, at(t))
        for L in live:
            if L.get("z", "over") == "over" and frames[id(L)] is not None:
                over(canvas, frames[id(L)])
        enc.stdin.write(canvas.tobytes())
        if f % (fps * 10) == 0:
            print(f"  {t:6.1f}s / {dur:.1f}s", flush=True)
    speaker.close()
    for L in layers:
        if L["reader"]:
            L["reader"].close()
    enc.stdin.close()
    if enc.wait() != 0:
        sys.exit("ffmpeg failed to encode " + out)
    print("wrote", out)


if __name__ == "__main__":
    main()
