### Fixed

- Place the day period where the language writes it in 12-hour times, as ICU does, so Chinese reads 下午4:25 (#4634 by @Moraxyc).
- Write a `base.TimeField`'s day period with the language's own names and position (`下午04:25`), and accept their first letters as well as `a` and `p` (#4634 by @Moraxyc).
