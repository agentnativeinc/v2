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
		Short: "List your folders on v2.video, or the organization's when the video is theirs, and the one this video is in",
		Args:  cobra.NoArgs,
		RunE:  func(*cobra.Command, []string) error { return runFolders(".") },
	}
	c.AddCommand(
		&cobra.Command{
			Use:   "move <folder> [subfolder...]",
			Short: "Move this video into a folder on v2.video, creating missing folders (only an organization's owners can file its videos)",
			Args:  cobra.MinimumNArgs(1),
			RunE: func(_ *cobra.Command, args []string) error {
				return runMoveToFolder(".", args)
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
			Name    string `json:"name"`
			Count   whole  `json:"count"`
			Current bool   `json:"current"`
		} `json:"folders"`
		Current *string `json:"current"`
		Org     *struct {
			Name string `json:"name"`
			Role string `json:"role"`
		} `json:"org"`
	}
	if err := l.call("query", "cli:folders", l.authed(args), &out); err != nil {
		return err
	}
	none, whose := "You have", "Your"
	if out.Org != nil {
		none, whose = out.Org.Name+" has", out.Org.Name+"'s"
	}
	if len(out.Folders) == 0 {
		fmt.Print(none + " no folders on v2.video yet.")
		if out.Org == nil || out.Org.Role == "owner" {
			fmt.Print(` v2 folders move "<name>" makes one and puts this video in it.`)
		}
		fmt.Println()
		return nil
	}
	fmt.Println(whose + " folders on v2.video:")
	for _, f := range out.Folders {
		mark := " "
		if f.Current {
			mark = "*"
		}
		videos := "videos"
		if f.Count == 1 {
			videos = "video"
		}
		fmt.Printf("%s %s (%d %s)\n", mark, f.Name, f.Count, videos)
	}
	if out.Current != nil {
		fmt.Printf("This video is in %s.\n", *out.Current)
	} else if args["videoId"] != nil {
		fmt.Println("This video isn't in a folder.")
	}
	return nil
}

func runMoveToFolder(dir string, path []string) error {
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
	return moveToFolder(l, videoID, path...)
}

func moveToFolder(l login, videoID string, path ...string) error {
	args := map[string]any{"videoId": videoID, "folder": nil}
	if len(path) > 0 {
		args["folder"] = path[len(path)-1]
	}
	if len(path) > 1 {
		args["parents"] = path[:len(path)-1]
	}
	var out struct {
		Folder  *string `json:"folder"`
		Created bool    `json:"created"`
		Made    string  `json:"made"` // the new folders at the end of Folder's path
		Changed bool    `json:"changed"`
		URL     string  `json:"url"`
	}
	if err := l.call("mutation", "cli:moveToFolder", l.authed(args), &out); err != nil {
		return err
	}
	link := l.Site + out.URL
	switch {
	case out.Folder == nil && out.Changed:
		fmt.Printf("taken out of its folder: %s\n", link)
	case out.Folder == nil:
		fmt.Printf("not in a folder: %s\n", link)
	case out.Created && out.Made != "" && out.Made != *out.Folder:
		fmt.Printf("made the folder %s and moved this video to %s: %s\n", out.Made, *out.Folder, link)
	case out.Created:
		fmt.Printf("made the folder %s and moved this video into it: %s\n", *out.Folder, link)
	case out.Changed:
		fmt.Printf("moved to %s: %s\n", *out.Folder, link)
	default:
		fmt.Printf("already in %s: %s\n", *out.Folder, link)
	}
	return nil
}
