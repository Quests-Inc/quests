/** Grow a textarea to its text. Shared by the notes editor and inline description edits.
 * Restores the page scroll: measuring via height:auto shrinks the page and the
 * browser clamps scrollTop, so typing would throw the page to the top. */
export function growTextarea(ta: HTMLTextAreaElement | null, scroller?: HTMLElement | null) {
  if (!ta) return
  const top = scroller?.scrollTop ?? 0
  const winTop = window.scrollY
  ta.style.height = 'auto'
  let h = ta.scrollHeight
  ta.style.height = `${h}px`
  // An explicit height can nudge scrollHeight up and clip the last lines under overflow:hidden.
  for (let i = 0; i < 3 && ta.scrollHeight > h; i++) {
    h = ta.scrollHeight
    ta.style.height = `${h}px`
  }
  if (scroller && scroller.scrollTop !== top) scroller.scrollTop = top
  if (window.scrollY !== winTop) window.scrollTo({ top: winTop })
}
