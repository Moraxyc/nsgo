package driver

// WebShowSelection is a script that scrolls the page, and the boxes around the selection that scroll by themselves, until the selection is in sight. What is in sight already stays where it is. A web view whose search leaves that to the app runs it after a match.
const WebShowSelection = `(() => {
	const selection = getSelection()
	if (!selection.rangeCount) return
	const range = selection.getRangeAt(0), start = range.startContainer
	const box = () => {
		const r = range.getBoundingClientRect()
		if (r.width || r.height) return r
		// The text of a field has no box of its own in the page.
		const node = start.childNodes[range.startOffset] || start
		return (node.nodeType === Node.ELEMENT_NODE ? node : node.parentElement || node.host).getBoundingClientRect()
	}
	// away is how far to scroll what shows from low to high for the match to stand in its middle, and 0 when the match is in sight.
	const away = (from, to, low, high) => from >= low && to <= high ? 0 : (from + to - low - high) / 2
	const root = document.scrollingElement
	for (let e = start; e; e = e.parentNode || e.host) {
		if (e.nodeType !== Node.ELEMENT_NODE || e === root || e === document.body || e === document.documentElement) continue
		const style = getComputedStyle(e), scrolls = (overflow) => overflow === "auto" || overflow === "scroll"
		const r = box(), top = e.getBoundingClientRect().top + e.clientTop, left = e.getBoundingClientRect().left + e.clientLeft
		const y = scrolls(style.overflowY) ? away(r.top, r.bottom, top, top + e.clientHeight) : 0
		const x = scrolls(style.overflowX) ? away(r.left, r.right, left, left + e.clientWidth) : 0
		if (x || y) e.scrollBy({left: x, top: y, behavior: "instant"})
	}
	const r = box(), view = visualViewport
	const y = away(r.top, r.bottom, view.offsetTop, view.offsetTop + view.height), x = away(r.left, r.right, view.offsetLeft, view.offsetLeft + view.width)
	if (x || y) scrollBy({left: x, top: y, behavior: "instant"})
})()`
