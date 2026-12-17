package knowledge

import (
	"fmt"

	"github.com/quests-inc/quests/go/internal/platform/timeutil"
)

func NoteToRead(n Note) NoteRead {
	out := NoteRead{
		ID: n.ID, Title: n.Title, Description: n.Description, Pinned: n.Pinned,
		IsReadme: n.IsReadme, IsPrivate: n.IsPrivate, IsCategory: n.IsCategory, IsSample: n.IsSample,
		SortOrder: n.SortOrder, ParentID: n.ParentID, Color: n.Color, Icon: n.Icon,
		CreatedAt: timeutil.ToUTCISO(&n.CreatedAt), UpdatedAt: timeutil.ToUTCISO(&n.UpdatedAt),
	}
	if n.CustomIcon != nil && *n.CustomIcon != "" {
		icon := *n.CustomIcon
		out.CustomIcon = &icon
		u := fmt.Sprintf("/api/notes/%d/icon", n.ID)
		if iso := timeutil.ToUTCISO(&n.UpdatedAt); iso != nil {
			u += "?v=" + *iso
		}
		out.IconURL = &u
	}
	return out
}

func NoteBrief(n Note) NoteBriefRead {
	out := NoteBriefRead{
		ID: n.ID, Title: n.Title, ParentID: n.ParentID, Pinned: n.Pinned, IsReadme: n.IsReadme,
		IsPrivate: n.IsPrivate, IsCategory: n.IsCategory, IsSample: n.IsSample, Color: n.Color, Icon: n.Icon,
	}
	if n.CustomIcon != nil && *n.CustomIcon != "" {
		u := fmt.Sprintf("/api/notes/%d/icon", n.ID)
		out.IconURL = &u
	}
	return out
}
