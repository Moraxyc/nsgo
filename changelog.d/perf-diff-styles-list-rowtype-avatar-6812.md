### Added

- Add `RowType` to `base.List` and `ui.List` for typed cell pooling in recycled lists. (#6812)
- Add reactive `NameFunc`, `ImageFunc`, and `StatusFunc` bindings to `ui.Avatar` and `ui.AvatarGroupMember`. (#6812)

### Changed

- Deduplicate `diff.StylesFunc` updates with structural equality so unchanged reruns skip span rebuilds. (#6812)
