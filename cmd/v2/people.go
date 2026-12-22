package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// People are added to one project on v2.video by username or email. A collaborator signs in to v2.video, watches
// every version and pushes their own; a client signs in with a code sent to their email and watches only versions sent for review.

type person struct {
	Email string `json:"email"` // @username for someone added by username, whose email the site keeps to itself
	Role  string `json:"role"`
	Name  string `json:"name"`
}

func runPeople(dir string) error {
	l, videoID, err := pushedProject(dir)
	if err != nil {
		return err
	}
	var out struct {
		People   []person `json:"people"`
		Reviewed []whole  `json:"reviewed"`
		URL      string   `json:"url"`
	}
	if err := l.call("query", "cli:people", l.authed(map[string]any{"videoId": videoID}), &out); err != nil {
		return err
	}
	if len(out.People) == 0 {
		fmt.Printf("nobody is added to this project. Add someone with `v2 people add <username or email>`: %s\n", l.Site+out.URL)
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
			vs[i] = tagOf(int(n))
		}
		fmt.Printf("sent for review (clients see only these): %s\n", strings.Join(vs, ", "))
	}
	return nil
}

type holder struct {
	Kind     string `json:"kind"` // person or org
	Who      string `json:"who"`  // names the account to cli:addPeople
	Name     string `json:"name"`
	Username string `json:"username"`
}

func (l login) findPerson(username string) (holder, error) {
	var a *holder
	if err := l.call("action", "cli:findPerson", l.authed(map[string]any{"username": username}), &a); err != nil {
		return holder{}, err
	}
	username = strings.TrimPrefix(username, "@")
	switch {
	case a == nil:
		return holder{}, fmt.Errorf("nobody on v2.video has the username @%s, and %q isn't an email address", username, username)
	case a.Kind == "org":
		return holder{}, fmt.Errorf("@%s is an organization (%s), not a person. Add the people in it one by one", a.Username, a.Name)
	}
	return *a, nil
}

func runPeopleFind(username string) error {
	if !isUsername(username) {
		return errors.New("only a username finds someone, not an email address. To add someone by email, run `v2 people add <email>`")
	}
	l, err := readLogin()
	if err != nil {
		return err
	}
	a, err := l.findPerson(username)
	if err != nil {
		return err
	}
	fmt.Printf("@%s is %s: %s/%s\n", a.Username, a.Name, l.Site, a.Username)
	return nil
}

func isUsername(who string) bool { return !strings.Contains(strings.TrimPrefix(who, "@"), "@") }

func runPeopleAdd(dir string, who []string, client bool) error {
	l, videoID, err := pushedProject(dir)
	if err != nil {
		return err
	}
	names := map[string]string{}
	for i, w := range who {
		if !isUsername(w) {
			continue
		}
		a, err := l.findPerson(w)
		if err != nil {
			return err
		}
		who[i] = a.Who
		names["@"+strings.ToLower(a.Username)] = a.Name
	}
	role := "collaborator"
	if client {
		role = "client"
	}
	var out struct {
		Results []struct {
			Email  string `json:"email"`
			Result string `json:"result"`
			Mailed *bool  `json:"mailed"`
		} `json:"results"`
		URL string `json:"url"`
	}
	if err := l.call("mutation", "cli:addPeople", l.authed(map[string]any{"videoId": videoID, "emails": who, "role": role}), &out); err != nil {
		return err
	}
	for _, r := range out.Results {
		shown := r.Email
		if name := names[strings.ToLower(shown)]; name != "" {
			shown = fmt.Sprintf("%s (%s)", shown, name)
		}
		switch {
		case r.Result == "added" && r.Mailed != nil && !*r.Mailed:
			fmt.Printf("added %s as a %s, but v2.video couldn't email them; send them the link\n", shown, role)
		case r.Result == "added":
			fmt.Printf("added %s as a %s; v2.video emailed them a link\n", shown, role)
		case r.Result == "changed":
			fmt.Printf("%s is now a %s; v2.video emailed them a new link\n", shown, role)
		default:
			fmt.Printf("%s was already a %s\n", shown, role)
		}
	}
	link := l.Site + out.URL
	if client {
		fmt.Printf("Clients sign in with their account, or a code sent to their email, and see only versions sent for review (`v2 review`). Link: %s\n", link)
	} else {
		fmt.Printf("Collaborators sign in to v2.video with that account or email. Link: %s\n", link)
	}
	return nil
}

func runPeopleRemove(dir string, who []string) error {
	l, videoID, err := pushedProject(dir)
	if err != nil {
		return err
	}
	var out []struct {
		Email   string `json:"email"`
		Removed bool   `json:"removed"`
		Public  bool   `json:"public"`
		Org     string `json:"org"` // the video's organization, when they're in it
	}
	if err := l.call("mutation", "cli:removePeople", l.authed(map[string]any{"videoId": videoID, "emails": who}), &out); err != nil {
		return err
	}
	for _, r := range out {
		switch {
		case !r.Removed:
			fmt.Printf("%s wasn't on this project\n", r.Email)
		case r.Public:
			fmt.Printf("removed %s: they can't comment anymore, though anyone with the link can still watch it; their comments stay\n", r.Email)
		case r.Org != "":
			fmt.Printf("removed %s from this video, but they're in %s, which has it, so they can still open it\n", r.Email, r.Org)
		default:
			fmt.Printf("removed %s: they can't open it anymore, and their comments stay\n", r.Email)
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
		N       whole  `json:"n"`
		Already bool   `json:"already"`
		Clients whole  `json:"clients"`
		URL     string `json:"url"`
	}
	if err := l.call("mutation", "cli:sendForReview", l.authed(params), &out); err != nil {
		return err
	}
	link := l.Site + out.URL
	switch {
	case out.Already:
		fmt.Printf("v%d was already sent for review: %s\n", int(out.N), link)
	case out.Clients == 0:
		fmt.Printf("sent v%d for review. No clients are added yet; add one with `v2 people add <username or email> --client`: %s\n", int(out.N), link)
	default:
		fmt.Printf("sent v%d for review: %d client(s) can watch it now; v2.video emailed them a link: %s\n", int(out.N), int(out.Clients), link)
	}
	return nil
}
