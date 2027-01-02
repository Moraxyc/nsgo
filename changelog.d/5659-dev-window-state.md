### Fixed

- Keep the main window's position on Linux X11 and its full screen on macOS across `nsgo dev` restarts. (#5659 by @oneo-me)
- Keep the frame of a main window opened by `nsgo.SetMainView` across `nsgo dev` restarts on Linux and Windows. (#5659 by @oneo-me)
- Open windows restored at a `Frame` on a monitor that went away on screen on Linux X11. (#5659 by @oneo-me)
- Keep the size of decorated windows opened at a position under GNOME on X11. (#5659 by @oneo-me)
