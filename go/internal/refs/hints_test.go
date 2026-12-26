package refs

import (
	"testing"
)

func TestHintsMarkdownAndResolution(t *testing.T) {
	title := "exists"
	input := "**[[12]]** and > [[Repo-Name]]\n\n`[[13]] note=900`\n\n```sh\n[[14]] note=901\n```\n\n    [[15]] note=902\n\n[valid destination](https://x/[[16]]/note=903)\n\n\\[[17]] [[:space:]] [[ -f x ]] **note=18** note=19"
	var resolved []Ref
	hints := Diagnose([]TextField{{"description", input}}, func(rs []Ref) []Resolved {
		resolved = rs
		return []Resolved{{Kind: "note", ID: 18, Title: &title}, {Kind: "note", ID: 19}}
	})
	if len(resolved) != 2 || resolved[0].ID != 18 || resolved[1].ID != 19 {
		t.Fatalf("references in code/destinations leaked: %+v", resolved)
	}
	if len(hints) != 3 {
		t.Fatalf("hints: %+v; prose=%q", hints, Prose(input))
	}
	if hints[0].Token != "[[12]]" || hints[1].Token != "[[Repo-Name]]" || hints[2].Token != "note=19" {
		t.Fatalf("hints: %+v", hints)
	}
}

func TestHintsDedupeResolutionAcrossFields(t *testing.T) {
	calls := 0
	hints := Diagnose([]TextField{{"title", "quest=77"}, {"steps[0].description", "quest=77 quest=77"}}, func(rs []Ref) []Resolved {
		calls++
		if len(rs) != 1 {
			t.Fatalf("expected one lookup: %+v", rs)
		}
		return []Resolved{{Kind: "quest", ID: 77}}
	})
	if calls != 1 || len(hints) != 2 || hints[1].Field != "steps[0].description" {
		t.Fatalf("hints: %+v", hints)
	}
}

func TestHintsForAuthoredInternalLinksAndMedia(t *testing.T) {
	var lookedUp []Ref
	hints := Diagnose([]TextField{{"description", "[note=8](?note=19#part) [other](https://external/?note=20) ![note=9](?attachment=7)"}}, func(rs []Ref) []Resolved { lookedUp = rs; return nil })
	if len(lookedUp) != 2 || lookedUp[0] != (Ref{Kind: "note", ID: 19}) || lookedUp[1] != (Ref{Kind: "attachment", ID: 7}) {
		t.Fatalf("unexpected targets: %+v", lookedUp)
	}
	if len(hints) != 2 {
		t.Fatalf("missing hints: %+v", hints)
	}
}
