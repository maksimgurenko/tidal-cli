package tidal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"tidal-cli/internal/library"
)

type Reader struct {
	Client           *http.Client
	BaseURL, Country string
	Now              func() time.Time
}

func (r Reader) Binding() string { return r.BaseURL + "|" + r.Country }

var errLink = errors.New("Invalid or untrusted page link.")

func (r Reader) endpoint(q library.Query, link string) (string, error) {
	base, err := url.Parse(r.BaseURL)
	if err != nil || base.Host == "" || base.User != nil || !strings.HasPrefix(q.Path, "/v2/") {
		return "", errLink
	}
	target := q.Path
	if link != "" {
		target = link
	}
	u, err := url.Parse(target)
	if err != nil || u.User != nil || u.Fragment != "" || u.Opaque != "" {
		return "", errLink
	}
	if !u.IsAbs() && u.Host == "" && strings.HasPrefix(u.Path, "/") && !strings.HasPrefix(u.Path, "/v2/") {
		u.Path = "/v2" + u.Path
	}
	initial, err := base.Parse(q.Path)
	if err != nil {
		return "", errLink
	}
	u = initial.ResolveReference(u)
	if u.Host != base.Host || u.Scheme != base.Scheme || !strings.HasPrefix(u.Path, "/v2/") {
		return "", errLink
	}
	// A nested search page can leave the initial collection only for
	// the selected relationship. All other traversals stay on one path.
	if u.EscapedPath() != initial.EscapedPath() {
		prefix := initial.EscapedPath() + "/"
		tail := strings.Split(strings.TrimPrefix(u.EscapedPath(), prefix), "/")
		if q.Relationship == "" || !strings.HasPrefix(u.EscapedPath(), prefix) || len(tail) != 3 || tail[0] == "" || tail[1] != "relationships" || tail[2] != q.Relationship {
			return "", errLink
		}
	}
	params, err := url.ParseQuery(u.RawQuery)
	if err != nil || params.Has("replaceMedia") {
		return "", errLink
	}
	for key, values := range params {
		if strings.HasPrefix(key, "filter[") && !slices.Equal(values, q.Params[key]) {
			return "", errLink
		}
	}
	if link == "" || u.Path == initial.Path {
		for key, v := range q.Params {
			if key == "replaceMedia" {
				return "", errLink
			}
			if params.Has(key) && !slices.Equal(params[key], v) {
				return "", errLink
			}
			params[key] = v
		}
	}
	if r.Country != "" && !strings.HasPrefix(q.Path, "/v2/userCollection") {
		if params.Has("countryCode") && !slices.Equal(params["countryCode"], []string{r.Country}) {
			return "", errLink
		}
		params.Set("countryCode", r.Country)
	}
	include := slices.Clone(q.Include)
	if q.Relationship != "" && !slices.Contains(include, q.Relationship) {
		include = append(include, q.Relationship)
	}
	if len(include) > 0 {
		params["include"] = include
	}
	u.RawQuery = params.Encode()
	return u.String(), nil
}

func (r Reader) ReadPage(ctx context.Context, q library.Query, link string) (library.Page, error) {
	var empty library.Page
	endpoint, err := r.endpoint(q, link)
	if err != nil {
		return empty, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return empty, errLink
	}
	req.Close = true
	req.Header.Set("Accept", "application/vnd.api+json")
	client := *r.Client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return empty, ctx.Err()
		}
		return empty, requestError{err}
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 200:
		p, err := decodePage(res.Body, q, link == "", r.Country, r.Now())
		if ctx.Err() != nil {
			return empty, ctx.Err()
		}
		if err == nil && p.Next != "" {
			p.Next, p.NextError = r.next(q, req.URL, p)
		}
		return p, err
	case 403:
		if link == "" && strings.HasPrefix(q.Path, "/v2/playlists/") && strings.Count(q.Path, "/") == 3 && restrictedPlaylist(res.Body) {
			return empty, library.ErrPlaylistRestricted
		}
		return empty, library.ErrAccess
	case 401:
		return empty, library.ErrAccess
	case 404:
		return empty, library.ErrNotFound
	case 429:
		return empty, rateLimit(res.Header.Get("Retry-After"), r.Now())
	default:
		return empty, fmt.Errorf("Page request failed (HTTP %d).", res.StatusCode)
	}
}

func (r Reader) next(q library.Query, current *url.URL, p library.Page) (string, error) {
	expected := current.EscapedPath()
	if p.ParentID != "" {
		expected += "/" + url.PathEscape(p.ParentID) + "/relationships/" + q.Relationship
	}
	if strings.HasPrefix(p.Next, "?") {
		p.Next = expected + p.Next
	}
	next, err := r.endpoint(q, p.Next)
	if err != nil {
		return "", err
	}
	u, err := url.Parse(next)
	if err != nil || u.EscapedPath() != expected {
		return "", errLink
	}
	if next == current.String() {
		return "", library.ErrLoop
	}
	return next, nil
}

func rateLimit(header string, now time.Time) error {
	seconds, err := strconv.ParseUint(header, 10, 64)
	if err != nil {
		when, e := http.ParseTime(header)
		if e != nil {
			return RateLimitError("Rate limited. No delay supplied. Wait before a manual retry.")
		}
		seconds = uint64(max(0, math.Ceil(when.Sub(now).Seconds())))
	}
	return RateLimitError(fmt.Sprintf("Rate limited. Wait at least %d seconds before a manual retry.", seconds))
}

// Preserve typed credential failures for command wiring without exposing URLs.
type requestError struct{ cause error }

func (e requestError) Error() string { return "Page request failed." }
func (e requestError) Unwrap() error { return e.cause }

// The schema documents generic 403s only. This specific code is a synthetic
// contract pending T52 validation. Never classify by human-readable detail.
func restrictedPlaylist(body io.Reader) bool {
	var doc struct {
		Errors []struct{ Status, Code string }
	}
	b, err := io.ReadAll(io.LimitReader(body, 8193))
	return err == nil && len(b) <= 8192 && json.Unmarshal(b, &doc) == nil && len(doc.Errors) == 1 &&
		doc.Errors[0].Status == "403" && doc.Errors[0].Code == "PLAYLIST_RESTRICTED"
}
