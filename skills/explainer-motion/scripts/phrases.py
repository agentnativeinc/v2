#!/usr/bin/env python3
"""Print a words.json as timed phrases (a new line at every pause), with the pause before each.
usage: python3 phrases.py words.json [min_pause=0.35]"""
import json, sys
words = json.load(open(sys.argv[1])); gap = float(sys.argv[2]) if len(sys.argv) > 2 else 0.35
line, start, last = [], 0.0, 0.0
for w in words:
    if line and w["s"] - last >= gap:
        print(f"{start:7.2f}-{last:7.2f}  {' '.join(line)}   [pause {w['s'] - last:.2f}s]"); line = []
    if not line: start = w["s"]
    line.append(w["w"]); last = w["e"]
if line: print(f"{start:7.2f}-{last:7.2f}  {' '.join(line)}")
