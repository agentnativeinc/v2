package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/agentnativeinc/v2/internal/store"
	"github.com/agentnativeinc/v2/internal/walk"
)

// runDoctor validates the current, not just the last saved, timeline against media on disk.
// It is intentionally read-only apart from the existing walk hash cache.
func runDoctor(dir string) error {
	dir, err := findProject(dir)
	if err != nil {
		return err
	}
	timeline, err := readTimelineReadOnly(dir)
	if errors.Is(err, errTimelineAbsent) {
		timeline, err = nil, nil
	}
	if err != nil {
		return err
	}
	if timeline == nil {
		fmt.Println("timeline: absent (annotation-only project)")
		return nil
	}
	files, err := walk.Scan(dir, store.Hash)
	if err != nil {
		return err
	}
	assets := map[string]asset{}
	for _, file := range files {
		if !file.Binary {
			continue
		}
		source := "derived"
		if strings.HasPrefix(file.Path, "assets/imported/") {
			source = "imported"
		}
		assets[file.Path] = asset{Sha256: file.Sha256, Size: file.Size, Source: source}
	}
	if err := validateTimelineAssets(timeline, assets); err != nil {
		return fmt.Errorf("timeline: %w", err)
	}
	clips := 0
	for _, track := range timeline.Tracks {
		clips += len(track.Items)
	}
	fmt.Printf("timeline: %s, %d track(s), %d clip(s), %d marker(s)\n", timeline.Schema, len(timeline.Tracks), clips, len(timeline.Markers))
	return nil
}
