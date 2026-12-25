package cli

import (
	"encoding/json"
	"strconv"
	"strings"
)

func pipeString(v any) bool { s, _ := v.(string); return s != "" }
func pipeBool(v any) bool   { _, ok := v.(bool); return ok }
func pipeNumber(v any) bool {
	n, ok := v.(json.Number)
	f, err := n.Float64()
	return ok && err == nil && f >= 0
}

// Missing and null are distinct in the selection contract.
func nullable(obj map[string]any, key string, valid func(any) bool) bool {
	v, present := obj[key]
	return present && (v == nil || valid(v))
}

// All counts and positions are nonnegative. -1 denotes invalid input.
func pipeInt(v any) int {
	raw, _ := v.(json.Number)
	n, err := strconv.Atoi(string(raw))
	if err != nil || n < 0 {
		return -1
	}
	return n
}

func stringList(v any) bool {
	values, _ := v.([]any)
	for _, s := range values {
		if !pipeString(s) {
			return false
		}
	}
	return len(values) > 0
}

func validConstraints(c map[string]any) bool {
	if c["duplicates"] != "skip" && c["duplicates"] != "keep" || !pipeBool(c["clean"]) || !pipeBool(c["space-artists"]) {
		return false
	}
	for k, v := range c {
		switch k {
		case "duplicates", "clean", "space-artists":
		case "duration", "max-popularity":
			if !pipeNumber(v) {
				return false
			}
		case "count", "max-per-artist":
			if pipeInt(v) < 1 {
				return false
			}
		case "exclude-artist":
			if !stringList(v) {
				return false
			}
		case "key", "scale", "year", "order", "bpm":
			if !pipeString(v) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func validSection(s map[string]any) bool {
	if !nullable(s, "label", pipeString) || !pipeNumber(s["achieved"]) || !pipeBool(s["partialDuration"]) {
		return false
	}
	for _, key := range []string{"bpmMin", "bpmMax", "target", "gap", "excess"} {
		if !nullable(s, key, pipeNumber) {
			return false
		}
	}
	if (s["bpmMin"] == nil) != (s["bpmMax"] == nil) || (s["target"] == nil) != (s["gap"] == nil) || (s["target"] == nil) != (s["excess"] == nil) {
		return false
	}
	excluded, _ := s["excluded"].(map[string]any)
	for _, key := range strings.Fields("duplicate excludedSource unavailable unknownAvailability unknownDuration unknownBpm outsideBpm key scale year maxPopularity clean excludeArtist maxPerArtist") {
		if pipeInt(excluded[key]) < 0 {
			return false
		}
	}
	return true
}

func validOrigins(v any, sources int) bool {
	origins, _ := v.([]any)
	for _, raw := range origins {
		o, _ := raw.(map[string]any)
		index := pipeInt(o["sourceIndex"])
		if index < 1 || index > sources || !nullable(o, "position", func(v any) bool { return pipeInt(v) > 0 }) || !nullable(o, "entryId", pipeString) || !nullable(o, "seed", pipeString) {
			return false
		}
	}
	return len(origins) > 0
}

// Validate structure and indexes only. Never resolve reported sources,
// rerun constraints, or use claimed eligibility or duplicate policy.
func validReport(r map[string]any, rows int) bool {
	sources, _ := r["sources"].([]any)
	constraints, _ := r["constraints"].(map[string]any)
	selected, _ := r["selected"].([]any)
	sections, _ := r["sections"].([]any)
	adjacent, ok := r["adjacent"].([]any)
	if !ok || len(selected) != rows || len(sources) == 0 || len(sections) == 0 || !validConstraints(constraints) {
		return false
	}
	for _, raw := range sources {
		src, _ := raw.(map[string]any)
		if !pipeString(src["source"]) || !pipeBool(src["excluded"]) || pipeInt(src["examined"]) < 0 || src["complete"] != true {
			return false
		}
	}
	offset := 0
	for i, raw := range sections {
		s, _ := raw.(map[string]any)
		count := pipeInt(s["selected"])
		if count < 0 || count > rows-offset || !validSection(s) || len(sections) > 1 && s["label"] == nil {
			return false
		}
		for _, item := range selected[offset : offset+count] {
			row, _ := item.(map[string]any)
			if pipeInt(row["section"]) != i+1 || !validOrigins(row["origins"], len(sources)) {
				return false
			}
		}
		offset += count
	}
	for _, raw := range adjacent {
		pair, _ := raw.(map[string]any)
		left := pipeInt(pair["left"])
		if left < 1 || left >= rows || pipeInt(pair["right"]) != left+1 || !stringList(pair["artistIds"]) {
			return false
		}
	}
	return offset == rows
}
