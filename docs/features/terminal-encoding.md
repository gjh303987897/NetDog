# Terminal character encoding

On desktop, right-click the terminal tab and open **Character encoding**. In a
split tab, focus the pane you want to change first. On Android, iOS and iPadOS,
open the session picker above the SSH terminal and choose **Character encoding**.
The menu shows the current encoding and marks the selected option.

New sessions use UTF-8 by default. You can select GB18030, GBK, Big5, Shift_JIS,
EUC-KR or Windows-1252 to match the shell or connected device. Both incoming
output and outgoing text, including pasted text, use the new encoding from
then on. Text already on screen or in scrollback keeps its previous rendering.
Characters that cannot be sent in the selected encoding are replaced with `?`.

SSH sessions keep their choice through automatic reconnects. Restored desktop
tabs also keep their choice, and newly split panes inherit the encoding of the
pane they split from. Each pane can then change independently.

The menu is available for SSH on desktop and mobile, and for desktop Telnet,
serial and local macOS or Linux terminals. Windows local terminals keep UTF-8
on the ConPTY channel. Mosh, Eternal Terminal, Proxmox consoles and file
previews keep their own encoding behavior. The setting changes the bytes NetDog
reads and writes on the PTY, so the shell or device should already be configured
to use the same encoding.
