package cli

import "strings"

// Gates is the static build policy shared by command routing and review wiring.
// An absent operation or zero limit grants nothing.
type Gates struct {
	Enabled                 map[string]bool
	MaxEntries, MaxRequests int
}

func unavailable(op string) error { return Fail(1, "UNAVAILABLE", op+" is disabled in this build.") }
func (g Gates) Require(ops ...string) error {
	for _, op := range ops {
		if !g.Enabled[op] {
			return unavailable(op)
		}
	}
	return nil
}

// Check verifies statically known dependencies. Recheck restored sources
// through the same policy when loading a named selection.
func (g Gates) Check(in Input) error {
	switch in.Path {
	case "proposal list", "proposal show", "proposal reject", "auth logout":
		return nil
	}
	if err := g.Require(in.Path); err != nil {
		return err
	}
	if strings.HasPrefix(in.Path, "playlist ") || strings.HasPrefix(in.Path, "analyze ") {
		switch in.Path {
		case "playlist list", "playlist find":
		default:
			if in.Path != "playlist entries" {
				if err := g.Require("playlist entries"); err != nil {
					return err
				}
			}
			targets := in.Args[:min(1, len(in.Args))]
			if oneOf(in.Path, "analyze compare|analyze reuse|playlist merge") {
				targets = in.Args
			}
			if strings.HasPrefix(in.Value("to"), "name:") {
				if err := g.Require("playlist list"); err != nil {
					return err
				}
			}
			for _, arg := range targets {
				if in.Path != "playlist create" && strings.HasPrefix(arg, "name:") {
					if err := g.Require("playlist list"); err != nil {
						return err
					}
				}
			}
		}
	}
	switch in.Path {
	case "auth login":
		for _, scope := range strings.Split(in.Value("access"), ",") {
			if strings.HasSuffix(scope, ".write") {
				return g.Require("auth login --access write")
			}
		}
	case "similar":
		if len(in.Args) == 1 {
			ref, _ := ParseRef(in.Args[0], "")
			return g.Require("similar " + ref.Kind)
		}
	case "mix tracks":
		if len(in.Args) == 1 {
			selector := in.Args[0]
			if !oneOf(selector, "daily|discovery|new-release") {
				selector = "id"
			}
			return g.Require("mix tracks " + selector)
		}
	case "search track":
		if in.Has("isrc") {
			return g.Require("search track --isrc")
		}
	case "select":
		for _, opt := range []string{"from", "exclude"} {
			for _, source := range in.Options[opt] {
				kind, _, _ := strings.Cut(source, ":")
				op := map[string]string{"favorites": "collection list", "playlist": "playlist entries", "artist": "artist releases", "album": "album tracks", "similar": "similar"}[kind]
				if err := g.Require(op, "select "+kind); err != nil {
					return err
				}
				if kind == "artist" {
					if err := g.Require("album tracks"); err != nil {
						return err
					}
				}
			}
		}
	case "recommend":
		for _, arg := range in.Args {
			ref, _ := ParseRef(arg, "")
			if ref.Kind == "playlist" {
				if err := g.Require("playlist entries", "recommend playlist"); err != nil {
					return err
				}
			}
		}
		return g.Require("similar", "similar track")
	case "playlist refresh":
		return g.Require("recommend", "similar", "show")
	case "playlist add", "playlist rotate", "playlist copy", "playlist replace", "playlist duplicate", "playlist merge":
		return g.Require("show")
	case "playlist create":
		if len(in.Args) > 1 || in.Has("stdin") {
			return g.Require("show")
		}
	case "playlist delete":
		return g.Require("playlist list")
	case "collection save", "collection remove":
		return g.Require("collection list", "collection check", "show")
	case "playlist find":
		return g.Require("playlist list", "playlist entries")
	case "analyze alternatives":
		return g.Require("search track --isrc")
	}
	return nil
}
