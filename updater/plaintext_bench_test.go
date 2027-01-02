package updater

import "testing"

const benchReleaseNotes = `## What's new in 2.4.0 ##

Sync is now **much faster** across *macOS*, *Linux*, and *Windows*, with
lower memory usage and cleaner error reporting.

### Highlights

- Faster incremental sync using ` + "`nsgo build`" + ` and [manifest patches](https://example.com/docs/patches)
- Fixed a crash in ` + "`snake_case_name`" + ` handling when **offline**
- Added dark theme support and ~~legacy fallback~~ removal
  - Nested item with _emphasis_ and ![badge](badge.png)

| Platform | Size | Notes |
|:---|---:|:---|
| macOS | ` + "`12 MB`" + ` | Universal binary |
| Linux | ` + "`10 MB`" + ` | AppImage & deb |

` + "```go\nfunc main() {\n\tprintln(\"hello\")\n}\n```" + `

Plain trailing paragraph with no special formatting at all.
`

func BenchmarkPlainText(b *testing.B) {
	b.SetBytes(int64(len(benchReleaseNotes)))
	b.ReportAllocs()
	b.ResetTimer()
	var sink string
	for range b.N {
		sink = plainText(benchReleaseNotes)
	}
	if sink == "" {
		b.Fatal("empty")
	}
}
