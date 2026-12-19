package main

// The versions page's comment routes: list, add, tick and delete comments.
// One lock in this process; a save writing comments at the same moment can lose a page edit.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

func fail(w http.ResponseWriter, err error, status int) {
	http.Error(w, err.Error(), status)
}

func sendJSON(w http.ResponseWriter, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		fail(w, err, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(append(b, '\n'))
}

func (s *diffServer) listComments(w http.ResponseWriter, _ *http.Request) {
	cs, err := readComments(s.dir)
	if err != nil {
		fail(w, err, http.StatusInternalServerError)
		return
	}
	sendJSON(w, slices.DeleteFunc(append([]comment{}, cs...), func(c comment) bool { return !c.on(s.branch) }))
}

// addComment takes a form: version, at, text, and optionally a drawing (PNG) and image attachment.
func (s *diffServer) addComment(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 32<<20)
	if err := r.ParseMultipartForm(32 << 20); err != nil { //nolint:gosec // G120: the body is capped by MaxBytesReader just above
		fail(w, err, http.StatusBadRequest)
		return
	}
	at, err := strconv.ParseFloat(r.FormValue("at"), 64)
	text := strings.TrimSpace(r.FormValue("text"))
	if err != nil || text == "" || !versionTag.MatchString(r.FormValue("version")) {
		fail(w, errors.New("a comment needs a version, a time and some text"), http.StatusBadRequest)
		return
	}
	var drawing []byte
	if f, _, err := r.FormFile("drawing"); err == nil {
		drawing, err = io.ReadAll(f)
		_ = f.Close()
		if err != nil {
			fail(w, err, http.StatusBadRequest)
			return
		}
	}
	var attachment []byte
	attachmentExt := ""
	if f, _, err := r.FormFile("attachment"); err == nil {
		attachment, attachmentExt, err = readAttachment(f)
		_ = f.Close()
		if err != nil {
			fail(w, err, http.StatusBadRequest)
			return
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	c := comment{Version: r.FormValue("version"), At: at, Text: text}
	if s.branch != "main" {
		c.Branch = s.branch
	}
	c, err = addComment(s.dir, c, drawing, attachment, attachmentExt)
	if err != nil {
		fail(w, err, http.StatusInternalServerError)
		return
	}
	sendJSON(w, c)
}

const maxCommentAttachment = 10 << 20

// readAttachment accepts the image formats browsers can preview reliably and gives each
// upload a server-controlled extension. The multipart body is capped separately above.
func readAttachment(r io.Reader) ([]byte, string, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxCommentAttachment+1))
	if err != nil {
		return nil, "", err
	}
	if len(b) > maxCommentAttachment {
		return nil, "", fmt.Errorf("image attachments must be %d MB or smaller", maxCommentAttachment>>20)
	}
	switch http.DetectContentType(b) {
	case "image/png":
		return b, ".png", nil
	case "image/jpeg":
		return b, ".jpg", nil
	case "image/gif":
		return b, ".gif", nil
	case "image/webp":
		return b, ".webp", nil
	}
	// net/http's content sniffer does not identify WebP on every Go version.
	if len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP" {
		return b, ".webp", nil
	}
	return nil, "", errors.New("image attachments must be PNG, JPEG, GIF or WebP files")
}

// editComment marks a comment done, reopens it or deletes it. Ticking done on the page marks it
// "you"; unticking reopens it.
func (s *diffServer) editComment(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cs, err := readComments(s.dir)
	if err != nil {
		fail(w, err, http.StatusInternalServerError)
		return
	}
	i := commentIndex(cs, r.PathValue("id"))
	if i < 0 {
		http.NotFound(w, r)
		return
	}
	switch r.PathValue("action") {
	case "done":
		cs[i].DoneIn = "you"
	case "reopen":
		cs[i].DoneIn = ""
	case "delete":
		removeDrawing(s.dir, cs[i])
		removeAttachment(s.dir, cs[i])
		cs = slices.Delete(cs, i, i+1)
	default:
		http.NotFound(w, r)
		return
	}
	if err := writeComments(s.dir, cs); err != nil {
		fail(w, err, http.StatusInternalServerError)
		return
	}
	sendJSON(w, slices.DeleteFunc(append([]comment{}, cs...), func(c comment) bool { return !c.on(s.branch) }))
}

func (s *diffServer) drawing(w http.ResponseWriter, r *http.Request) {
	http.ServeFile(w, r, filepath.Join(commentsDir(s.dir), filepath.Base(r.PathValue("file"))))
}
