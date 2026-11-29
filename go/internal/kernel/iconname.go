package kernel

import "github.com/quests-inc/quests/go/internal/platform/httpx"

// SafeIconName reports whether name is a plain file name fit to store under an icons directory.
// Lives in platform/httpx so the contexts that may not import kernel (identity) use it directly.
func SafeIconName(name string) bool {
	return httpx.SafeIconName(name)
}
