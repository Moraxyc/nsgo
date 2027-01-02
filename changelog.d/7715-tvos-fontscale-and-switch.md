### Fixed

- Scale tvOS text against its 29 pt default body size instead of iOS's 17 pt. (#7715, #7890 by @oneo-me)
- Exclude tvOS from `core.SystemSwitchAvailable` and skip `UISwitch` on Apple TV to prevent crashes. (#7715, #7890 by @oneo-me)
