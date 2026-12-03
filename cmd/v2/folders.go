package main

import (
	"errors"
	"fmt"

	"github.com/agentnativeinc/v2/internal/gitx"
	"github.com/spf13/cobra"
)

func foldersCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "folders",
		Short: "List your folders on v2.video and the one this video is in",
		Args:  cobra.NoArgs,
		RunE:  func(*cobra.Command, []string) error { return runFolders(".") },
	}
	c.AddCommand(
		&cobra.Command{
			Use:   "move <name>",
			Short: "Put this video in your folder on v2.video with this name, making the folder if you don't have one",
			Args:  cobra.ExactArgs(1),
			RunE: func(_ *cobra.Command, args []string) error {
				name := args[0]
				return runMoveToFolder(".", &name)
			},
		},
		&cobra.Command{
			Use:   "remove",
			Short: "Take this video out of its folder on v2.video",
			Args:  cobra.NoArgs,
			RunE:  func(*cobra.Command, []string) error { return runMoveToFolder(".", nil) },
		},
	)
	return c
}

func runFolders(dir string) error {
	l, err := readLogin()
	if err != nil {
		return err
	}
	args := map[string]any{}
	if dir, err := findProject(dir); err == nil {
		if id := gitx.Config(dir, "v2.video"); id != "" {
			args["videoId"] = id
		}
	}
	var out struct {
		Folders []struct {
			Name  string  `json:"name"`
			Count float64 `json:"count"`
		} `json:"folders"`
		Current *string `json:"current"`
	}
	if err := l.call("query", "cli:folders", l.authed(args), &out); err != nil {
		return err
	}
	if len(out.Folders) == 0 {
		fmt.Println(`You have no folders on v2.video yet. v2 folders move "<name>" makes one and puts this video in it.`)
		return nil
	}
	fmt.Println("Your folders on v2.video:")
	for _, f := range out.Folders {
		mark := " "
		if out.Current != nil && *out.Current == f.Name {
			mark = "*"
		}
		videos := "videos"
		if f.Count == 1 {
			videos = "video"
		}
		fmt.Printf("%s %s (%g %s)\n", mark, f.Name, f.Count, videos)
	}
	if out.Current != nil {
		fmt.Printf("This video is in %s.\n", *out.Current)
	} else if args["videoId"] != nil {
		fmt.Println("This video isn't in a folder.")
	}
	return nil
}

// runMoveToFolder files the pushed video in the folder called *name, or takes it out of its folder when name is nil.
func runMoveToFolder(dir string, name *string) error {
	dir, err := findProject(dir)
	if err != nil {
		return err
	}
	videoID := gitx.Config(dir, "v2.video")
	if videoID == "" {
		return errors.New("this project isn't on v2.video yet. Run v2 push first, then try again")
	}
	l, err := readLogin()
	if err != nil {
		return err
	}
	return moveToFolder(l, videoID, name)
}

func moveToFolder(l login, videoID string, name *string) error {
	var folder any // JSON null takes the video out
	if name != nil {
		folder = *name
	}
	var out struct {
		Folder  *string `json:"folder"`
		Created bool    `json:"created"`
		Changed bool    `json:"changed"`
		URL     string  `json:"url"`
	}
	if err := l.call("mutation", "cli:moveToFolder", l.authed(map[string]any{"videoId": videoID, "folder": folder}), &out); err != nil {
		return err
	}
	link := l.Site + out.URL
	switch {
	case out.Folder == nil && out.Changed:
		fmt.Printf("taken out of its folder: %s\n", link)
	case out.Folder == nil:
		fmt.Printf("not in a folder: %s\n", link)
	case out.Created:
		fmt.Printf("made the folder %s and moved this video into it: %s\n", *out.Folder, link)
	case out.Changed:
		fmt.Printf("moved to %s: %s\n", *out.Folder, link)
	default:
		fmt.Printf("already in %s: %s\n", *out.Folder, link)
	}
	return nil
}
