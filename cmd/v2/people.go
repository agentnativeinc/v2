package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/agentnativeinc/v2/internal/gitx"
)

// People are added to one project on v2.video by email. A collaborator signs in to v2.video and watches
// every version; a client signs in with a code sent to their email and watches only versions sent for review.

// pushedProject is the signed-in login and the v2.video id of the project in dir.
func pushedProject(dir string) (login, string, error) {
	dir, err := findProject(dir)
	if err != nil {
		return login{}, "", err
	}
	videoID := gitx.Config(dir, "v2.video")
	if videoID == "" {
		return login{}, "", errors.New("this project isn't on v2.video yet. Run v2 push first, then try again")
	}
	l, err := readLogin()
	return l, videoID, err
}

type person struct {
	Email string `json:"email"`
	Role  string `json:"role"`
	Name  string `json:"name"`
}

func runPeople(dir string) error {
	l, videoID, err := pushedProject(dir)
	if err != nil {
		return err
	}
	var out struct {
		People   []person  `json:"people"`
		Reviewed []float64 `json:"reviewed"` // the site sends whole numbers as 1.0
		URL      string    `json:"url"`
	}
	if err := l.call("query", "cli:people", l.authed(map[string]any{"videoId": videoID}), &out); err != nil {
		return err
	}
	if len(out.People) == 0 {
		fmt.Printf("nobody is added to this project. Add someone with `v2 people add <email>`: %s\n", l.Site+out.URL)
		return nil
	}
	for _, p := range out.People {
		name := ""
		if p.Name != "" {
			name = " (" + p.Name + ")"
		}
		fmt.Printf("%s%s: %s\n", p.Email, name, p.Role)
	}
	if len(out.Reviewed) == 0 {
		fmt.Println("no version is sent for review yet, so clients see nothing")
	} else {
		vs := make([]string, len(out.Reviewed))
		for i, n := range out.Reviewed {
			vs[i] = "v" + strconv.Itoa(int(n))
		}
		fmt.Printf("sent for review (clients see only these): %s\n", strings.Join(vs, ", "))
	}
	return nil
}

func runPeopleAdd(dir string, emails []string, client bool) error {
	l, videoID, err := pushedProject(dir)
	if err != nil {
		return err
	}
	role := "collaborator"
	if client {
		role = "client"
	}
	var out struct {
		Results []struct {
			Email  string `json:"email"`
			Result string `json:"result"`
		} `json:"results"`
		URL string `json:"url"`
	}
	if err := l.call("mutation", "cli:addPeople", l.authed(map[string]any{"videoId": videoID, "emails": emails, "role": role}), &out); err != nil {
		return err
	}
	for _, r := range out.Results {
		switch r.Result {
		case "added":
			fmt.Printf("added %s as a %s\n", r.Email, role)
		case "changed":
			fmt.Printf("%s is now a %s\n", r.Email, role)
		default:
			fmt.Printf("%s was already a %s\n", r.Email, role)
		}
	}
	link := l.Site + out.URL
	if client {
		fmt.Printf("Clients sign in with a code sent to their email and see only versions sent for review (`v2 review`). Send them the link: %s\n", link)
	} else {
		fmt.Printf("Collaborators sign in to v2.video with that email. Send them the link: %s\n", link)
	}
	return nil
}

func runPeopleRemove(dir string, emails []string) error {
	l, videoID, err := pushedProject(dir)
	if err != nil {
		return err
	}
	var out []struct {
		Email   string `json:"email"`
		Removed bool   `json:"removed"`
	}
	if err := l.call("mutation", "cli:removePeople", l.authed(map[string]any{"videoId": videoID, "emails": emails}), &out); err != nil {
		return err
	}
	for _, r := range out {
		if r.Removed {
			fmt.Printf("removed %s: they can't open it anymore, and their comments stay\n", r.Email)
		} else {
			fmt.Printf("%s wasn't on this project\n", r.Email)
		}
	}
	return nil
}

func runReview(dir string, args []string) error {
	l, videoID, err := pushedProject(dir)
	if err != nil {
		return err
	}
	params := map[string]any{"videoId": videoID}
	if len(args) == 1 {
		n, err := strconv.Atoi(strings.TrimPrefix(strings.ToLower(args[0]), "v"))
		if err != nil || n < 1 {
			return fmt.Errorf("%q isn't a version; use the form v3", args[0])
		}
		params["n"] = n
	}
	var out struct {
		N       float64 `json:"n"` // whole numbers arrive as 1.0
		Already bool    `json:"already"`
		Clients float64 `json:"clients"`
		URL     string  `json:"url"`
	}
	if err := l.call("mutation", "cli:sendForReview", l.authed(params), &out); err != nil {
		return err
	}
	link := l.Site + out.URL
	switch {
	case out.Already:
		fmt.Printf("v%d was already sent for review: %s\n", int(out.N), link)
	case out.Clients == 0:
		fmt.Printf("sent v%d for review. No clients are added yet; add one with `v2 people add <email> --client`: %s\n", int(out.N), link)
	default:
		fmt.Printf("sent v%d for review: %d client(s) can watch it now. Send them the link: %s\n", int(out.N), int(out.Clients), link)
	}
	return nil
}
