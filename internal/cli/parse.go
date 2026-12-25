package cli

import (
	"errors"
	"fmt"
	"maps"
	"math/big"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type Ref struct{ Kind, ID, Name string }

func oneOf(s, choices string) bool { return slices.Contains(strings.Split(choices, "|"), s) }
func validID(s string) bool {
	return s != "" && s != "." && s != ".." && !strings.ContainsAny(s, "/:?#\\") && strings.IndexFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) < 0
}

// ParseRef requires a typed ID or link unless fixedKind is supplied.
func ParseRef(raw, fixedKind string) (Ref, error) {
	bad := errors.New("invalid reference")
	kind, id, typed := strings.Cut(raw, ":")
	switch {
	case typed && strings.EqualFold(kind, "https"):
		u, err := url.Parse(raw)
		if err != nil || u.User != nil || !oneOf(strings.ToLower(u.Host), "tidal.com|listen.tidal.com") {
			return Ref{}, bad
		}
		resource := strings.TrimPrefix(strings.TrimPrefix(u.EscapedPath(), "/"), "browse/")
		kind, id, _ = strings.Cut(resource, "/")
		id, err = url.PathUnescape(id)
		if err != nil {
			return Ref{}, bad
		}
	case kind == "name" && typed && fixedKind == "playlist" && id != "":
		return Ref{Kind: fixedKind, Name: id}, nil
	case !typed:
		kind, id = fixedKind, raw
	}
	if !oneOf(kind, kinds) || fixedKind != "" && fixedKind != kind || !validID(id) {
		return Ref{}, bad
	}
	return Ref{Kind: kind, ID: id}, nil
}

func (i Input) syntax(code, msg string) error {
	return Fail(2, code, msg+" See tidal help "+i.Path+".")
}

func (c command) parse(args []string) (Input, bool, error) {
	in := Input{Path: c.path, Options: map[string][]string{}}
	allowed := strings.Fields(c.options + " json no-prompt")
	for len(args) > 0 {
		s := args[0]
		args = args[1:]
		if s == "--" {
			in.Args = append(in.Args, args...)
			break
		}
		if isHelp(s) {
			return in, true, nil
		}
		if !strings.HasPrefix(s, "-") {
			in.Args = append(in.Args, s)
			continue
		}
		key, long := strings.CutPrefix(s, "--")
		if !long || !slices.Contains(allowed, key) {
			return in, false, in.syntax("UNKNOWN_OPTION", "Unknown option.")
		}
		if in.Has(key) && !oneOf(key, "from|exclude|exclude-artist|section") {
			return in, false, in.syntax("REPEATED_OPTION", "Repeated --"+key+".")
		}
		value := "true"
		if optionValues[key] != "" {
			if len(args) == 0 {
				return in, false, in.syntax("MISSING_INPUT", "Supply a value for --"+key+".")
			}
			value, args = args[0], args[1:]
			if value == "" && key != "description" {
				return in, false, in.syntax("INVALID_VALUE", "Empty --"+key+".")
			}
		}
		in.Options[key] = append(in.Options[key], value)
		if key == "from" || key == "exclude" {
			in.addSource(value, key == "exclude")
		}
	}
	if err := in.validateOptions(); err != nil {
		return in, false, err
	}
	return in, false, in.validateArgs()
}

var (
	digits  = regexp.MustCompile(`^[0-9]+$`)
	decimal = regexp.MustCompile(`^([0-9]+(\.[0-9]+)?|\.[0-9]+)$`)
	note    = regexp.MustCompile(`^[A-G][#b]?$`)
	country = regexp.MustCompile(`^[A-Z]{2}$`)
)

func positive(s string) bool {
	n, err := strconv.Atoi(s)
	return err == nil && n > 0 && digits.MatchString(s)
}
func duration(s string) bool {
	if len(s) < 2 {
		return false
	}
	n := s[:len(s)-1]
	if !positive(n) {
		return false
	}
	_, err := time.ParseDuration(s)
	return err == nil && (strings.HasSuffix(s, "s") || strings.HasSuffix(s, "m"))
}
func bounds(s string, year bool) bool {
	a, b, _ := strings.Cut(s, "-")
	if year && (!positive(a) || !positive(b)) {
		return false
	}
	if !decimal.MatchString(a) || !decimal.MatchString(b) {
		return false
	}
	x, _ := new(big.Rat).SetString(a)
	y, _ := new(big.Rat).SetString(b)
	return x.Cmp(y) <= 0
}
func validList(key, value string) bool {
	seen := map[string]bool{}
	for _, item := range strings.Split(value, ",") {
		if item == "" || strings.IndexFunc(item, unicode.IsSpace) >= 0 {
			return false
		}
		switch key {
		case "access":
			if !oneOf(item, "user.read|playlists.read|playlists.write|collection.read|collection.write|recommendations.read") {
				return false
			}
		case "positions", "protect":
			if !positive(item) {
				return false
			}
			item = strings.TrimLeft(item, "0")
		}
		if seen[item] {
			return false
		}
		seen[item] = true
	}
	return true
}
func validOption(k, v string) bool {
	switch k {
	case "access", "positions", "protect", "fields":
		return validList(k, v)
	case "scope":
		return oneOf(v, "owned|saved|all")
	case "visibility":
		return oneOf(v, "unlisted|public")
	case "duplicates":
		return oneOf(v, "skip|keep")
	case "by":
		return oneOf(v, "id|isrc")
	case "scale":
		return oneOf(v, "major|minor")
	case "key":
		return note.MatchString(v)
	case "entry":
		return validID(v)
	case "country":
		return country.MatchString(v)
	case "redirect":
		u, err := url.Parse(v)
		if err != nil {
			return false
		}
		port, _ := strconv.Atoi(u.Port())
		return u.Scheme == "http" && u.Hostname() == "127.0.0.1" && port > 0 && port <= 65535 && u.Path != "" && u.User == nil && !strings.ContainsAny(v, "?#")
	case "order":
		field, direction, ok := strings.Cut(v, ":")
		return oneOf(field, "bpm|popularity|duration|artist|title|release-date") && (!ok || oneOf(direction, "asc|desc"))
	case "exclude-artist", "track", "with", "to":
		kind := map[string]string{"exclude-artist": "artist", "track": "track", "with": "track", "to": "playlist"}[k]
		_, err := ParseRef(v, kind)
		return err == nil
	case "from", "exclude":
		kind, id, _ := strings.Cut(v, ":")
		return v == "favorites" || oneOf(kind, "artist|album|playlist|similar") && validID(id)
	case "duration":
		return duration(v)
	case "year", "bpm":
		return bounds(v, k == "year")
	case "max-popularity":
		if !decimal.MatchString(v) {
			return false
		}
		n, _ := new(big.Rat).SetString(v)
		return n.Cmp(big.NewRat(1, 1)) <= 0
	}
	return true
}

func (i Input) validateOptions() error {
	for _, key := range []string{"limit", "count", "at", "position", "before", "max-per-artist", "max-size"} {
		if i.Has(key) && !positive(i.Value(key)) {
			return i.syntax("INVALID_VALUE", "--"+key+" must be a positive integer.")
		}
	}
	labels := map[string]bool{}
	for _, section := range i.Options["section"] {
		fields := strings.Split(section, ":")
		if len(fields) != 3 || fields[0] == "" || strings.IndexFunc(fields[0], unicode.IsSpace) >= 0 || labels[fields[0]] || !duration(fields[1]) || !bounds(fields[2], false) {
			return i.syntax("INVALID_VALUE", "Use unique LABEL:TIME:MIN-MAX sections.")
		}
		labels[fields[0]] = true
	}
	for _, key := range slices.Sorted(maps.Keys(i.Options)) {
		for _, value := range i.Options[key] {
			if !validOption(key, value) {
				return i.syntax("INVALID_VALUE", "Invalid --"+key+".")
			}
		}
	}
	for _, pair := range [][2]string{{"all", "limit"}, {"all", "cursor"}, {"count", "duration"}, {"section", "bpm"}, {"section", "duration"}, {"section", "count"}, {"entry", "positions"}, {"entry", "position"}, {"before", "end"}} {
		if i.Has(pair[0]) && i.Has(pair[1]) {
			return i.syntax("OPTION_CONFLICT", fmt.Sprintf("Choose --%s or --%s.", pair[0], pair[1]))
		}
	}
	if i.Has("before") {
		for _, pos := range strings.Split(i.Value("positions"), ",") {
			n, _ := strconv.Atoi(pos)
			if n == i.Int("before") {
				return i.syntax("OPTION_CONFLICT", "Choose --before outside the moved block.")
			}
		}
	}
	return nil
}

func (i Input) validateArgs() error {
	a := i.Args
	n := len(a)
	invalid := i.syntax("INVALID_VALUE", "Invalid argument or resource kind.")
	missing := i.syntax("MISSING_INPUT", "Supply the required input.")
	conflict := i.syntax("OPTION_CONFLICT", "Incompatible inputs.")
	if slices.Contains(a, "") {
		return invalid
	}
	min, max := 0, 0
	var fixed, accepted, required string
	switch i.Path {
	case "auth setup":
		required = "client-id country"
	case "search track":
		if i.Has("isrc") {
			if i.Has("artist") || n > 0 {
				return conflict
			}
		} else {
			min, max = 1, 1
		}
	case "search artist", "search album", "search playlist", "suggest":
		min, max = 1, 1
	case "artist releases":
		min, max, fixed = 1, 1, "artist"
	case "album tracks":
		min, max, fixed = 1, 1, "album"
	case "proposal show", "proposal reject", "proposal approve", "proposal retry":
		min, max = 1, 1
	case "mix tracks":
		min, max = 1, 1
		if n > 0 && !validID(a[0]) {
			return invalid
		}
	case "show", "collection check", "collection save", "collection remove":
		min, max, accepted = 1, -1, kinds
	case "similar":
		min, max, accepted = 1, 1, "track|artist|album"
	case "radio":
		min, max, accepted = 1, 1, "track|artist"
	case "recommend":
		min, max, accepted = 1, -1, "track|playlist"
	case "collection list":
		min, max = 1, 1
		if n > 0 && !oneOf(a[0], kinds) {
			return invalid
		}
	case "select":
		if i.Has("rules") {
			for key := range i.Options {
				if !oneOf(key, "rules|fields|json|no-prompt") {
					return conflict
				}
			}
		} else {
			required = "from"
		}
	case "playlist find":
		min, max, fixed = 1, 1, "track"
	case "playlist create", "playlist add", "playlist rotate":
		min, max = 1, -1
		if i.Path != "playlist create" && n > 0 {
			if _, err := ParseRef(a[0], "playlist"); err != nil {
				return invalid
			}
			if n == 1 && !i.Has("stdin") {
				return i.syntax("MISSING_INPUT", "Supply TRACK... or --stdin.")
			}
		}
		if i.Path == "playlist rotate" {
			required = "max-size"
		}
		if n > 1 {
			if i.Has("stdin") {
				return conflict
			}
			for _, track := range a[1:] {
				if _, err := ParseRef(track, "track"); err != nil {
					return invalid
				}
			}
		}
	case "playlist list", "auth status", "auth login", "auth logout", "mix list", "proposal list":
	default:
		min, max, fixed = 1, 1, "playlist"
		switch i.Path {
		case "playlist edit":
			if !i.Has("name") && !i.Has("description") && !i.Has("visibility") {
				return missing
			}
		case "playlist remove":
			if !i.Has("positions") && !i.Has("entry") {
				return missing
			}
		case "playlist replace":
			required = "with"
			if !i.Has("position") && !i.Has("entry") {
				return missing
			}
		case "playlist move":
			required = "positions"
			if !i.Has("before") && !i.Has("end") {
				return missing
			}
		case "playlist copy":
			required = "positions to"
		case "playlist sort":
			required = "order"
		case "playlist duplicate":
			required = "name"
		case "playlist merge":
			required = "name"
			min, max = 2, -1
		case "playlist refresh":
			required = "count"
		case "analyze compare":
			min, max = 2, 2
		case "analyze reuse":
			min, max = 2, -1
		case "analyze alternatives":
			required = "position"
		case "analyze coverage":
			required = "fields"
		}
	}
	if n < min {
		return missing
	}
	if max >= 0 && n > max {
		return i.syntax("EXTRA_INPUT", "Too many arguments.")
	}
	for _, key := range strings.Fields(required) {
		if !i.Has(key) {
			return i.syntax("MISSING_INPUT", "Supply --"+key+".")
		}
	}
	if fixed != "" || accepted != "" {
		for _, raw := range a {
			ref, err := ParseRef(raw, fixed)
			if err != nil || accepted != "" && !oneOf(ref.Kind, accepted) {
				return invalid
			}
		}
	}
	return nil
}
