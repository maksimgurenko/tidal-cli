package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	gymRules  = "select --from favorites --from playlist:p4 --from similar:101 --from similar:102 --clean --max-per-artist 2 --section warm:10m:100-115 --section workout:40m:130-145 --section cool:10m:90-105"
	gymSmall  = "select --from playlist:p4 --bpm 130-145 --duration 16m --order bpm"
	gymCreate = "playlist create Gym --description Intervals --stdin --json"
	gymOrder  = "201 202 301 302 303 304 305 306 307 308 401 402"
	gymList   = "/v2/playlists/p10"
	gymItems  = gymList + "/relationships/items"
)

type gymTrack struct {
	title, artist string
	bpm           float64
	minutes       int
}

type gymFixture struct {
	catalogFixture
	sample                   string
	mu                       sync.Mutex
	tracks                   map[string]gymTrack
	sources                  [][]string
	trace, writes, saved     []string
	lost, verifying, created bool
}

func newGym(t *testing.T, sample string) *gymFixture {
	t.Helper()
	f := &gymFixture{sample: sample, tracks: map[string]gymTrack{}, sources: [][]string{
		strings.Fields("201 301 302 501"),
		strings.Fields("401 202 302 303 304 502"),
		strings.Fields("305 306 307"),
		strings.Fields("308 402 305"),
	}}
	for i, id := range strings.Fields(gymOrder) {
		bpm := map[byte]float64{'2': 115, '3': 138, '4': 95}[id[0]]
		f.tracks[id] = gymTrack{id, fmt.Sprint(i/2 + 1), bpm, 5}
	}
	f.tracks["501"] = gymTrack{"Unknown", "7", 0, 5}
	f.tracks["502"] = gymTrack{"Fast", "7", 150, 5}
	switch sample {
	case "full":
	case "short":
		f.tracks["308"] = gymTrack{"Brief", "5", 138, 1}
	case "small", "keep", "lost":
		f.sources[1] = strings.Fields("104 101 105 106 107 103")
		f.tracks = map[string]gymTrack{
			"104": {"Approach", "1", 129.9, 4}, "101": {"Run", "2", 138, 4}, "105": {"Step", "3", 130, 4},
			"106": {"Push", "4", 145, 4}, "107": {"Overdrive", "5", 145.1, 4}, "103": {"Drift", "6", 0, 4},
		}
		if sample == "keep" {
			f.sources[1] = append(f.sources[1], "101")
		}
		f.lost = sample == "lost"
	default:
		t.Fatal(sample)
	}
	rt := personalFixture(t, func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.serve(t, w, r)
	}, "collection.read", "playlists.read", "playlists.write")
	f.catalogFixture = catalogFixture{rt.Profile, &httptest.Server{URL: rt.BaseURL}, rt.Now()}
	return f
}

func (f *gymFixture) detail(t *testing.T, id string) string {
	a, ok := f.tracks[id]
	if !ok {
		t.Error("unexpected track", id)
	}
	attrs := map[string]any{"title": a.title, "duration": fmt.Sprintf("PT%dM", a.minutes), "explicit": false, "key": "C", "keyScale": "minor"}
	if a.bpm != 0 {
		attrs["bpm"] = a.bpm
	}
	raw, _ := json.Marshal(attrs)
	return fmt.Sprintf(`{"type":"tracks","id":%q,"attributes":%s,"relationships":{"artists":{"data":[{"type":"artists","id":%q}]},"usageRules":{"data":[{"type":"usageRules","id":"mx"}]}}}`, id, raw, a.artist)
}

const gymRights = `{"type":"usageRules","id":"mx","attributes":{"countryCode":"MX","subscription":["STREAM"]}}`

func (f *gymFixture) serve(t *testing.T, w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	q := r.URL.Query()
	cursor := q.Get("page[cursor]")
	f.trace = append(f.trace, strings.TrimSpace(r.Method+" "+p+" "+cursor))
	if r.Method != "GET" {
		b, err := io.ReadAll(r.Body)
		f.writes = append(f.writes, string(b))
		deleting := r.Method == "DELETE" && p == gymList && f.created && len(b) == 0
		if err != nil || (!deleting && r.Method != "POST") || r.URL.RawQuery != "" || r.Header.Get("Authorization") != "Bearer "+fixtureUserToken || r.Header.Get("Idempotency-Key") == "" {
			t.Error("unexpected mutation", r.Method, p)
			w.WriteHeader(400)
			return
		}
		if deleting {
			f.created = false
			f.saved = nil
			w.WriteHeader(http.StatusNoContent)
			return
		}
		switch p {
		case "/v2/playlists":
			f.created = true
			if f.lost {
				panic(http.ErrAbortHandler)
			}
			w.WriteHeader(201)
			io.WriteString(w, `{"data":{"type":"playlists","id":"p10"}}`)
		case gymItems:
			var body struct{ Data []struct{ ID string } }
			if json.Unmarshal(b, &body) != nil || len(body.Data) == 0 {
				t.Error("invalid append")
				w.WriteHeader(400)
				return
			}
			for _, row := range body.Data {
				f.saved = append(f.saved, row.ID)
			}
			io.WriteString(w, string(b))
		default:
			t.Error("unexpected write", p)
			w.WriteHeader(400)
		}
		return
	}
	const favorites = "/v2/userCollectionTracks/me/relationships/items"
	if p == favorites {
		if r.Header.Get("Authorization") != "Bearer "+fixtureUserToken {
			t.Error("favorites require personal grant")
		}
	} else if q.Get("countryCode") != "MX" {
		t.Error("wrong region", r.URL)
	}
	if f.verifying && strings.HasPrefix(p, gymList) && r.Header.Get("Cache-Control") != "no-cache, no-store" {
		t.Error("cached verification")
	}
	if strings.HasPrefix(p, gymList) && !f.created {
		t.Error("playlist does not exist")
		w.WriteHeader(404)
		return
	}
	var ids []string
	switch p {
	case "/v2/playlists":
		if q.Get("filter[owners.id]") != "me" || f.created || r.Header.Get("Authorization") != "Bearer "+fixtureUserToken {
			t.Error("unexpected owned list read")
		}
		io.WriteString(w, `{"data":[]}`)
		return
	case "/v2/searchResults":
		if q.Get("filter[query]") != "gym techno" {
			t.Error(q)
		}
		fmt.Fprintf(w, `{"data":[{"type":"searchResults","id":"q","relationships":{"playlists":{"data":[{"type":"playlists","id":"p4"}]}}}],"included":[%s]}`, f.public())
		return
	case "/v2/playlists/p4":
		fmt.Fprintf(w, `{"data":%s}`, f.public())
		return
	case favorites:
		ids = f.sources[0]
	case "/v2/playlists/p4/relationships/items":
		ids = f.sources[1]
	case "/v2/tracks/101/relationships/similarTracks":
		ids = f.sources[2]
	case "/v2/tracks/102/relationships/similarTracks":
		ids = f.sources[3]
	case gymList:
		io.WriteString(w, `{"data":{"type":"playlists","id":"p10","attributes":{"name":"Gym","accessType":"UNLISTED","description":"Intervals"},"relationships":{"owners":{"data":[{"type":"users","id":"u1"}]}}}}`)
		return
	case gymItems:
		ids = f.saved
	default:
		if id, ok := strings.CutPrefix(p, "/v2/tracks/"); ok {
			fmt.Fprintf(w, `{"data":%s,"included":[%s]}`, f.detail(t, id), gymRights)
			return
		}
		t.Error("unexpected read", r.URL)
		w.WriteHeader(404)
		return
	}
	start, end := 0, len(ids)
	next := ""
	switch cursor {
	case "":
		if end > 1 {
			end /= 2
			next = `,"links":{"next":"?page[cursor]=two"}`
		}
	case "two":
		start = end / 2
	default:
		t.Error("wrong cursor", cursor)
		w.WriteHeader(400)
		return
	}
	var links []string
	included := []string{gymRights}
	for i := start; i < end; i++ {
		id := ids[i]
		meta := ""
		if strings.HasPrefix(p, "/v2/playlists/") {
			meta = fmt.Sprintf(`,"meta":{"itemId":"e%d"}`, i+1)
		}
		links = append(links, fmt.Sprintf(`{"type":"tracks","id":%q%s}`, id, meta))
		if !slices.Contains(ids[start:i], id) {
			included = append(included, f.detail(t, id))
		}
	}
	fmt.Fprintf(w, `{"data":[%s],"included":[%s]%s}`, strings.Join(links, ","), strings.Join(included, ","), next)
}

func (f *gymFixture) public() string {
	return fmt.Sprintf(`{"type":"playlists","id":"p4","attributes":{"name":"Gym Techno","playlistType":"USER","accessType":"PUBLIC","numberOfItems":%d},"relationships":{"owners":{"data":[{"type":"users","id":"coach"}]}}}`, len(f.sources[1]))
}

// Manual fixture for shell pipelines. EOF closes the ephemeral server and
// removes the profile. See dev/T43.md for the standalone executable example.
func TestGymService(t *testing.T) {
	idx := slices.Index(os.Args, "--")
	if idx < 0 || len(os.Args) != idx+2 {
		t.Skip("manual fixture only")
	}
	f := newGym(t, os.Args[idx+1])
	fmt.Println(f.profile, f.server.URL, f.now.Format(time.RFC3339Nano))
	io.Copy(io.Discard, os.Stdin)
}
