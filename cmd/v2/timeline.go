package main

// The optional timeline sidecar is the machine-readable editorial layer. It is deliberately
// smaller than a full NLE format: v2 can validate and compare it without adopting a renderer.

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/agentnativeinc/v2/internal/gitx"
	"github.com/agentnativeinc/v2/internal/walk"
)

const timelineFile = ".v2/timeline.json"

const minInt64 = -1 << 63

var errTimelineAbsent = errors.New("timeline sidecar is absent")

type rationalTime struct {
	Numerator   int64 `json:"numerator"`
	Denominator int64 `json:"denominator"`
}

type timelineRange struct {
	Start    rationalTime `json:"start"`
	Duration rationalTime `json:"duration"`
}

type timeline struct {
	Schema   string           `json:"schema"`
	Timebase rationalTime     `json:"timebase"`
	Tracks   []timelineTrack  `json:"tracks"`
	Markers  []timelineMarker `json:"markers,omitempty"`
}

type timelineTrack struct {
	ID    string         `json:"id"`
	Kind  string         `json:"kind"`
	Name  string         `json:"name,omitempty"`
	Items []timelineItem `json:"items"`
}

type timelineItem struct {
	ID            string        `json:"id"`
	Asset         string        `json:"asset"`
	Kind          string        `json:"kind,omitempty"`
	Name          string        `json:"name,omitempty"`
	TimelineRange timelineRange `json:"timeline_range"`
	SourceRange   timelineRange `json:"source_range"`
}

type timelineMarker struct {
	ID   string       `json:"id"`
	At   rationalTime `json:"at"`
	Name string       `json:"name,omitempty"`
}

type timelineChange struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Detail string `json:"detail"`
}

type timelineItemRef struct {
	TrackID string
	Item    timelineItem
}

func readTimeline(dir string) (*timeline, error) {
	return readTimelineFile(dir, true)
}

func readOptionalTimeline(dir string) (*timeline, error) {
	t, err := readTimeline(dir)
	if errors.Is(err, errTimelineAbsent) {
		return nil, nil //nolint:nilnil // an absent optional sidecar is a successful no-timeline result.
	}
	return t, err
}

// readTimelineReadOnly validates the sidecar without changing the working tree. It is used by
// diagnostics such as `v2 doctor`; saving is the operation that canonicalizes the file.
func readTimelineReadOnly(dir string) (*timeline, error) {
	return readTimelineFile(dir, false)
}

func readTimelineFile(dir string, canonicalize bool) (*timeline, error) {
	b, err := os.ReadFile(filepath.Join(dir, timelineFile))
	if os.IsNotExist(err) {
		return nil, errTimelineAbsent
	}
	if err != nil {
		return nil, err
	}
	t, err := decodeTimeline(b)
	if err != nil {
		return nil, fmt.Errorf("%s is not valid JSON: %w", timelineFile, err)
	}
	if err := normalizeTimeline(&t); err != nil {
		return nil, fmt.Errorf("%s is invalid: %w", timelineFile, err)
	}
	canonical, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return nil, err
	}
	canonical = append(canonical, '\n')
	if canonicalize && !bytes.Equal(bytes.TrimSpace(b), bytes.TrimSpace(canonical)) {
		if err := walk.WriteFile(filepath.Join(dir, timelineFile), canonical); err != nil {
			return nil, fmt.Errorf("canonicalize %s: %w", timelineFile, err)
		}
	}
	return &t, nil
}

func timelineAt(dir, rev string) (*timeline, error) {
	out, err := gitx.Run(dir, "show", rev+":"+timelineFile)
	if err != nil {
		message := err.Error()
		if strings.Contains(message, "path '"+timelineFile+"' does not exist") || strings.Contains(message, "does not exist") || strings.Contains(message, "exists on disk, but not") {
			return nil, errTimelineAbsent
		}
		return nil, err
	}
	t, err := decodeTimeline([]byte(out))
	if err != nil {
		return nil, fmt.Errorf("%s: bad %s: %w", rev, timelineFile, err)
	}
	if err := normalizeTimeline(&t); err != nil {
		return nil, fmt.Errorf("%s: invalid %s: %w", rev, timelineFile, err)
	}
	return &t, nil
}

// decodeTimeline rejects unknown fields so a newer or misspelled field cannot be silently
// discarded when save canonicalizes the sidecar. The schema version is the compatibility boundary.
func decodeTimeline(b []byte) (timeline, error) {
	var t timeline
	decoder := json.NewDecoder(bytes.NewReader(b))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&t); err != nil {
		return timeline{}, err
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		if err == nil {
			return timeline{}, errors.New("multiple JSON values")
		}
		return timeline{}, err
	}
	return t, nil
}

func normalizeTimeline(t *timeline) error {
	if t.Schema != "v2.timeline/1" {
		return fmt.Errorf("unsupported schema %q (want v2.timeline/1)", t.Schema)
	}
	var err error
	if t.Timebase, err = normalizeRational(t.Timebase); err != nil || t.Timebase.Numerator <= 0 {
		if err == nil {
			err = errors.New("timebase numerator must be positive")
		}
		return fmt.Errorf("timebase: %w", err)
	}
	if t.Tracks == nil {
		t.Tracks = []timelineTrack{}
	}
	if err := validateTimelineIDs(t); err != nil {
		return err
	}
	for ti := range t.Tracks {
		track := &t.Tracks[ti]
		if track.Items == nil {
			track.Items = []timelineItem{}
		}
		for ii := range track.Items {
			item := &track.Items[ii]
			if item.TimelineRange, err = normalizeRange(item.TimelineRange); err != nil {
				return fmt.Errorf("track %s item %s timeline_range: %w", track.ID, item.ID, err)
			}
			if item.SourceRange, err = normalizeRange(item.SourceRange); err != nil {
				return fmt.Errorf("track %s item %s source_range: %w", track.ID, item.ID, err)
			}
		}
	}
	for mi := range t.Markers {
		if t.Markers[mi].At, err = normalizeRational(t.Markers[mi].At); err != nil {
			return fmt.Errorf("marker %s: %w", t.Markers[mi].ID, err)
		}
	}
	return nil
}

func validateTimelineIDs(t *timeline) error {
	tracks := map[string]bool{}
	items := map[string]bool{}
	markers := map[string]bool{}
	for _, track := range t.Tracks {
		if track.ID == "" || tracks[track.ID] {
			return fmt.Errorf("track IDs must be non-empty and unique: %q", track.ID)
		}
		tracks[track.ID] = true
		for _, item := range track.Items {
			if item.ID == "" || items[item.ID] {
				return fmt.Errorf("item IDs must be non-empty and unique: %q", item.ID)
			}
			if item.Asset == "" {
				return fmt.Errorf("track %s item %s has no asset", track.ID, item.ID)
			}
			items[item.ID] = true
		}
	}
	for _, marker := range t.Markers {
		if marker.ID == "" || markers[marker.ID] {
			return fmt.Errorf("marker IDs must be non-empty and unique: %q", marker.ID)
		}
		markers[marker.ID] = true
	}
	return nil
}

func normalizeRange(r timelineRange) (timelineRange, error) {
	var err error
	if r.Start, err = normalizeRational(r.Start); err != nil {
		return timelineRange{}, fmt.Errorf("start: %w", err)
	}
	if r.Duration, err = normalizeRational(r.Duration); err != nil {
		return timelineRange{}, fmt.Errorf("duration: %w", err)
	}
	if r.Start.Numerator < 0 || r.Duration.Numerator < 0 {
		return timelineRange{}, errors.New("start and duration cannot be negative")
	}
	return r, nil
}

func normalizeRational(r rationalTime) (rationalTime, error) {
	if r.Denominator == 0 {
		return rationalTime{}, errors.New("denominator cannot be zero")
	}
	if r.Numerator == minInt64 || r.Denominator == minInt64 {
		return rationalTime{}, errors.New("integer is too small to normalize safely")
	}
	if r.Denominator < 0 {
		r.Numerator, r.Denominator = -r.Numerator, -r.Denominator
	}
	a, b := absInt64(r.Numerator), absInt64(r.Denominator)
	g := gcd(a, b)
	if g > 1 {
		r.Numerator /= int64(g)   //nolint:gosec // gcd is bounded by the int64 inputs.
		r.Denominator /= int64(g) //nolint:gosec // gcd is bounded by the positive denominator.
	}
	return r, nil
}

func absInt64(n int64) uint64 {
	if n < 0 {
		return uint64(-n)
	}
	return uint64(n)
}

func gcd(a, b uint64) uint64 {
	for b != 0 {
		a, b = b, a%b
	}
	if a == 0 {
		return 1
	}
	return a
}

func timelineDiff(before, after *timeline) []timelineChange {
	if before == nil && after == nil {
		return nil
	}
	if before == nil {
		return []timelineChange{{Kind: "added", ID: "timeline", Detail: "timeline manifest added"}}
	}
	if after == nil {
		return []timelineChange{{Kind: "removed", ID: "timeline", Detail: "timeline manifest removed"}}
	}
	changes := []timelineChange{}
	if before.Timebase != after.Timebase {
		changes = append(changes, timelineChange{"changed", "timebase", "timeline timebase changed"})
	}
	bTracks := timelineTracks(before)
	aTracks := timelineTracks(after)
	trackIDs := make([]string, 0, len(bTracks)+len(aTracks))
	seenTracks := map[string]bool{}
	for id := range bTracks {
		seenTracks[id] = true
		trackIDs = append(trackIDs, id)
	}
	for id := range aTracks {
		if !seenTracks[id] {
			trackIDs = append(trackIDs, id)
		}
	}
	slices.Sort(trackIDs)
	for _, id := range trackIDs {
		old, hadOld := bTracks[id]
		cur, hadCur := aTracks[id]
		switch {
		case !hadOld:
			changes = append(changes, timelineChange{"added", id, "track added"})
		case !hadCur:
			changes = append(changes, timelineChange{"removed", id, "track removed"})
		case old.Kind != cur.Kind || old.Name != cur.Name:
			changes = append(changes, timelineChange{"changed", id, "track changed"})
		}
	}
	b := timelineItems(before)
	a := timelineItems(after)
	ids := make([]string, 0, len(b)+len(a))
	seen := map[string]bool{}
	for id := range b {
		seen[id] = true
		ids = append(ids, id)
	}
	for id := range a {
		if !seen[id] {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	for _, id := range ids {
		old, hadOld := b[id]
		cur, hadCur := a[id]
		switch {
		case !hadOld:
			changes = append(changes, timelineChange{"added", id, "clip added"})
		case !hadCur:
			changes = append(changes, timelineChange{"removed", id, "clip removed"})
		case old.TrackID != cur.TrackID:
			changes = append(changes, timelineChange{"moved", id, "clip moved from track " + old.TrackID + " to " + cur.TrackID})
			if old.Item != cur.Item {
				changes = append(changes, timelineChange{"changed", id, "clip timing or source changed"})
			}
		case old.Item != cur.Item:
			changes = append(changes, timelineChange{"changed", id, "clip timing or source changed"})
		}
	}
	oldMarkers := timelineMarkers(before)
	newMarkers := timelineMarkers(after)
	markerIDs := make([]string, 0, len(oldMarkers)+len(newMarkers))
	seenMarkers := map[string]bool{}
	for id := range oldMarkers {
		seenMarkers[id] = true
		markerIDs = append(markerIDs, id)
	}
	for id := range newMarkers {
		if !seenMarkers[id] {
			markerIDs = append(markerIDs, id)
		}
	}
	slices.Sort(markerIDs)
	for _, id := range markerIDs {
		old, hadOld := oldMarkers[id]
		cur, hadCur := newMarkers[id]
		switch {
		case !hadOld:
			changes = append(changes, timelineChange{"added", id, "marker added"})
		case !hadCur:
			changes = append(changes, timelineChange{"removed", id, "marker removed"})
		case old != cur:
			changes = append(changes, timelineChange{"changed", id, "marker changed"})
		}
	}
	return changes
}

func timelineTracks(t *timeline) map[string]timelineTrack {
	tracks := map[string]timelineTrack{}
	for _, track := range t.Tracks {
		tracks[track.ID] = track
	}
	return tracks
}

func timelineItems(t *timeline) map[string]timelineItemRef {
	items := map[string]timelineItemRef{}
	for _, track := range t.Tracks {
		for _, item := range track.Items {
			items[item.ID] = timelineItemRef{TrackID: track.ID, Item: item}
		}
	}
	return items
}

func timelineMarkers(t *timeline) map[string]timelineMarker {
	markers := map[string]timelineMarker{}
	for _, marker := range t.Markers {
		markers[marker.ID] = marker
	}
	return markers
}

func validateTimelineAssets(t *timeline, assets map[string]asset) error {
	if t == nil {
		return nil
	}
	byHash := map[string]bool{}
	for _, a := range assets {
		byHash[a.Sha256] = true
	}
	for _, track := range t.Tracks {
		for _, item := range track.Items {
			ref := filepath.ToSlash(filepath.Clean(item.Asset))
			if strings.HasPrefix(ref, "sha256:") || strings.HasPrefix(ref, "unhashed:") {
				if !byHash[strings.TrimPrefix(strings.TrimPrefix(ref, "sha256:"), "unhashed:")] && !byHash[ref] {
					return fmt.Errorf("timeline item %s refers to missing media object %q", item.ID, item.Asset)
				}
				continue
			}
			if _, ok := assets[ref]; !ok {
				return fmt.Errorf("timeline item %s refers to missing media path %q", item.ID, item.Asset)
			}
		}
	}
	return nil
}

func timelineDigest(t *timeline) (string, error) {
	if t == nil {
		return "", nil
	}
	b, err := json.Marshal(t)
	if err != nil {
		return "", fmt.Errorf("marshal timeline: %w", err)
	}
	sum := sha256.Sum256(b)
	return fmt.Sprintf("sha256:%x", sum), nil
}
