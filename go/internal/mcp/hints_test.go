package mcp

import (
	"strings"
	"testing"
)

func TestHintsSurviveGetTruncationAndCompactMutation(t *testing.T) {
	const payload = `{"id":5,"title":"q","status":"active","progress_label":"0 / 1","description":"before [[12]] after","hints":[{"code":"unsupported_reference","field":"description","token":"[[12]]","message":"Use note=12 after checking the target"}]}`
	f := &fakeAPI{routes: map[string]string{"GET /api/quests/5": payload, "PATCH /api/quests/5": payload}}
	s, _ := newTestServer(t, f)
	responses := rpc(t, s, call(1, "get_quest", `{"id":5,"max_chars":1}`), call(2, "update_quest", `{"id":5,"description":"before [[12]] after"}`))
	for _, r := range responses {
		text, isErr := result(t, r)
		if isErr || !strings.Contains(text, `"hints":[`) || !strings.Contains(text, `"token":"[[12]]"`) {
			t.Fatalf("hints were lost: %s", text)
		}
	}
}
