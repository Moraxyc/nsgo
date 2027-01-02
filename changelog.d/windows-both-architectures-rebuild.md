### Fixed

- Build `windows_x64` and `windows_arm64` together again without deleting `.nsgo` first. (#7670 by @oneo-me)
- Keep a plugin's Go files for parallel targets apart, so none builds with another's imports. (#7670 by @oneo-me)
