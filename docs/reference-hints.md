# Reference hints

Successful single-entity API reads and mutations may contain an optional `hints` array.
It is advisory: saving succeeds, and the API does not rewrite text or choose a target.
No `hints` key is emitted when nothing needs attention. Existing `refs` retain their shape.

```json
{
  "hints": [
    {
      "code": "unsupported_reference",
      "field": "description",
      "token": "[[1106]]",
      "message": "Wiki-link syntax is not supported. Use an explicit entity token such as note=123, quest=123 or repo=123 after checking the target."
    },
    {
      "code": "unresolved_reference",
      "field": "steps[0].description",
      "token": "note=999999",
      "message": "Target not found or unavailable in the current workspace. Check the entity kind and id."
    }
  ]
}
```

Coverage: notes, quests, questlines, steps, templates, calendar events, and `/api/context`.
The fields are titles and descriptions, including nested steps and the note/quest in a
context response. Lists are unchanged. Mutation hints describe the saved result, so note
insert/replace operations are checked with their surrounding Markdown. Deleted targets and
targets outside the request workspace are unresolved; private note bodies are never inspected.

Markdown is parsed with Goldmark. Fenced and indented code blocks, inline code, HTML blocks,
external link destinations, and escaped wiki tokens are excluded. Explicit internal
link destinations (`?note=123`, including fragments) and attachment destinations
are checked; authored link captions are not interpreted as automatic references. Emphasis, headings and quotations
are checked. Shell tests `[[ -f file ]]` and POSIX character classes `[[:space:]]` do not match
the wiki-link pattern. A numeric wiki-link does not identify its entity kind unambiguously;
the caller must choose `note=`, `quest=`, etc.

MCP forwards API hints from all successful tool requests, including compact mutation results.
It collects hints before clipping long descriptions and preserves `field` paths from the API
(e.g. `note.description` for a context read). Older API servers without this field continue to
work but cannot provide diagnostics. The browser may ignore this additive metadata; no modal
confirmation is required.
