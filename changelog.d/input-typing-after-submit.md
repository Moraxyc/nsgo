### Changed

- Breaking: `OnSubmit` of an input with a `Value` gets that value, as your app rewrote it, not the field's text. (#6943 by @oneo-me)
- Breaking: Text committed over a `Value` set while composing joins it, except on HarmonyOS. (#6943 by @oneo-me)

### Fixed

- Keep a sent message from coming back as the user types on right after Return on desktops, iOS and the web. (#6943 by @oneo-me)
