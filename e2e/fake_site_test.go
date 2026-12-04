package e2e

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// siteEnv runs v2 against the fake site at url, in a home of its own. login opens its link in the
// browser (open on the Mac, xdg-open on Linux); a stub first on PATH notes the link in opened instead.
func siteEnv(t *testing.T, url string) ([]string, string) {
	t.Helper()
	noBrowser := t.TempDir()
	opened := filepath.Join(noBrowser, "opened")
	for _, name := range []string{"open", "xdg-open"} {
		must(t, os.WriteFile(filepath.Join(noBrowser, name), []byte("#!/bin/sh\necho \"$1\" >> "+opened+"\n"), 0o755))
	}
	return append([]string{"PATH=" + noBrowser + ":" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "V2_SERVER=" + url, "V2_SITE=https://site.test"}, gitIdentity...), opened
}

// fakeSite stands in for v2.video's HTTP API, and for the signed part uploads and downloads of its
// storage.
type fakeSite struct {
	mu        sync.Mutex
	srv       *httptest.Server
	url       string
	uploads   map[string][]byte // sha256 -> bytes, completed by cli:r2Complete
	types     map[string]string // sha256 -> Content-Type cli:r2Start was given
	blobs     map[string]bool   // sha256 registered, each checked against its bytes
	pushes    []map[string]any
	approved  bool
	loggedOut bool
	parts     map[string]map[int][]byte // upload id -> its parts so far
	starts    map[string]int            // sha256 -> times cli:r2Start was called
	ids       int
	hangBig   bool                // hold every full-size part after the first open, like a push about to be killed
	hung      chan struct{}       // gets a value when a part is held
	bigParts  int                 // full-size parts stored
	etagsOf   map[string][]string // sha256 -> etags it was completed with
	comments  []map[string]any
	resolved  []any
	// For v2 clone: what cli:clone returns, and the blobs it can download.
	project      map[string]any
	cloneArgs    map[string]any
	stored       map[string][]byte // sha256 -> bytes; stored blobs come through a redirect, the rest in two parts
	completed    map[string]bool   // stored by cli:r2Complete
	redirects    int
	downloads    map[string]int
	failAfter    int    // refuse blob downloads after this many blobs, like a dropping connection
	corrupt      string // this sha256 is served with its bytes changed
	calls        []string
	argsOf       map[string][]map[string]any // function -> the arguments of each call to it
	refuse       bool                        // reply to cli:push the way the site rejects a request: {"code", "message"}
	limit        float64                     // when set, cli:whoami says the account holds 0 bytes of this many
	stray        string                      // cli:blobUrls also returns this hash, which wasn't asked for, with stored["stray"] as its bytes
	dropComplete string                      // cut the connection on this sha256's next cli:r2Complete, like Wi-Fi dropping at the end of an upload
	pollFaults   []string                    // how the next cli:whoami calls fail while login waits: "drop" the connection, "cut" the reply short, "502" from a gateway, or "503" from an overloaded server
	pollError    string                      // cli:whoami fails with this message
	revoked      bool                        // cli:whoami knows no one by the old token, as after a logout on the site; a new login clears it
	// For v2 update: what cli:latest says, and the release files (version/file -> bytes) behind /cli/.
	latest     string
	release    map[string][]byte
	tooOld     bool // refuse every call but cli:latest, as the site does a v2 below CLI_MIN
	taken      bool // refuse a new project's cli:push: the account already has one of that name
	visibility map[string]string
	people     map[string]string            // email -> role, for v2 people
	reviewed   []int                        // versions sent for review
	folders    []string                     // the account's folder names, in the order made
	filed      map[string]string            // videoId -> the folder it's in
	notOwner   bool                         // the video belongs to another account, as when signed in as someone else
	stallHead  bool                         // hold cli:head until the caller gives up, like a site that doesn't answer
	checking   int                          // refuse this many cli:merge calls the way the site does while it checks a merge just pushed
	takes      []map[string]any             // the owner's merges of the line's versions on the site: {lineN, mainN, commit, version}
	onLine     map[float64][]map[string]any // comments on the line's versions, by version
	owner      bool                         // cli:clone answers as it answers the owner, from the pushes and merges so far
	oldClone   bool                         // cli:clone doesn't know from, like a site from before it, and answers as it answers the owner
	gone       map[string]bool              // blobs storage answers 404 for, like a render the site deleted after a merge
}

const partSize = 64 << 20

// startSite starts a fake site that lives until the test ends.
func startSite(t *testing.T) *fakeSite {
	t.Helper()
	site := &fakeSite{
		uploads: map[string][]byte{}, types: map[string]string{}, blobs: map[string]bool{},
		parts: map[string]map[int][]byte{}, starts: map[string]int{}, etagsOf: map[string][]string{},
		stored: map[string][]byte{}, completed: map[string]bool{}, downloads: map[string]int{}, visibility: map[string]string{}, people: map[string]string{}, filed: map[string]string{},
		argsOf: map[string][]map[string]any{},
	}
	site.srv = httptest.NewServer(site)
	t.Cleanup(site.srv.Close)
	site.url = site.srv.URL
	return site
}

// newSite is a fake site and the env to reach it, with nobody signed in.
func newSite(t *testing.T) (*fakeSite, []string) {
	t.Helper()
	site := startSite(t)
	env, _ := siteEnv(t, site.url)
	return site, env
}

// cloneSite is a fake site and the env to reach it, signed in.
func cloneSite(t *testing.T) (*fakeSite, []string) {
	t.Helper()
	site, env := newSite(t)
	mustRun(t, t.TempDir(), env, "login")
	return site, env
}

func (f *fakeSite) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	if rest, ok := strings.CutPrefix(r.URL.Path, "/part/"); ok && r.Method == http.MethodPut {
		f.putPart(w, r, rest, body)
		return
	}
	if rest, ok := strings.CutPrefix(r.URL.Path, "/blob/"); ok {
		blob, part, inParts := strings.Cut(rest, "/")
		if !inParts {
			f.redirects++
			http.Redirect(w, r, f.url+"/storage/"+blob, http.StatusFound)
			return
		}
		f.download(w, blob, part == "0", func(b []byte) []byte {
			if part == "0" {
				return b[:len(b)/2]
			}
			return b[len(b)/2:]
		})
		return
	}
	if file, ok := strings.CutPrefix(r.URL.Path, "/cli/"); ok {
		http.Redirect(w, r, f.url+"/storage-cli/"+file, http.StatusFound)
		return
	}
	if file, ok := strings.CutPrefix(r.URL.Path, "/storage-cli/"); ok {
		if b, ok := f.release[file]; ok {
			_, _ = w.Write(b)
			return
		}
		http.NotFound(w, r)
		return
	}
	if blob, ok := strings.CutPrefix(r.URL.Path, "/storage/"); ok {
		f.download(w, blob, true, func(b []byte) []byte { return b })
		return
	}
	var req struct {
		Path string         `json:"path"`
		Args map[string]any `json:"args"`
	}
	_ = json.Unmarshal(body, &req) // a bad body leaves no version, which is refused below
	f.calls = append(f.calls, req.Path)
	f.argsOf[req.Path] = append(f.argsOf[req.Path], req.Args)
	if req.Path == "cli:head" && f.stallHead {
		f.mu.Unlock()
		<-r.Context().Done()
		f.mu.Lock()
		return
	}
	v, _ := req.Args["version"].(string)
	if v == "" {
		http.Error(w, req.Path+" was called without the CLI's version", http.StatusBadRequest)
		return
	}
	if f.tooOld && req.Path != "cli:latest" {
		refuse(w, "This v2 ("+v+") is too old for v2.video. Update with: curl -fsSL https://v2.video/install.sh | sh")
		return
	}
	f.call(w, req.Path, req.Args)
}

// serve registers bytes as a blob on the fake site and returns their hash.
func (f *fakeSite) serve(b []byte) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stored[sum(b)] = b
	return sum(b)
}

// putPart stores one part of an upload.
func (f *fakeSite) putPart(w http.ResponseWriter, r *http.Request, rest string, body []byte) {
	id, n, _ := strings.Cut(rest, "/")
	number, _ := strconv.Atoi(n)
	if f.parts[id] == nil {
		http.Error(w, "NoSuchUpload", http.StatusNotFound)
		return
	}
	if len(body) == partSize && f.hangBig && f.bigParts > 0 {
		f.mu.Unlock()
		f.hung <- struct{}{}
		<-r.Context().Done()
		f.mu.Lock()
		return
	}
	if len(body) == partSize {
		f.bigParts++
	}
	f.parts[id][number] = body
	w.Header().Set("ETag", etag(body))
}

func etag(part []byte) string {
	return fmt.Sprintf("%q", sum(part)[:32])
}

// send writes v as the JSON answer.
func send(w http.ResponseWriter, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	_, _ = w.Write(append(b, '\n'))
}

// reply answers a call with its value.
func reply(w http.ResponseWriter, v any) {
	send(w, map[string]any{"status": "success", "value": v})
}

// refuse answers a call the way a function's thrown error does: the message is in errorData.
func refuse(w http.ResponseWriter, msg string) {
	send(w, map[string]any{"status": "error", "errorMessage": "Server Error", "errorData": msg})
}

// drop cuts the connection without an answer.
func drop(w http.ResponseWriter) {
	if conn, _, err := w.(http.Hijacker).Hijack(); err == nil {
		_ = conn.Close()
	}
}

// call runs the site function fn.
func (f *fakeSite) call(w http.ResponseWriter, fn string, args map[string]any) {
	switch fn {
	case "cli:latest":
		reply(w, map[string]string{"latest": f.latest, "min": "v0.8.0"})
	case "cli:startLogin":
		f.approved = true // the user approves in the browser right away
		f.revoked = false
		reply(w, map[string]string{"code": "ABCD-2345", "url": "/cli/ABCD-2345"})
	case "cli:whoami":
		f.whoami(w)
	case "cli:missingBlobs":
		if len(args["hashes"].([]any)) > 200 {
			send(w, map[string]any{"status": "error", "errorMessage": "Too many reads in a single function execution"})
			return
		}
		missing := []string{}
		for _, h := range args["hashes"].([]any) {
			if !f.blobs[h.(string)] {
				missing = append(missing, h.(string))
			}
		}
		reply(w, missing)
	case "cli:r2Start":
		sha := args["sha256"].(string)
		f.ids++
		id := fmt.Sprintf("u%d", f.ids)
		f.parts[id] = map[int][]byte{}
		f.starts[sha]++
		f.types[sha] = args["contentType"].(string)
		reply(w, map[string]string{"uploadId": id})
	case "cli:r2Parts":
		urls := []string{}
		for _, n := range args["parts"].([]any) {
			urls = append(urls, fmt.Sprintf("%s/part/%s/%g", f.url, args["uploadId"], n))
		}
		reply(w, map[string]any{"urls": urls})
	case "cli:r2Complete":
		f.r2Complete(w, args)
	case "cli:comments":
		reply(w, f.comments)
	case "cli:resolveComments":
		f.resolved = append(f.resolved, args["done"].([]any)...)
		reply(w, nil)
	case "cli:lines":
		f.lines(w)
	case "cli:head":
		reply(w, f.head())
	case "cli:merge":
		if f.checking > 0 {
			f.checking--
			refuse(w, "v2.video is still checking Alice's newest version. Try again in a moment.")
		} else if merged, refusal := f.merge(args["user"].(string), args["n"].(float64)); refusal != "" {
			refuse(w, refusal)
		} else {
			reply(w, merged)
		}
	case "cli:clone":
		f.cloneArgs = args
		if id, byID := args["videoId"]; byID && id != f.project["videoId"] {
			refuse(w, "That project doesn't exist or you can't read it.")
			return
		}
		line, isLine := f.project["line"].(map[string]any)
		fork, _ := f.lineVersions()
		switch {
		case args["from"] != nil && f.oldClone:
			reply(w, f.ownerView())
		case args["from"] == "alice" && fork > 0:
			view := f.lineView(fork)
			view["readOnly"] = true
			reply(w, view)
		case args["from"] != nil:
			refuse(w, fmt.Sprintf("%v has no versions of this video.", args["from"]))
		case f.owner:
			reply(w, f.ownerView())
		case isLine && args["lines"] != true:
			refuse(w, "You're a collaborator on this video. Update v2 to clone it and push your own versions to it.")
		case isLine && fork == 0: // no line yet: the site offers one from the owner's newest
			reply(w, f.lineView(max(line["fork"].(float64), float64(len(f.ownerVersions())))))
		case isLine:
			reply(w, f.lineView(fork))
		default:
			reply(w, f.project)
		}
	case "cli:blobUrls":
		f.blobURLs(w, args)
	case "cli:shareBlobs":
		reply(w, nil)
	case "cli:setVisibility":
		id, want := args["videoId"].(string), args["visibility"].(string)
		before := f.visibility[id]
		if before == "" {
			before = "private"
		}
		f.visibility[id] = want
		reply(w, map[string]any{"changed": before != want, "url": "/v/demo"})
	case "cli:people", "cli:addPeople", "cli:removePeople", "cli:sendForReview":
		f.peopleCall(w, fn, args)
	case "cli:folders":
		f.listFolders(w, args)
	case "cli:moveToFolder":
		f.moveToFolder(w, args)
	case "cli:logout":
		f.loggedOut = true
		reply(w, nil)
	case "cli:push":
		f.push(w, args)
	default:
		http.Error(w, fn, http.StatusNotFound)
	}
}

func (f *fakeSite) whoami(w http.ResponseWriter) {
	if len(f.pollFaults) > 0 {
		fault := f.pollFaults[0]
		f.pollFaults = f.pollFaults[1:]
		switch fault {
		case "502":
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusBadGateway)
			_, _ = io.WriteString(w, "<html><body>502 Bad Gateway</body></html>")
			return
		case "503":
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, `{"code":"ServiceUnavailable","message":"Service temporarily unavailable"}`)
			return
		case "cut":
			w.Header().Set("Content-Length", "200")
			_, _ = io.WriteString(w, `{"status":"succ`)
			w.(http.Flusher).Flush()
		}
		drop(w)
		return
	}
	if f.pollError != "" {
		refuse(w, f.pollError)
		return
	}
	if f.revoked {
		reply(w, nil)
		return
	}
	who := map[string]any{"name": "Alice", "email": "a@example.com"}
	if f.limit > 0 {
		who["storedBytes"], who["limitBytes"] = 0.0, f.limit
	}
	reply(w, who)
}

func (f *fakeSite) r2Complete(w http.ResponseWriter, args map[string]any) {
	if f.dropComplete == args["sha256"] {
		f.dropComplete = ""
		drop(w)
		return
	}
	id, sha := args["uploadId"].(string), args["sha256"].(string)
	var all []byte
	for i, e := range args["etags"].([]any) {
		part := f.parts[id][i+1]
		if e != etag(part) {
			refuse(w, fmt.Sprintf("part %d's etag doesn't match", i+1))
			return
		}
		all = append(all, part...)
	}
	if got := sum(all); got != sha || float64(len(all)) != args["size"] {
		refuse(w, "bytes don't match "+got)
		return
	}
	delete(f.parts, id)
	f.blobs[sha] = true
	f.uploads[sha] = all
	f.stored[sha], f.completed[sha] = all, true
	for _, e := range args["etags"].([]any) {
		f.etagsOf[sha] = append(f.etagsOf[sha], e.(string))
	}
	reply(w, nil)
}

func (f *fakeSite) blobURLs(w http.ResponseWriter, args map[string]any) {
	found := []map[string]any{}
	for _, h := range args["hashes"].([]any) {
		urls := []string{f.url + "/blob/" + h.(string) + "/0", f.url + "/blob/" + h.(string) + "/1"}
		if f.completed[h.(string)] {
			urls = []string{f.url + "/blob/" + h.(string)}
		}
		if data, ok := f.stored[h.(string)]; ok {
			found = append(found, map[string]any{"sha256": h, "size": len(data), "urls": urls})
		}
	}
	if f.stray != "" {
		found = append(found, map[string]any{"sha256": f.stray, "size": len(f.stored["stray"]), "urls": []string{f.url + "/blob/stray/0", f.url + "/blob/stray/1"}})
	}
	reply(w, found)
}

func (f *fakeSite) push(w http.ResponseWriter, args map[string]any) {
	if f.refuse {
		w.WriteHeader(http.StatusBadRequest)
		send(w, map[string]string{"code": "BadJsonBody", "message": "the request was too large"})
		return
	}
	if f.taken && args["videoId"] == nil {
		refuse(w, fmt.Sprintf("You already have a project called %q: /alice/demo\nNothing was pushed.", args["title"]))
		return
	}
	for _, ver := range args["versions"].([]any) {
		ver := ver.(map[string]any)
		hashes := []any{}
		if ready, ok := ver["ready"].(map[string]any); ok {
			hashes = append(hashes, ready["bundle"], ready["proof"], ready["parentProof"])
		}
		// Like the site, a version it has stays as it is and needs none of its files again.
		if f.has(args["line"] != nil, ver) {
			ver = map[string]any{"n": ver["n"], "files": []any{}}
		}
		hashes = append(hashes, ver["bundle"], ver["poster"], ver["preview"], ver["proof"])
		for _, file := range ver["files"].([]any) {
			hashes = append(hashes, file.(map[string]any)["sha256"])
		}
		for _, h := range hashes {
			if h, _ := h.(string); h != "" && !f.blobs[h] {
				refuse(w, fmt.Sprintf("V%v needs blobs you haven't uploaded: %s", ver["n"], h))
				return
			}
		}
	}
	pushed := f.newOnLine(args["versions"].([]any), args["line"] != nil)
	if args["line"] != nil {
		if n := f.otherCommit(args["versions"].([]any)); n != "" {
			refuse(w, "Your version "+n+" on v2.video was pushed from another folder of yours, so nothing was pushed. Run `v2 catchup` to bring it in, then save and push again.")
			return
		}
	}
	f.pushes = append(f.pushes, args)
	reply(w, map[string]any{"videoId": "vid1", "url": "/v/demo", "pushed": pushed})
}

// has says whether an earlier push, to the line or to the owner's versions as line says, sent ver.
func (f *fakeSite) has(line bool, ver map[string]any) bool {
	for _, push := range f.pushes {
		if (push["line"] != nil) != line {
			continue
		}
		for _, v := range push["versions"].([]any) {
			if v := v.(map[string]any); v["n"] == ver["n"] && v["commit"] == ver["commit"] {
				return true
			}
		}
	}
	return false
}

// lineVersions is the fork and the versions, numbered from 1, of the line that line pushes made, by
// number, each as its last push sent it.
func (f *fakeSite) lineVersions() (float64, []any) {
	var fork float64
	byN := map[float64]any{}
	for _, push := range f.pushes {
		line, ok := push["line"].(map[string]any)
		if !ok {
			continue
		}
		fork = line["fork"].(float64)
		for _, v := range push["versions"].([]any) {
			byN[v.(map[string]any)["n"].(float64)] = v
		}
	}
	versions := make([]any, 0, len(byN))
	for _, n := range slices.Sorted(maps.Keys(byN)) {
		versions = append(versions, byN[n])
	}
	return fork, versions
}

// lines answers cli:lines like the site: the line, the owner's version its newest holds, the merge it
// makes, the owner's merges of it, and its versions with their comments.
func (f *fakeSite) lines(w http.ResponseWriter) {
	fork, pushed := f.lineVersions()
	if len(pushed) == 0 {
		reply(w, []any{})
		return
	}
	versions := cloneShaped(pushed)
	for _, v := range versions {
		v["comments"] = f.onLine[v["n"].(float64)]
	}
	takes := []map[string]any{}
	for _, take := range f.takes {
		takes = append(takes, map[string]any{"lineN": take["lineN"], "mainN": take["mainN"], "at": 0.0})
	}
	newest := lastOf(pushed)
	reply(w, []any{map[string]any{"user": "alice", "by": "Alice", "fork": fork, "base": newest["base"], "ready": newest["ready"], "takes": takes, "versions": versions}})
}

// ownerVersions is the owner's versions as cli:clone answers them: the owner's last push, then the
// merges made on the site since.
func (f *fakeSite) ownerVersions() []map[string]any {
	var versions []map[string]any
	for _, push := range f.pushes {
		if push["line"] == nil {
			versions = cloneShaped(push["versions"])
		}
	}
	for _, take := range f.takes {
		if v, ok := take["version"].(map[string]any); ok && take["mainN"].(float64) > float64(len(versions)) {
			versions = append(versions, v)
		}
	}
	return versions
}

// ownerView is what cli:clone answers the owner.
func (f *fakeSite) ownerView() map[string]any {
	versions := f.ownerVersions()
	return map[string]any{"videoId": "vid1", "mine": true, "owner": "alice", "slug": "demo", "latestN": float64(len(versions)), "versions": versions}
}

// lineView is what cli:clone answers someone added to the video whose line starts after the owner's
// fork: the owner's versions up to it, then their own numbered from 1, and the owner's after it as ahead.
func (f *fakeSite) lineView(fork float64) map[string]any {
	view := maps.Clone(f.project)
	owner := f.ownerVersions()
	_, line := f.lineVersions()
	view["versions"] = append(owner[:int(fork):int(fork)], cloneShaped(line)...)
	view["ahead"] = owner[int(fork):]
	view["line"] = map[string]any{"fork": fork}
	view["latestN"] = float64(len(line))
	return view
}

// head is cli:head's answer: the owner's newest version, the last merge's or else the newest of the
// owner's push and the project clone serves the owner.
func (f *fakeSite) head() map[string]any {
	newest := map[string]any{"n": 0.0, "commit": ""}
	candidates := []map[string]any{lastOf(f.ownerVersions())}
	if f.project["mine"] == true {
		candidates = append(candidates, lastOf(f.project["versions"]))
	}
	for _, take := range f.takes {
		candidates = append(candidates, map[string]any{"n": take["mainN"], "commit": take["commit"]})
	}
	for _, c := range candidates {
		if c != nil && c["n"].(float64) > newest["n"].(float64) {
			newest = map[string]any{"n": c["n"], "commit": c["commit"]}
		}
	}
	return newest
}

// merge does what the site's merge of someone's version does: it refuses a version that isn't their
// newest, or doesn't hold the owner's newest, and otherwise makes the merge it carries the owner's next
// version. A refusal is the site's message.
func (f *fakeSite) merge(user string, n float64) (map[string]any, string) {
	_, pushed := f.lineVersions()
	if user != "alice" || len(pushed) == 0 {
		return nil, user + " has no versions of this video."
	}
	if len(f.takes) > 0 && f.takes[len(f.takes)-1]["lineN"] == n {
		return map[string]any{"n": f.takes[len(f.takes)-1]["mainN"], "already": true, "url": "/v/demo"}, ""
	}
	newest, head := lastOf(pushed), f.head()["n"].(float64)
	ready, _ := newest["ready"].(map[string]any)
	switch {
	case newest["n"] != n:
		return nil, "Alice pushed a newer version since you looked. Review it first."
	case newest["base"] != head:
		return nil, fmt.Sprintf("Alice's V%v was made from V%v and needs to catch up.", n, newest["base"])
	case ready == nil:
		return nil, fmt.Sprintf("Alice's V%v has no merge ready.", n)
	}
	merged := cloneShaped([]any{newest})[0]
	merged["n"], merged["commit"], merged["bundle"] = head+1, ready["commit"], ready["bundle"]
	delete(merged, "ready")
	delete(merged, "base")
	f.takes = append(f.takes, map[string]any{"lineN": n, "mainN": head + 1, "commit": ready["commit"], "version": merged})
	return map[string]any{"n": head + 1, "already": false, "url": "/v/demo"}, ""
}

// undoMerge does what the owner's Undo merge on the site does: the newest version, merged from the
// line, is gone again, and the line's version can be merged again.
func (f *fakeSite) undoMerge() {
	f.takes = f.takes[:len(f.takes)-1]
}

// lastOf is the last of a list of versions, as a test or a push wrote it.
func lastOf(versions any) map[string]any {
	switch vs := versions.(type) {
	case []map[string]any:
		if len(vs) > 0 {
			return vs[len(vs)-1]
		}
	case []any:
		if len(vs) > 0 {
			last, _ := vs[len(vs)-1].(map[string]any)
			return last
		}
	}
	return nil
}

// otherCommit is the number of a line version an earlier line push sent as another commit, or "".
func (f *fakeSite) otherCommit(versions []any) string {
	_, pushed := f.lineVersions()
	for _, v := range versions {
		v := v.(map[string]any)
		for _, was := range pushed {
			if was := was.(map[string]any); was["n"] == v["n"] && was["commit"] != v["commit"] {
				return fmt.Sprint(v["n"])
			}
		}
	}
	return ""
}

// newOnLine is the numbers of a push's versions that no earlier push of the same kind (a line's, or
// the owner's) sent, as the site answers them.
func (f *fakeSite) newOnLine(versions []any, line bool) []json.Number {
	sent := map[string]bool{}
	for _, push := range f.pushes {
		if (push["line"] != nil) != line {
			continue
		}
		for _, v := range push["versions"].([]any) {
			sent[fmt.Sprint(v.(map[string]any)["n"], v.(map[string]any)["commit"])] = true
		}
	}
	pushed := []json.Number{}
	for _, v := range versions {
		v := v.(map[string]any)
		if !sent[fmt.Sprint(v["n"], v["commit"])] {
			pushed = append(pushed, whole(int(v["n"].(float64))))
		}
	}
	return pushed
}

// download serves a stored blob, or the piece of it that cut picks; first is the request that starts it.
func (f *fakeSite) download(w http.ResponseWriter, blob string, first bool, cut func([]byte) []byte) {
	if f.gone[blob] {
		http.Error(w, "NoSuchKey", http.StatusNotFound)
		return
	}
	data, begun := f.stored[blob], f.downloads[blob] > 0
	if first && !begun && f.failAfter > 0 && len(f.downloads) >= f.failAfter {
		http.Error(w, "bad gateway", http.StatusBadGateway)
		return
	}
	if blob == f.corrupt {
		data = append([]byte{data[0] ^ 1}, data[1:]...)
	}
	if first {
		f.downloads[blob]++
	}
	_, _ = w.Write(cut(data))
}

// peopleCall answers the calls behind v2 people and v2 review, like the site: emails lowercased, one role each.
func (f *fakeSite) peopleCall(w http.ResponseWriter, fn string, args map[string]any) {
	emails := []string{}
	if list, ok := args["emails"].([]any); ok {
		for _, e := range list {
			emails = append(emails, strings.ToLower(strings.TrimSpace(e.(string))))
		}
	}
	switch fn {
	case "cli:people":
		people := make([]map[string]string, 0, len(f.people))
		for email, role := range f.people {
			people = append(people, map[string]string{"email": email, "role": role})
		}
		reviewed := make([]json.Number, len(f.reviewed))
		for i, n := range f.reviewed {
			reviewed[i] = whole(n)
		}
		reply(w, map[string]any{"people": people, "reviewed": reviewed, "url": "/v/demo"})
	case "cli:addPeople":
		results := []map[string]string{}
		for _, e := range emails {
			if !strings.Contains(e, "@") {
				refuse(w, `"`+e+`" isn't an email address.`)
				return
			}
			result := "added"
			if had, ok := f.people[e]; ok && had == args["role"] {
				result = "same"
			} else if ok {
				result = "changed"
			}
			f.people[e] = args["role"].(string)
			results = append(results, map[string]string{"email": e, "result": result})
		}
		reply(w, map[string]any{"results": results, "url": "/v/demo"})
	case "cli:removePeople":
		results := []map[string]any{}
		for _, e := range emails {
			_, had := f.people[e]
			delete(f.people, e)
			results = append(results, map[string]any{"email": e, "removed": had, "public": f.visibility[args["videoId"].(string)] == "public"})
		}
		reply(w, results)
	case "cli:sendForReview":
		f.sendForReview(w, args)
	}
}

func (f *fakeSite) sendForReview(w http.ResponseWriter, args map[string]any) {
	latest := 0
	for _, push := range f.pushes {
		for _, v := range push["versions"].([]any) {
			latest = max(latest, int(v.(map[string]any)["n"].(float64)))
		}
	}
	n := latest
	if want, ok := args["n"].(float64); ok {
		n = int(want)
	}
	if n == 0 || n > latest {
		refuse(w, fmt.Sprintf("V%d isn't on v2.video. Run `v2 push` first.", n))
		return
	}
	already := false
	for _, r := range f.reviewed {
		already = already || r == n
	}
	if !already {
		f.reviewed = append(f.reviewed, n)
	}
	clients := 0
	for _, role := range f.people {
		if role == "client" {
			clients++
		}
	}
	reply(w, map[string]any{"n": whole(n), "already": already, "clients": whole(clients), "url": fmt.Sprintf("/v/demo/%d", n)})
}

// whole writes n the way the site does: 1.0, not 1.
func whole(n int) json.Number {
	return json.Number(strconv.Itoa(n) + ".0")
}

func (f *fakeSite) listFolders(w http.ResponseWriter, args map[string]any) {
	folders := make([]map[string]any, 0, len(f.folders))
	for _, name := range f.folders {
		n := 0
		for _, in := range f.filed {
			if in == name {
				n++
			}
		}
		folders = append(folders, map[string]any{"name": name, "count": n})
	}
	var current any
	if id, ok := args["videoId"].(string); ok && f.filed[id] != "" {
		current = f.filed[id]
	}
	reply(w, map[string]any{"folders": folders, "current": current})
}

// moveToFolder matches a name the way the site does: trimmed, ignoring case.
func (f *fakeSite) moveToFolder(w http.ResponseWriter, args map[string]any) {
	if f.notOwner {
		refuse(w, "That project doesn't exist or you can't read it.")
		return
	}
	id := args["videoId"].(string)
	before, to, created := f.filed[id], "", false
	if name, ok := args["folder"].(string); ok {
		name = strings.TrimSpace(name)
		if name == "" {
			refuse(w, "Give the folder a name.")
			return
		}
		for _, have := range f.folders {
			if strings.EqualFold(have, name) {
				to = have
			}
		}
		if to == "" {
			to, created = name, true
			f.folders = append(f.folders, name)
		}
	}
	if to == "" {
		delete(f.filed, id)
	} else {
		f.filed[id] = to
	}
	var folder any
	if to != "" {
		folder = to
	}
	reply(w, map[string]any{"folder": folder, "created": created, "changed": before != to, "url": "/v/demo"})
}
