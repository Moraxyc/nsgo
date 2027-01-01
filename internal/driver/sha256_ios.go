package driver

import "github.com/nsgo-dev/nsgo/internal/sysdigest"

// Sum256 uses the same system digest as streaming cache keys on iOS.
func Sum256(data []byte) [32]byte { return sysdigest.Sum256(data) }
