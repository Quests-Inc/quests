package refs

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

// Hint is advisory: saving succeeds even when a reference cannot render.
type Hint struct {
	Code    string `json:"code"`
	Field   string `json:"field"`
	Token   string `json:"token"`
	Message string `json:"message"`
}

type TextField struct{ Field, Text string }

var wikiRef = regexp.MustCompile(`\[\[([\pL\pN_][\pL\pN_ .:/=|#-]*)\]\]`)

// Prose keeps Markdown text while excluding fenced/indented code, inline code,
// HTML blocks and external link destinations. Internal link/image destinations
// are checked; their authored captions remain literal. Emphasis and quotations remain prose.
func Prose(source string) string {
	src := []byte(source)
	root := goldmark.DefaultParser().Parse(text.NewReader(src))
	var out strings.Builder
	_ = ast.Walk(root, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		switch link := n.(type) {
		case *ast.Link:
			if entering {
				dest := string(link.Destination)
				if strings.HasPrefix(dest, "?") || strings.HasPrefix(dest, "/?") {
					out.WriteString("\n" + dest + "\n")
				}
				return ast.WalkSkipChildren, nil
			}
		case *ast.Image:
			if entering {
				dest := string(link.Destination)
				if strings.HasPrefix(dest, "?attachment=") || strings.HasPrefix(dest, "attachment=") {
					out.WriteString("\n" + dest + "\n")
				}
				return ast.WalkSkipChildren, nil
			}
		}
		switch value := n.(type) {
		case *ast.FencedCodeBlock, *ast.CodeBlock, *ast.CodeSpan, *ast.HTMLBlock, *ast.RawHTML:
			if entering {
				out.WriteByte('\n')
				return ast.WalkSkipChildren, nil
			}
		case *ast.Text:
			if entering {
				out.Write(value.Segment.Value(src))
			}
		case *ast.String:
			if entering {
				out.Write(value.Value)
			}
		}
		if !entering && n.Type() == ast.TypeBlock {
			out.WriteByte('\n')
		}
		return ast.WalkContinue, nil
	})
	return out.String()
}

// Diagnose resolves valid tokens once across all fields. A nil title means the
// target is unavailable, not necessarily absent: never suggest a different workspace's title.
func Diagnose(fields []TextField, resolve func([]Ref) []Resolved) []Hint {
	var hints []Hint
	var parsed [][]Ref
	var all []Ref
	for _, f := range fields {
		prose := Prose(f.Text)
		for _, loc := range wikiRef.FindAllStringIndex(prose, -1) {
			// An escaped wiki token is an intentional literal.
			slash := 0
			for i := loc[0] - 1; i >= 0 && prose[i] == '\\'; i-- {
				slash++
			}
			if slash%2 == 1 {
				continue
			}
			tok := prose[loc[0]:loc[1]]
			hints = append(hints, Hint{"unsupported_reference", f.Field, tok,
				"Wiki-link syntax is not supported. Use an explicit entity token such as note=123, quest=123 or repo=123 after checking the target."})
		}
		rs := Parse(prose)
		parsed = append(parsed, rs)
		all = append(all, rs...)
	}
	if len(all) == 0 {
		return hints
	}
	seen := map[Ref]bool{}
	unique := make([]Ref, 0, len(all))
	for _, r := range all {
		if !seen[r] {
			seen[r] = true
			unique = append(unique, r)
		}
	}
	available := map[Ref]bool{}
	for _, r := range resolve(unique) {
		available[Ref{r.Kind, r.ID}] = r.Title != nil
	}
	for i, rs := range parsed {
		for _, r := range rs {
			if available[r] {
				continue
			}
			tok := fmt.Sprintf("%s=%d", r.Kind, r.ID)
			hints = append(hints, Hint{"unresolved_reference", fields[i].Field, tok,
				"Target not found or unavailable in the current workspace. Check the entity kind and id."})
		}
	}
	return hints
}
