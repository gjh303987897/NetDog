# MyGo desktop terminal

These Go sources come from `github.com/egoist/mygo` v0.10.0, `plugins/terminal`.
The MIT license is included here. The separate module path lets NetDog use these
sources alongside the pinned upstream MyGo UI and CLI. The upstream native
library manifest is unchanged.

NetDog adds `OutputRows`, `OutputVersion` and `ViewRows` so it can identify and
paint individual output rows without changing the terminal's input or buffer.
The changes are in `output_rows.go`, `view.go`, `paint.go`, `terminal.go` and
`mirror.go`. When updating MyGo, refresh this source copy against the pinned
version and check whether upstream offers an equivalent row drawing API.

`Options.WrapIO` lets NetDog convert PTY bytes while the original connection
still handles resize and close. It applies only to live I/O, so `Feed` and
the terminal buffer continue to use UTF-8.
