package media

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

// PSNR compares the pictures of two videos frame by frame, in dB, and returns the average and the
// worst frame. Higher is closer, and identical frames score inf. It returns false when ffmpeg can't
// compare them.
func PSNR(a, b string) (float64, float64, bool) {
	out, _ := exec.Command("ffmpeg", "-nostdin", "-v", "info", "-i", a, "-i", b,
		"-lavfi", "[0:v][1:v]psnr", "-f", "null", "-").CombinedOutput()
	m := psnrLine.FindSubmatch(out)
	if m == nil {
		return 0, 0, false
	}
	average, err1 := strconv.ParseFloat(string(m[1]), 64)
	worst, err2 := strconv.ParseFloat(string(m[2]), 64)
	return average, worst, err1 == nil && err2 == nil
}

var psnrLine = regexp.MustCompile(`PSNR .* average:(\S+) min:(\S+)`)

// EncoderOptions are the settings x264 and x265 write into every video they make, like "threads=15";
// nil for other encoders. They show why two encodes of the same frames came out different.
func EncoderOptions(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	head := make([]byte, 64<<20) // the settings sit in the first frame, after the index at most
	n, _ := io.ReadFull(f, head)
	head = head[:n]
	at := bytes.Index(head, []byte("x264 - core"))
	if at < 0 {
		at = bytes.Index(head, []byte("x265 (build"))
	}
	if at < 0 {
		return nil
	}
	text := head[at:]
	if end := bytes.IndexFunc(text, func(r rune) bool { return r < ' ' || r > '~' }); end >= 0 {
		text = text[:end]
	}
	_, options, found := strings.Cut(string(text), "options: ")
	if !found {
		return nil
	}
	return strings.Fields(options)
}
