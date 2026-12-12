//go:build linux && !android

package linux

import (
	"github.com/nsgo-dev/nsgo/internal/engine"
	"github.com/nsgo-dev/nsgo/internal/platform/unixinstance"
)

type instance = unixinstance.Instance

func claimInstance(id, key string, args engine.Launch) (*instance, bool) {
	return unixinstance.Claim(id, key, args)
}

func claimStrictInstance(id, key string, args engine.Launch, handoff bool) (*instance, bool) {
	return unixinstance.ClaimStrict(id, key, args, handoff)
}

func instancePath(id, key string) (string, error) {
	return unixinstance.Path(id, key)
}
