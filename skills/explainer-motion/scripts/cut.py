#!/usr/bin/env python3
"""Cut the talking head: tighten pauses and drop false starts, in ONE ffmpeg pass that selects frames by
time (no lip-sync drift at the joins, flat memory), and write the words again on the cut video's clock.

usage: python3 cut.py edl.json

edl.json (paths relative to it):
{
  "source": "../assets/imported/source.mov",
  "words": "words.json",              # from transcribe.py
  "out": "../assets/scratch/work/cut.mp4",
  "words_out": "words.cut.json",      # the words, timed in the cut video
  "fps": 30,
  "auto": {"pad_in": 0.06, "pad_out": 0.10, "max_gap": 0.30},   # tighten from the words (optional)
  "keep": [[0.0, 12.4], [13.1, 40.0]],                           # or say exactly what to keep
  "drop": [[22.10, 24.35]]            # ranges to remove anyway: false starts, retakes, filler
}

With "auto", every pause longer than max_gap is cut down to max_gap (padding included), so the speech
keeps its natural beats but loses dead air. "drop" removes ranges from the result either way.
"""
import json, pathlib, subprocess, sys


def ranges_from_words(words, pad_in, pad_out, max_gap):
    keep = []
    for w in words:
        s, e = max(0.0, w["s"] - pad_in), w["e"] + pad_out
        if keep and s - keep[-1][1] <= max_gap - pad_in - pad_out:
            keep[-1][1] = max(keep[-1][1], e)   # short pause: keep it whole
        elif keep and s <= keep[-1][1]:
            keep[-1][1] = max(keep[-1][1], e)
        else:
            keep.append([s, e])
    return keep


def subtract(keep, drops):
    out = []
    for s, e in keep:
        parts = [[s, e]]
        for ds, de in drops:
            nxt = []
            for a, b in parts:
                if de <= a or ds >= b:
                    nxt.append([a, b])
                    continue
                if ds > a:
                    nxt.append([a, ds])
                if de < b:
                    nxt.append([de, b])
            parts = nxt
        out += parts
    return [r for r in out if r[1] - r[0] > 0.12]


def main():
    path = pathlib.Path(sys.argv[1]).resolve()
    E = json.loads(path.read_text())
    rel = lambda p: p if pathlib.Path(p).is_absolute() else str(path.parent / p)
    fps = E.get("fps", 30)
    words = json.loads(pathlib.Path(rel(E["words"])).read_text())
    if "keep" in E:
        keep = [list(r) for r in E["keep"]]
    else:
        a = E.get("auto", {})
        keep = ranges_from_words(words, a.get("pad_in", 0.06), a.get("pad_out", 0.10), a.get("max_gap", 0.30))
    keep = subtract(keep, E.get("drop", []))
    # snap to frames so picture and sound cut at the same instant
    snap = lambda x: round(x * fps) / fps
    keep = [[snap(s), snap(e)] for s, e in keep if snap(e) > snap(s)]

    # One stream, frames picked by time: no per-piece branches, so memory stays flat and picture and
    # sound stay in step. Each join ramps the sound over 30 ms so it doesn't click.
    pick = "+".join(f"between(t,{s:.4f},{e - 0.0005:.4f})" for s, e in keep)
    ramp = "+".join(f"between(t,{s:.4f},{e:.4f})*min(1,(t-{s:.4f})/0.03)*min(1,({e:.4f}-t)/0.03)" for s, e in keep)
    fc = (f"[0:v]select='{pick}',setpts=N/{fps}/TB[v];"
          f"[0:a]aselect='{pick}',volume='{ramp}':eval=frame,asetpts=N/SR/TB[a]")
    out = rel(E["out"])
    pathlib.Path(out).parent.mkdir(parents=True, exist_ok=True)
    script = path.parent / (path.stem + ".filter.txt")
    script.write_text(fc)
    subprocess.run(["ffmpeg", "-v", "error", "-y", "-i", rel(E["source"]), "-filter_complex_script", str(script),
                    "-map", "[v]", "-map", "[a]", "-r", str(fps), "-c:v", "libx264", "-crf", "14", "-preset", "medium",
                    "-pix_fmt", "yuv420p", "-c:a", "aac", "-b:a", "256k", out], check=True)
    script.unlink()

    # words on the new clock
    moved, t0 = [], 0.0
    for s, e in keep:
        for w in words:
            if w["s"] >= s - 0.02 and w["e"] <= e + 0.02:
                moved.append({"w": w["w"], "s": round(w["s"] - s + t0, 2), "e": round(w["e"] - s + t0, 2)})
        t0 += e - s
    pathlib.Path(rel(E.get("words_out", "words.cut.json"))).write_text(json.dumps(moved, indent=0))
    src_len = words[-1]["e"] if words else 0
    print(f"kept {len(keep)} pieces: {t0:.1f}s (from {src_len:.1f}s of speech) -> {out}")


if __name__ == "__main__":
    main()
