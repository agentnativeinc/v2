package e2e

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Exercise the embedded page without requiring a browser on machines running only the CLI tests.
func TestDiffReviewKeys(t *testing.T) {
	browser := ""
	for _, name := range []string{"google-chrome", "chromium", "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"} {
		if path, err := exec.LookPath(name); err == nil {
			browser = path
			break
		}
	}
	if browser == "" {
		t.Skip("Chrome or Chromium is needed for the player test")
	}
	proj := t.TempDir()
	newProject(t, proj)
	put(t, proj, ".v2/config.json", `{"render":"out/final.mp4"}`)
	ffmpegRender(t, filepath.Join(proj, "out/final.mp4"), "color=c=red:size=160x90", "-vf", "tpad=stop_duration=12")
	save(t, proj, "-m", "first", "--change", "red frame")

	// Append the test to the actual page. All assets, APIs and media still come from v2 diff.
	target, err := url.Parse(serveDiff(t, proj))
	must(t, err)
	page := get(t, target.String(), "", http.StatusOK)
	proxy := httputil.NewSingleHostReverseProxy(target)
	result := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/result" {
			result <- r.URL.RawQuery
			return
		}
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(strings.Replace(page, "</body>", reviewKeys+"</body>", 1)))
			return
		}
		proxy.ServeHTTP(w, r)
	}))
	defer server.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, browser, "--headless", "--no-first-run", "--use-mock-keychain", "--disable-gpu", "--disable-background-networking",
		"--user-data-dir="+t.TempDir(), "--autoplay-policy=no-user-gesture-required", server.URL+"/#v1")
	must(t, cmd.Start())
	defer func() {
		_ = cmd.Process.Signal(os.Interrupt)
		_ = cmd.Wait()
	}()
	select {
	case failure := <-result:
		if failure != "" {
			t.Errorf("review shortcut failed: %s", failure)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for the review player")
	}
}

const reviewKeys = `<script>
const check = setInterval(() => {
  const video = document.querySelector("video");
  const field = document.querySelector("form input");
  if (!field || !video || !video.readyState) return;
  clearInterval(check);
  const key = (key, options) => document.activeElement.dispatchEvent(
    new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true, ...options })
  );
  function test() {
    key("l");
    if (video.currentTime !== 5) return "forward";
    key("j");
    if (video.currentTime !== 0) return "back";
    key("l", { ctrlKey: true });
    key("l", { shiftKey: true });
    key("k", { isComposing: true });
    if (video.currentTime !== 0 || !video.paused) return "modifiers";
    key("k");
    if (video.paused) return "play";
    key("k");
    if (!video.paused) return "pause";
    key("l");
    key("k");
    const at = video.currentTime;
    if (key("c") || !video.paused || video.currentTime !== at || document.activeElement !== field) return "comment";
    for (const letter of "jklc") if (!key(letter)) return "typing";
    return "";
  }
  fetch("/result?" + test());
}, 50);
</script>`
