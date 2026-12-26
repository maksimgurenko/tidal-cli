package cli

import (
	"embed"
	"fmt"
	"strings"
)

// The illustrated screens in CLI.md are part of the interface.
//
//go:embed help/*.txt
var screens embed.FS

type command struct {
	path, usage, description, example, options string
}

const (
	page        = "limit cursor all"
	projection  = page + " fields"
	details     = "description visibility"
	orderValues = "bpm|popularity|duration|artist|title|release-date[:asc|:desc]"
	kinds       = "track|artist|album|playlist"
)

var commands = []command{
	{"auth setup", "--client-id ID --country CC [--redirect URI]", "Configure catalog access. Use an uppercase ISO country and optional http://127.0.0.1:PORT/path callback. Enter the secret at the hidden terminal prompt.", "--client-id YOUR_CLIENT_ID --country MX", "client-id country redirect"},
	{"auth login", "[--access LIST]", "Sign in interactively. Request comma-separated grants from user.read, playlists.read, playlists.write, collection.read, collection.write and recommendations.read.", "--access playlists.read,playlists.write", "access"},
	{"auth status", "", "Check the active account, country and grants.", "--json", ""},
	{"auth logout", "", "Disconnect after inspecting outstanding reports. This removes personal credentials, proposals and journals.", "", ""},
	{"search track", "QUERY", "Find recordings.", "Run", "artist isrc " + projection},
	{"search artist", "QUERY", "Find artists by name. Quote multiword queries.", `"Ida Vale"`, projection},
	{"search album", "QUERY", "Find album editions by title. Quote multiword queries.", "Daylight", projection},
	{"search playlist", "QUERY", "Find public and editorial playlists by name.", `"gym techno"`, projection},
	{"suggest", "PREFIX", "Complete a phrase and find direct matches.", "Ru", page},
	{"show", "REF...", "Inspect one or more resources in order.", "track:101 album:31", "fields"},
	{"artist releases", "ARTIST", "List albums and singles for an artist.", "7", projection},
	{"album tracks", "ALBUM", "List tracks in release order.", "31", projection},
	{"similar", "REF", "Find related tracks, artists or albums. Playlists are excluded.", "track:101", projection},
	{"radio", "REF", "Open track or artist radio.", "artist:7", projection},
	{"mix list", "", "List personal mixes.", "--all", page},
	{"mix tracks", "(MIX_ID | daily | discovery | new-release)", "List tracks from a personal mix.", "daily", projection},
	{"recommend", "REF...", "Rank suggestions from track or playlist seeds. Repeat --exclude-artist for multiple artists.", "track:101 --exclude-artist 7", "exclude-artist " + projection},
	{"select", "", "Build a selection or rerun saved rules.", "--from favorites --bpm 130-145 --duration 40m", "from rules save-rules exclude " + ruleOptions + " fields"},
	{"playlist list", "", "Browse personal playlists. Filter names by substring.", "--scope owned --name Gym", "scope name " + projection},
	{"playlist entries", "P", "List every occurrence in order or filter by exact track.", "p8 --track 101", "track " + projection},
	{"playlist find", "T", "Find every occurrence in personal playlists.", "101 --scope owned", "scope fields"},
	{"playlist create", "NAME [T... | --stdin]", "Create a playlist. Default visibility is unlisted.", "Gym 101 102", "stdin duplicates " + details},
	{"playlist edit", "P [--name NAME] [--description TEXT] [--visibility unlisted|public]", "Change at least one setting. Use --description \"\" to clear it.", `p8 --name "Morning Gym"`, "name " + details},
	{"playlist add", "P (T... | --stdin)", "Append tracks in order.", "p8 101 102", "stdin at duplicates"},
	{"playlist remove", "P (--positions LIST | --entry ID)", "Remove the exact selected occurrences.", "p7 --positions 3", "positions entry"},
	{"playlist move", "P --positions LIST (--before N | --end)", "Move a block in source order before an unselected position or to the end.", "p7 --positions 1,3 --end", "positions before end"},
	{"playlist replace", "P (--position N | --entry ID) --with T", "Replace one occurrence after verifying its replacement.", "p7 --position 3 --with 102", "position entry with"},
	{"playlist sort", "P --order ORDER", "Sort tracks stably. Missing values go last.", "p7 --order bpm:desc", "order"},
	{"playlist shuffle", "P", "Shuffle tracks and freeze the displayed order.", "p7", ""},
	{"playlist duplicate", "P --name NAME", "Make an independent copy with repeats intact.", "p7 --name Gym", "name " + details},
	{"playlist merge", "P P... --name NAME", "Combine playlists in input order.", "p7 p8 --name Gym", "name duplicates " + details},
	{"playlist copy", "P --positions LIST --to P", "Copy selected tracks in source order.", "p7 --positions 1,3 --to p8", "positions to at duplicates"},
	{"playlist clear", "P", "Remove all entries while retaining playlist details.", "p7", ""},
	{"playlist delete", "P", "Delete the owned playlist and its contents.", "p7", ""},
	{"playlist dedupe", "P", "Keep the first occurrence of each track ID.", "p7", ""},
	{"playlist refresh", "P --count N", "Replace the first N eligible entries with distinct recommendations.", "p7 --count 2 --protect 1", "count protect"},
	{"playlist rotate", "P (T... | --stdin) --max-size N", "Append tracks, then remove the earliest eligible entries to meet the cap.", "p7 101 --max-size 30", "stdin max-size protect duplicates"},
	{"collection list", "KIND", "List favorites of one kind (" + kinds + ").", "track --all", projection},
	{"collection check", "REF...", "Check membership for each exact reference.", "track:101 playlist:p8", "fields"},
	{"collection save", "REF...", "Save references as favorites.", "track:101", ""},
	{"collection remove", "REF...", "Remove favorites while retaining original playlists and entries.", "album:31", ""},
	{"analyze summary", "P", "Summarize duration, tracks, artists and repeats.", "p7", ""},
	{"analyze tempo", "P", "Summarize known tempos or show the ordered sequence with gaps.", "p7 --by-position", "by-position"},
	{"analyze artists", "P", "Show occurrences and percentages by credited artist.", "p7", ""},
	{"analyze releases", "P", "Count tracks by release decade.", "p7", ""},
	{"analyze compare", "P P", "Compare shared and distinct track IDs.", "p7 p8", ""},
	{"analyze reuse", "P P...", "Rank tracks by number of distinct playlists.", "p7 p8", ""},
	{"analyze coverage", "P --fields LIST", "Measure missing track fields by occurrence.", "p7 --fields bpm,key", "fields"},
	{"analyze duplicates", "P", "Group exact repeats or candidate recordings with a shared ISRC.", "p7 --by isrc", "by"},
	{"analyze availability", "P", "Show streaming eligibility by position.", "p7", ""},
	{"analyze alternatives", "P --position N", "Compare one occurrence with available alternatives.", "p7 --position 3", "position"},
	{"proposal list", "", "List local proposals, states and deadlines.", "--json", ""},
	{"proposal show", "ID", "Inspect a retained preview or write report.", "ID", ""},
	{"proposal approve", "ID", "Explicitly approve this exact preview before its 30-minute deadline.", "ID", ""},
	{"proposal reject", "ID", "Discard the pending preview without applying it.", "ID", ""},
	{"proposal retry", "ID", "Run proposal show ID first. Resume a verified checkpoint within the hour or read back an uncertain result even after expiry. Never resend an attempted write.", "ID", ""},
}

var optionValues = map[string]string{
	"json": "", "no-prompt": "", "limit": "N (default 20)", "cursor": "TOKEN", "all": "", "fields": "LIST (comma-separated fields)",
	"client-id": "ID", "country": "CC", "redirect": "URI", "access": "LIST", "artist": "NAME", "isrc": "CODE", "exclude-artist": "ARTIST (repeatable)",
	"scope": "owned|saved|all (default all)", "name": "NAME", "track": "T", "stdin": "", "duplicates": "skip|keep (default skip)",
	"description": "TEXT", "visibility": "unlisted|public", "at": "N", "position": "N", "positions": "LIST", "entry": "ID", "before": "N", "end": "", "with": "T", "to": "P",
	"order": orderValues, "protect": "LIST", "max-size": "N", "count": "N", "by-position": "", "by": "id|isrc (default id)",
	"from": "SOURCE (repeatable)", "exclude": "SOURCE (repeatable)", "rules": "NAME", "save-rules": "NAME", "key": "NOTE", "scale": "major|minor", "year": "MIN-MAX",
	"max-popularity": "SCORE (0–1)", "clean": "", "max-per-artist": "N", "space-artists": "", "bpm": "MIN-MAX", "duration": "TIME", "section": "LABEL:TIME:MIN-MAX (repeatable)",
}

func (c command) preview() bool {
	switch c.path {
	case "playlist list", "playlist entries", "playlist find":
		return false
	}
	return strings.HasPrefix(c.path, "playlist ") || c.path == "collection save" || c.path == "collection remove"
}

func help(path string) string {
	name := strings.ReplaceAll(path, " ", "-")
	if name == "" {
		name = "root"
	}
	if screen, err := screens.ReadFile("help/" + name + ".txt"); err == nil {
		return string(screen)
	}
	var b strings.Builder
	var example, examplePath string
	for _, c := range commands {
		if c.path == path {
			return c.help()
		}
		if strings.HasPrefix(c.path, path+" ") {
			if example == "" {
				fmt.Fprintf(&b, "Usage  tidal %s ACTION [ARGUMENTS] [OPTIONS]\n\n", path)
				examplePath = c.path
				example = strings.TrimSpace(c.path + " " + c.example)
			}
			fmt.Fprintf(&b, "  %-14s %s\n", strings.TrimPrefix(c.path, path+" "), c.description)
		}
	}
	fmt.Fprintf(&b, "\nShared options  --json  --no-prompt  -h, --help\n\nExamples\n  tidal %s\n  tidal help %s\n", example, examplePath)
	if path == "collection" || path == "proposal" {
		b.WriteString("\nChanges require a preview and explicit approval of the full proposal ID.\n")
	}
	return b.String()
}

func referenceKinds(path string) string {
	switch path {
	case "similar":
		return "track|artist|album"
	case "radio":
		return "track|artist"
	case "recommend":
		return "track|playlist"
	default:
		return kinds
	}
}

func (c command) help() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Usage  tidal %s [OPTIONS]\n", strings.TrimSpace(c.path+" "+c.usage))
	if c.path == "select" {
		b.WriteString("Use --from SOURCE at least once, or --rules NAME without overrides.\nSign in to save or rerun rules. Choose an unused name on this account.\nSaved rules cannot be removed, renamed or overwritten through this CLI.\nExample  tidal select --from favorites --save-rules Gym\n         tidal select --rules Gym --fields id --json\nSOURCE is favorites, playlist:ID, album:ID, artist:ID or similar:TRACK_ID.\nChoose --count or --duration. Sections replace both and --bpm.\nUse unique single-word labels and whole minutes or seconds (40m or 240s).\n")
	}
	fmt.Fprintf(&b, "\n%s\n", c.description)
	if strings.HasPrefix(c.usage, "REF") {
		ids := map[string]string{"track": "101", "artist": "7", "album": "31", "playlist": "p8"}
		var examples []string
		for kind := range strings.SplitSeq(referenceKinds(c.path), "|") {
			examples = append(examples, kind+":"+ids[kind])
		}
		fmt.Fprintf(&b, "REF is a typed ID (%s) or HTTPS TIDAL link.\n", strings.Join(examples, ", "))
	}
	if c.usage == "P" || strings.HasPrefix(c.usage, "P ") {
		b.WriteString("P accepts a playlist ID, link or name:NAME. Positions start at 1.\n")
	}
	if strings.Contains(c.usage, "T...") || c.usage == "T" || strings.Contains(c.options, "track") || strings.Contains(c.options, "with") {
		b.WriteString("T accepts a track ID or TIDAL link.\n")
	}
	if strings.Contains(c.options, "stdin") {
		b.WriteString("--stdin reads one JSON track result instead of track arguments.\n")
	}
	if c.usage == "ALBUM" || c.usage == "ARTIST" {
		b.WriteString("Artist and album references accept bare or typed IDs and HTTPS TIDAL links.\n")
	}
	if strings.Contains(c.options, "exclude-artist") {
		b.WriteString("--exclude-artist accepts a bare or typed artist ID or an HTTPS TIDAL artist link.\n")
	}
	if strings.Contains(c.options, "limit") {
		b.WriteString("Choose --limit and/or --cursor for a page, or --all for every page.\n")
	}
	if strings.Contains(c.options, "positions") || strings.Contains(c.options, "protect") {
		b.WriteString("LIST contains distinct original positions separated by commas without spaces.\n")
	}
	b.WriteString("\nOptions\n")
	for _, key := range strings.Fields(c.options) {
		fmt.Fprintf(&b, "  %s\n", strings.TrimSpace("--"+key+" "+optionValues[key]))
	}
	b.WriteString("  --json  --no-prompt  -h, --help\n\nExamples\n  tidal " + strings.TrimSpace(c.path+" "+c.example) + "\n\n")
	switch {
	case c.preview():
		b.WriteString("Preview only. Explicitly approve the full proposal ID within 30 minutes with tidal proposal approve ID.\n")
	case strings.HasPrefix(c.path, "proposal "):
		b.WriteString("Use the full proposal ID. Only explicit approval authorizes changes.\n")
	default:
		b.WriteString("No playlist or collection approval needed.\n")
	}
	return b.String()
}
