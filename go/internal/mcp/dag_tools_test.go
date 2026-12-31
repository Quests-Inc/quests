package mcp

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func decodeToolResult(t *testing.T, resp map[string]any) (map[string]any, bool) {
	t.Helper()
	res, _ := resp["result"].(map[string]any)
	isErr, _ := res["isError"].(bool)
	content, _ := res["content"].([]any)
	if len(content) == 0 {
		return nil, isErr
	}
	txt, _ := content[0].(map[string]any)["text"].(string)
	var out map[string]any
	_ = json.Unmarshal([]byte(txt), &out)
	return out, isErr
}

func TestMCPQuestDAGAndLifecycleTools(t *testing.T) {
	routes := map[string]string{
		"GET /api/workspaces": `{"current":1,"workspaces":[{"id":1,"name":"Основное"}]}`,
		"GET /api/questlines": `[]`,
		"POST /api/quests":    `{"id":42,"status":"in_progress","progress_label":"0 / 2","steps":[{"id":101},{"id":102}]}`,
		"GET /api/quests": `{"items":[
			{"id":42,"title":"CI","status":"in_progress","significance":"common","pinned":false,"automated":true,"in_auto_progress":true,"failure_policy":"continue","failure_inbox":false,"progress_label":"0 / 2","steps_done":0,"steps_total":2,"updated_at":"2026-12-31T10:00:00Z"}
		],"total":1,"truncated":false}`,
		"GET /api/quests/42": `{"id":42,"title":"CI","description":"","status":"in_progress","significance":"common","pinned":false,"overlay_hidden":false,"automated":true,"failure_policy":"continue","failure_inbox":false,"in_auto_progress":true,"progress_label":"0 / 2","steps_done":0,"steps_total":2,"steps":[
			{"id":101,"title":"Build","done":false,"status":"failed","fail_reason":"exit 1","progress_current":0,"progress_total":1,"description":"","depends_on_ids":[]},
			{"id":102,"title":"Deploy","done":false,"status":"pending","progress_current":0,"progress_total":1,"description":"","depends_on_ids":[101],"blocked":true,"blocked_by":[101],"blocked_by_failed":true}
		]}`,
		"POST /api/quests/42/steps/101/retry": `{"id":42,"status":"in_progress","progress_label":"0 / 2"}`,
		"POST /api/quests/42/steps/102/skip":  `{"id":42,"status":"in_progress","progress_label":"1 / 2"}`,
	}
	var lastBody, lastQuery string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/api/workspaces" {
			lastBody = string(b)
			lastQuery = r.URL.RawQuery
		}
		key := r.Method + " " + r.URL.Path
		body, ok := routes[key]
		if !ok {
			w.WriteHeader(404)
			_, _ = io.WriteString(w, `{"detail":"no route `+key+`"}`)
			return
		}
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(ts.Close)
	s := New(NewClient(ts.URL, "tok"), "test")

	// 1. create_quest sends key, depends_on, and failure_policy.
	resps := rpc(t, s, call(1, "create_quest", `{
		"title":"CI","questline":"none","failure_policy":"continue",
		"steps":[
			{"key":"build","title":"Build","check_command":"go build","run_mode":"once","run_on":"dev"},
			{"key":"deploy","title":"Deploy","depends_on":["build"]}
		]
	}`))
	if _, isErr := decodeToolResult(t, resps[0]); isErr {
		t.Fatalf("create_quest error: %v", resps[0])
	}
	var sent map[string]any
	if err := json.Unmarshal([]byte(lastBody), &sent); err != nil {
		t.Fatal(err)
	}
	if sent["failure_policy"] != "continue" {
		t.Fatalf("failure_policy not forwarded: %v", sent)
	}
	steps := sent["steps"].([]any)
	s1 := steps[0].(map[string]any)
	s2 := steps[1].(map[string]any)
	if s1["key"] != "build" || len(s2["depends_on"].([]any)) != 1 || s2["depends_on"].([]any)[0] != "build" {
		t.Fatalf("DAG step fields not forwarded: %+v", steps)
	}

	// 2. list_quests defaults to active,in_progress,expired and exposes in_auto_progress + failure_policy.
	resps = rpc(t, s, call(2, "list_quests", `{}`))
	if !strings.Contains(lastQuery, "status=active%2Cin_progress%2Cexpired") {
		t.Fatalf("list_quests default status query = %q", lastQuery)
	}
	listOut, isErr := decodeToolResult(t, resps[0])
	if isErr {
		t.Fatalf("list_quests error: %v", resps[0])
	}
	item := listOut["items"].([]any)[0].(map[string]any)
	if item["failure_policy"] != "continue" {
		t.Fatalf("expected failure_policy=continue in slimQuest, got %v", item)
	}
	flags := item["flags"].([]any)
	hasAutoProg := false
	for _, fl := range flags {
		if fl == "in_auto_progress" {
			hasAutoProg = true
		}
	}
	if !hasAutoProg {
		t.Fatalf("expected in_auto_progress flag in slimQuest, got %v", flags)
	}

	// 3. get_quest step summaries expose status, fail_reason, depends_on_ids, blocked, blocked_by_failed.
	resps = rpc(t, s, call(3, "get_quest", `{"id":42}`))
	getOut, isErr := decodeToolResult(t, resps[0])
	if isErr {
		t.Fatalf("get_quest error: %v", resps[0])
	}
	gotSteps := getOut["steps"].([]any)
	gs1 := gotSteps[0].(map[string]any)
	gs2 := gotSteps[1].(map[string]any)
	if gs1["status"] != "failed" || gs1["fail_reason"] != "exit 1" {
		t.Fatalf("step 1 failure info missing: %v", gs1)
	}
	if gs2["blocked"] != true || gs2["blocked_by_failed"] != true || len(gs2["depends_on_ids"].([]any)) != 1 {
		t.Fatalf("step 2 DAG block info missing: %v", gs2)
	}

	// 4. retry_step and skip_step call the dedicated endpoints.
	resps = rpc(t, s, call(4, "retry_step", `{"quest_id":42,"step_id":101}`))
	if _, isErr := decodeToolResult(t, resps[0]); isErr {
		t.Fatalf("retry_step failed: %v", resps[0])
	}
	resps = rpc(t, s, call(5, "skip_step", `{"quest_id":42,"step_id":102}`))
	if _, isErr := decodeToolResult(t, resps[0]); isErr {
		t.Fatalf("skip_step failed: %v", resps[0])
	}

	// 5. update_steps supports retry and skip ops.
	resps = rpc(t, s, call(6, "update_steps", `{"quest_id":42,"ops":[{"op":"retry","step_id":101},{"op":"skip","step_id":102}]}`))
	if _, isErr := decodeToolResult(t, resps[0]); isErr {
		t.Fatalf("update_steps retry/skip failed: %v", resps[0])
	}
}
