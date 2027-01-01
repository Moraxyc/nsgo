### Fixed

- Ask `OnClosing` when `desktop.CloseWindow` closes a window the app opened on Windows. (#7061 by @oneo-me)
- Close a panel on macOS when its content calls `desktop.CloseWindow`. (#7067 by @oneo-me)
- Show a window on Linux whose `OnClosing` refuses a close asked for before it first shows. (#7067 by @oneo-me)
