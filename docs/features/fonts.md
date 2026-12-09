# Interface and terminal fonts

In **Settings**, choose **Interface font** for menus, tabs and other app
controls. The adjacent **Terminal font** setting applies to shell sessions and
the terminal file manager. Both selectors start at **System default** and let
you independently choose Inter, JetBrains Mono NL, Sarasa Fixed SC,
Noto Sans SC, Geist Sans or Geist Mono. Changes apply immediately and are saved
on the current device. On a desktop, changing the terminal family keeps each
session's zoom level. The terminal grid keeps fixed columns with proportional
fonts such as Inter, Noto Sans SC and Geist Sans.

NetDog bundles files from [Inter 4.1][inter], [JetBrains Mono NL 2.304][jetbrains],
[Sarasa Fixed SC 1.0.44][sarasa], [Noto Sans SC 2.004][noto] and
[Geist 1.9.2][geist]. The Sarasa and Noto files include the upstream regular
and bold faces and are decompressed when selected. The system supplies fallback
glyphs for characters that the chosen font does not cover.

The bundled fonts use the SIL Open Font License 1.1. Their notices accompany the
files under `internal/fonts/assets/` and are available from **Bundled font licenses**
in Settings.

[inter]: https://github.com/rsms/inter/releases/tag/v4.1
[jetbrains]: https://github.com/JetBrains/JetBrainsMono/releases/tag/v2.304
[sarasa]: https://github.com/be5invis/Sarasa-Gothic/releases/tag/v1.0.44
[noto]: https://github.com/notofonts/noto-cjk/tree/Sans2.004/Sans/SubsetOTF/SC
[geist]: https://github.com/vercel/geist-font/releases/tag/v1.9.2
