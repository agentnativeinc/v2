package main

// Organizations on v2.video: accounts that own videos together. A new video goes to one with
// `v2 push --org`, and one already on v2.video with `v2 move`.

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

type org struct {
	account

	Handle, Role string
}

func orgsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "orgs",
		Short: "List your organizations on v2.video, with your role and the storage each one uses",
		Args:  cobra.NoArgs,
		RunE:  func(*cobra.Command, []string) error { return runOrgs() },
	}
}

func moveCmd() *cobra.Command {
	var personal bool
	c := &cobra.Command{
		Use:   "move <organization>",
		Short: "Give this video to an organization on v2.video, by its handle, or take it back to your own account with --personal",
		Example: "  v2 move acme-studio   everyone in acme-studio can watch this video and push branches of it\n" +
			"  v2 move --personal    only you, and the people added to it, can",
		Args: cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			if personal == (len(args) == 1) {
				return errors.New("say where the video goes: `v2 move <organization>` (`v2 orgs` lists yours) or `v2 move --personal`")
			}
			if personal {
				return runMove(".", nil)
			}
			return runMove(".", &args[0])
		},
	}
	c.Flags().BoolVar(&personal, "personal", false, "move it to your own account")
	return c
}

func runOrgs() error {
	l, err := readLogin()
	if err != nil {
		return err
	}
	who, err := askWho(l)
	if err != nil {
		return err
	}
	if len(who.Orgs) == 0 {
		fmt.Printf("You aren't in an organization on v2.video. Make one there: %s/orgs\n", l.Site)
		return nil
	}
	fmt.Println("Your organizations on v2.video:")
	for _, o := range who.Orgs {
		used := ""
		if o.StoredBytes != nil && o.LimitBytes != nil {
			used = fmt.Sprintf(", %s of %s used", gb(*o.StoredBytes), gb(*o.LimitBytes))
		}
		fmt.Printf("  %s (%s): %s%s\n", o.Handle, o.Name, o.Role, used)
	}
	fmt.Println("`v2 push --org <handle>` puts a new video in one, and `v2 move <handle>` moves a video that is on v2.video already.")
	return nil
}

// named is the person's organization with this handle, typed with or without the @ the site shows.
func (w whoami) named(handle string) (org, error) {
	bare := strings.TrimPrefix(strings.TrimSpace(handle), "@")
	for _, o := range w.Orgs {
		if strings.EqualFold(o.Handle, bare) {
			return o, nil
		}
	}
	return org{}, fmt.Errorf("you're not in an organization called %s; `v2 orgs` lists yours", handle)
}

// runMove moves the pushed video to the organization with this handle, or to the person's own account
// when handle is nil.
func runMove(dir string, handle *string) error {
	l, videoID, err := pushedProject(dir)
	if err != nil {
		return err
	}
	var to any // JSON null is the person's own account
	where, watch := "your own account", "Only you and the people added to it can open it, unless it's public or unlisted"
	if handle != nil {
		who, err := askWho(l)
		if err != nil {
			return err
		}
		o, err := who.named(*handle)
		if err != nil {
			return fmt.Errorf("nothing moved: %w", err)
		}
		to, where, watch = o.Handle, o.Name, "Everyone in "+o.Name+" can watch it and push branches of it"
	}
	var out struct {
		Moved bool   `json:"moved"`
		URL   string `json:"url"`
	}
	if err := l.call("mutation", "cli:move", l.authed(map[string]any{"videoId": videoID, "org": to}), &out); err != nil {
		return err
	}
	link := l.Site + out.URL
	if !out.Moved {
		fmt.Printf("moving to %s: v2.video is still copying its files, and nobody can push or merge until that's done. Its page shows when it has moved: %s\n", where, link)
		return nil
	}
	fmt.Printf("this video is in %s now: %s\n%s\n", where, link, watch)
	return nil
}
