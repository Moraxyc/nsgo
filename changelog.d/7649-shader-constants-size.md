### Changed

- Make apps smaller on every platform by linking no `math/big` for shader IR. (#7649 by @houko)
- Make iOS and web apps smaller by linking no `image/png` where nothing decodes one. (#7649 by @houko)
