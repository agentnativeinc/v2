#!/usr/bin/env python3
"""Word-level transcript of a video: [{"w": word, "s": start, "e": end}, ...] in seconds.
usage: python3 transcribe.py <video> <out.json> [model]   (model: small.en default; medium.en is better, slower)
Needs faster-whisper (pip install faster-whisper). The model downloads from huggingface.co on first run
(set HF_HUB_DISABLE_XET=1 if only huggingface.co and its CDN are reachable)."""
import json, subprocess, sys

import numpy as np
from faster_whisper import WhisperModel

# Decode with ffmpeg rather than PyAV: PyAV versions drift out of step with faster-whisper.
pcm = subprocess.run(["ffmpeg", "-v", "error", "-i", sys.argv[1], "-vn", "-ac", "1", "-ar", "16000", "-f", "f32le", "-"],
                     capture_output=True, check=True).stdout
audio = np.frombuffer(pcm, np.float32)

model = WhisperModel(sys.argv[3] if len(sys.argv) > 3 else "small.en", device="auto", compute_type="int8")
segs, _ = model.transcribe(audio, word_timestamps=True, vad_filter=True)
words = [{"w": w.word.strip(), "s": round(w.start, 2), "e": round(w.end, 2)} for s in segs for w in s.words]
json.dump(words, open(sys.argv[2], "w"), indent=0)
print(len(words), "words ->", sys.argv[2])
