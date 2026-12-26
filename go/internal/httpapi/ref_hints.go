package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"regexp"
	"sort"
	"strconv"

	"github.com/quests-inc/quests/go/internal/refs"
)

// Only JSON entity reads/mutations: lists, file transfers and websocket streams
// keep their existing shape and writer capabilities.
var hintEntityPath = regexp.MustCompile(`^/api/(notes|quests|questlines|templates|steps|calendar/events)(/[0-9]+)?(/steps(/[0-9]+)?|/copy|/ack-failure)?$`)
var hintCollectionPath = regexp.MustCompile(`^/api/(notes|quests|questlines|templates|calendar/events)$`)

func (s *Server) referenceHints(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		applies := hintEntityPath.MatchString(r.URL.Path) && (r.Method != http.MethodGet || !hintCollectionPath.MatchString(r.URL.Path))
		if r.URL.Path == "/api/context" {
			applies = true
		}
		if applies {
			w = &hintWriter{ResponseWriter: w, server: s, request: r}
		}
		next.ServeHTTP(w, r)
	})
}

type hintWriter struct {
	http.ResponseWriter
	server  *Server
	request *http.Request
}

func (w *hintWriter) TransformJSON(status int, v any) any {
	if status < 200 || status >= 300 {
		return v
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var obj map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if dec.Decode(&obj) != nil || obj == nil {
		return v
	}
	fields := referenceTextFields(obj, "")
	hints := refs.Diagnose(fields, func(list []refs.Ref) []refs.Resolved { return w.server.resolveRefs(w.request, list) })
	if len(hints) == 0 {
		return v
	}
	obj["hints"] = hints
	return obj
}

func referenceTextFields(obj map[string]any, prefix string) []refs.TextField {
	var fields []refs.TextField
	private, _ := obj["is_private"].(bool)
	for _, key := range []string{"title", "description"} {
		if key == "description" && private {
			continue
		}
		if value, ok := obj[key].(string); ok {
			fields = append(fields, refs.TextField{Field: prefix + key, Text: value})
		}
	}
	// These are actual entity payloads, not backlinks, search snippets, attachment
	// filenames, automation code, secret values or reference labels.
	for _, key := range []string{"note", "quest", "step", "template", "steps"} {
		switch value := obj[key].(type) {
		case map[string]any:
			fields = append(fields, referenceTextFields(value, prefix+key+".")...)
		case []any:
			for i, row := range value {
				if entity, ok := row.(map[string]any); ok {
					fields = append(fields, referenceTextFields(entity, prefix+key+"["+strconv.Itoa(i)+"].")...)
				}
			}
		}
	}
	sort.SliceStable(fields, func(i, j int) bool { return fields[i].Field < fields[j].Field })
	return fields
}
