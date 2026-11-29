// Package style measures how a reference video looks and moves, from its pixels: shape, cuts and
// shot lengths, color palette and grade, split-screen seams and how much the picture moves. It
// decodes the video once, small, through ffmpeg. What pixels can't tell (fonts, where captions
// sit, how people are framed) is left to whoever looks at the frames.
package style

import (
	"bufio"
	"cmp"
	"fmt"
	"io"
	"math"
	"os/exec"
	"slices"
	"strconv"
)

// Sampling: 10 frames a second, the long side 160 pixels. Enough to find every cut and seam
// in a short-form video, and an 87 s clip decodes in about a second.
const (
	sampleFPS = 10
	longSide  = 160
)

// Measure is everything Analyze finds.
type Measure struct {
	Duration float64 `json:"duration"`
	Frames   int     `json:"frames"` // sampled frames, not the video's own count
	Pace     Pace    `json:"pace"`
	Grade    Grade   `json:"grade"`
	Seams    []Seam  `json:"seams"`  // hard horizontal lines across the picture, most frequent first
	Motion   float64 `json:"motion"` // mean change between frames within a shot, 0..255
}

// Pace is where the cuts are and how long the shots last.
type Pace struct {
	Cuts     []float64 `json:"cuts"` // seconds
	Shots    []Shot    `json:"shots"`
	Mean     float64   `json:"mean"` // seconds per shot
	Median   float64   `json:"median"`
	Shortest float64   `json:"shortest"`
	Longest  float64   `json:"longest"`
}

// Shot is one stretch between cuts.
type Shot struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

// Grade is the overall color: brightness, contrast, saturation, warmth and the main colors.
type Grade struct {
	Luma       float64  `json:"luma"`       // mean brightness, 0..1
	Contrast   float64  `json:"contrast"`   // spread of brightness (std dev), 0..~0.5
	Saturation float64  `json:"saturation"` // mean HSV saturation, 0..1
	WarmHigh   float64  `json:"warm_high"`  // red minus blue in the highlights, -1..1
	WarmShadow float64  `json:"warm_shadow"`
	Palette    []Swatch `json:"palette"` // biggest share first
}

// Swatch is one main color and the share of pixels nearest to it.
type Swatch struct {
	Hex   string  `json:"hex"`
	Share float64 `json:"share"`
}

// Seam is a hard horizontal edge across the whole width, at Pos (0 top, 1 bottom), in Share of frames.
type Seam struct {
	Pos   float64 `json:"pos"`
	Share float64 `json:"share"`
}

// frame is one decoded sample: luma 0..1 and a coarse color histogram.
type frame struct {
	y    []float64
	hist [64]float64
}

// Analyze decodes the video at w×h (see Size) and measures it.
func Analyze(path string, w, h int) (Measure, error) {
	cmd := exec.Command("ffmpeg", "-v", "error", "-i", path, "-an", "-vf",
		fmt.Sprintf("fps=%d,scale=%d:%d:flags=area", sampleFPS, w, h), "-f", "rawvideo", "-pix_fmt", "rgb24", "-")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return Measure{}, err
	}
	if err := cmd.Start(); err != nil {
		return Measure{}, err
	}
	a := newAnalyzer(w, h)
	r := bufio.NewReaderSize(out, 1<<20)
	buf := make([]byte, w*h*3)
	for {
		if _, err := io.ReadFull(r, buf); err != nil {
			break
		}
		a.add(buf)
	}
	if err := cmd.Wait(); err != nil {
		return Measure{}, fmt.Errorf("ffmpeg couldn't read %s: %w", path, err)
	}
	if a.n < 2 {
		return Measure{}, fmt.Errorf("%s has fewer than two frames to measure", path)
	}
	return a.result(), nil
}

// Size is the decode size for a video of width×height: the long side longSide, both even.
func Size(width, height int) (int, int) {
	if width <= 0 || height <= 0 {
		return longSide, longSide
	}
	even := func(v float64) int { return max(2, int(math.Round(v/2))*2) }
	if width >= height {
		return longSide, even(longSide * float64(height) / float64(width))
	}
	return even(longSide * float64(width) / float64(height)), longSide
}

type analyzer struct {
	w, h, n int
	prev    *frame
	diffs   []float64 // per frame from the second: histogram distance to the one before
	moves   []float64 // per frame from the second: mean luma change to the one before
	seams   []int     // per row: frames where it is a full-width edge
	samples [][3]float64

	lumaSum, lumaSq, satSum, pixels float64
	warmHi, nHi, warmLo, nLo        float64
}

func newAnalyzer(w, h int) *analyzer {
	return &analyzer{w: w, h: h, seams: make([]int, h)}
}

func (a *analyzer) add(rgb []byte) {
	f := &frame{y: make([]float64, a.w*a.h)}
	sample := a.n%5 == 0
	for i := range f.y {
		r, g, b := float64(rgb[3*i])/255, float64(rgb[3*i+1])/255, float64(rgb[3*i+2])/255
		y := 0.2126*r + 0.7152*g + 0.0722*b
		f.y[i] = y
		f.hist[int(r*3.999)*16+int(g*3.999)*4+int(b*3.999)]++
		hi, lo := max(r, g, b), min(r, g, b)
		if hi > 0 {
			a.satSum += (hi - lo) / hi
		}
		a.lumaSum += y
		a.lumaSq += y * y
		switch {
		case y > 0.6:
			a.warmHi += r - b
			a.nHi++
		case y < 0.25 && y > 0.02:
			a.warmLo += r - b
			a.nLo++
		}
		if sample && i%3 == 0 {
			a.samples = append(a.samples, [3]float64{r, g, b})
		}
	}
	a.pixels += float64(len(f.y))
	for i := range f.hist {
		f.hist[i] /= float64(len(f.y))
	}
	a.findSeams(f.y)
	if a.prev != nil {
		var d, m float64
		for i := range f.hist {
			d += math.Abs(f.hist[i] - a.prev.hist[i])
		}
		for i := range f.y {
			m += math.Abs(f.y[i] - a.prev.y[i])
		}
		a.diffs = append(a.diffs, d)
		a.moves = append(a.moves, m/float64(len(f.y))*255)
	}
	a.prev = f
	a.n++
}

// findSeams counts rows where nearly every column changes brightness sharply from the row
// above: the line between two stacked pictures. Rows near the top and bottom edge are skipped.
func (a *analyzer) findSeams(y []float64) {
	for row := a.h * 8 / 100; row < a.h*92/100; row++ {
		sharp := 0
		for x := range a.w {
			if math.Abs(y[row*a.w+x]-y[(row-1)*a.w+x]) > 0.09 {
				sharp++
			}
		}
		if sharp*100 >= a.w*80 {
			a.seams[row]++
		}
	}
}

func (a *analyzer) result() Measure {
	m := Measure{Frames: a.n, Duration: float64(a.n) / sampleFPS}
	m.Pace = pace(a.cuts(), m.Duration)
	m.Motion = a.motion(m.Pace.Cuts)
	m.Seams = a.seamList()
	mean := a.lumaSum / a.pixels
	m.Grade = Grade{
		Luma:       mean,
		Contrast:   math.Sqrt(max(0, a.lumaSq/a.pixels-mean*mean)),
		Saturation: a.satSum / a.pixels,
		WarmHigh:   ratio(a.warmHi, a.nHi),
		WarmShadow: ratio(a.warmLo, a.nLo),
		Palette:    palette(a.samples, 6),
	}
	return m
}

func ratio(a, b float64) float64 {
	if b == 0 {
		return 0
	}
	return a / b
}

// cuts finds frames that jump away from the frame before far more than the frames around them do:
// a cut is one spike, while camera moves and animated graphics change steadily. A frame is a cut
// when its brightness change spikes (see spike), or when its colors change outright (histogram distance 0.45 or more). Two cuts
// closer than 0.3 s keep the bigger one (a flash, or a cut in the middle of a dissolve).
func (a *analyzer) cuts() []float64 {
	var at []int
	for i, m := range a.moves {
		if !spike(a.moves, i) && a.diffs[i] < 0.45 {
			continue
		}
		if len(at) > 0 && i-at[len(at)-1] < 3 {
			if m > a.moves[at[len(at)-1]] {
				at[len(at)-1] = i
			}
			continue
		}
		at = append(at, i)
	}
	cuts := make([]float64, len(at))
	for i, f := range at {
		cuts[i] = float64(f+1) / sampleFPS // moves[i] is the change into frame i+1
	}
	return cuts
}

// spike: change[i] is at least 18/255 and twice the median change in the second either side.
func spike(change []float64, i int) bool {
	if change[i] < 18 {
		return false
	}
	near := make([]float64, 0, 2*sampleFPS)
	for j := max(0, i-sampleFPS); j <= min(len(change)-1, i+sampleFPS); j++ {
		if j != i {
			near = append(near, change[j])
		}
	}
	slices.Sort(near)
	return len(near) == 0 || change[i] >= 2*near[len(near)/2]
}

func pace(cuts []float64, duration float64) Pace {
	p := Pace{Cuts: cuts}
	start := 0.0
	for _, c := range append(slices.Clone(cuts), duration) {
		if c-start > 0 {
			p.Shots = append(p.Shots, Shot{Start: start, End: c})
		}
		start = c
	}
	lengths := make([]float64, len(p.Shots))
	for i, s := range p.Shots {
		lengths[i] = s.End - s.Start
	}
	slices.Sort(lengths)
	if len(lengths) > 0 {
		p.Mean = duration / float64(len(lengths))
		p.Median = lengths[len(lengths)/2]
		p.Shortest, p.Longest = lengths[0], lengths[len(lengths)-1]
	}
	return p
}

// motion is the mean frame-to-frame change inside shots, leaving out the frames next to a cut.
func (a *analyzer) motion(cuts []float64) float64 {
	skip := map[int]bool{}
	for _, c := range cuts {
		f := int(math.Round(c*sampleFPS)) - 1
		skip[f-1], skip[f], skip[f+1] = true, true, true
	}
	var sum float64
	var n int
	for i, m := range a.moves {
		if !skip[i] {
			sum += m
			n++
		}
	}
	return ratio(sum, float64(n))
}

// seamList merges seam rows within 3% of each other and keeps those in at least 10% of frames.
func (a *analyzer) seamList() []Seam {
	var out []Seam
	for row, count := range a.seams {
		share := float64(count) / float64(a.n)
		pos := float64(row) / float64(a.h)
		if share < 0.02 {
			continue
		}
		if len(out) > 0 && pos-out[len(out)-1].Pos < 0.03 {
			last := &out[len(out)-1]
			if share > last.Share {
				last.Pos = pos
			}
			last.Share = max(last.Share, share)
			continue
		}
		out = append(out, Seam{Pos: pos, Share: share})
	}
	out = slices.DeleteFunc(out, func(s Seam) bool { return s.Share < 0.10 })
	slices.SortFunc(out, func(x, y Seam) int { return cmp.Compare(y.Share, x.Share) })
	return out
}

// palette groups the sampled pixels into k colors with k-means, started from brightness
// quantiles so the same video always gives the same swatches. Near-duplicates are merged.
func palette(px [][3]float64, k int) []Swatch {
	if len(px) == 0 {
		return nil
	}
	luma := func(c [3]float64) float64 { return 0.2126*c[0] + 0.7152*c[1] + 0.0722*c[2] }
	sorted := slices.Clone(px)
	slices.SortFunc(sorted, func(x, y [3]float64) int { return cmp.Compare(luma(x), luma(y)) })
	centers := make([][3]float64, k)
	for i := range centers {
		centers[i] = sorted[(2*i+1)*len(sorted)/(2*k)]
	}
	counts := kmeans(px, centers)
	var out []Swatch
	var kept [][3]float64
	for _, c := range order(counts) {
		share := counts[c] / float64(len(px))
		if share < 0.01 {
			continue
		}
		merged := false
		for i, prev := range kept {
			if dist(prev, centers[c]) < 0.004 { // about 6/255 per channel
				out[i].Share += share
				merged = true
				break
			}
		}
		if !merged {
			kept = append(kept, centers[c])
			out = append(out, Swatch{Hex: hex(centers[c]), Share: share})
		}
	}
	return out
}

// kmeans moves centers to the middle of the pixels nearest each, 15 rounds, and returns how many
// pixels end nearest each one.
func kmeans(px, centers [][3]float64) []float64 {
	counts := make([]float64, len(centers))
	for range 15 {
		sum := make([][3]float64, len(centers))
		clear(counts)
		for _, p := range px {
			best, bestD := 0, math.Inf(1)
			for c, ctr := range centers {
				if d := dist(p, ctr); d < bestD {
					best, bestD = c, d
				}
			}
			for j := range 3 {
				sum[best][j] += p[j]
			}
			counts[best]++
		}
		for c := range centers {
			if counts[c] > 0 {
				centers[c] = [3]float64{sum[c][0] / counts[c], sum[c][1] / counts[c], sum[c][2] / counts[c]}
			}
		}
	}
	return counts
}

func order(counts []float64) []int {
	idx := make([]int, len(counts))
	for i := range idx {
		idx[i] = i
	}
	slices.SortStableFunc(idx, func(x, y int) int { return cmp.Compare(counts[y], counts[x]) })
	return idx
}

func dist(a, b [3]float64) float64 {
	return (a[0]-b[0])*(a[0]-b[0]) + (a[1]-b[1])*(a[1]-b[1]) + (a[2]-b[2])*(a[2]-b[2])
}

func hex(c [3]float64) string {
	b := func(v float64) string {
		s := strconv.FormatInt(int64(math.Round(min(1, max(0, v))*255)), 16)
		if len(s) == 1 {
			s = "0" + s
		}
		return s
	}
	return "#" + b(c[0]) + b(c[1]) + b(c[2])
}
