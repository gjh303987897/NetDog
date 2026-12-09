# Application and terminal backgrounds

Open **Settings → Terminal → Customize background**. Set **Background scope**
to **Terminal only** (the default) or **Entire app**, then choose the appearance
you want to edit. Each appearance has its own image, fit and strength settings.
In **Entire app** mode, the application and terminal image strengths can be
adjusted independently. NetDog uses the matching background when the app
appearance changes, including when it follows the system. Choose **Use solid
background** to remove the selected image.

The picker accepts PNG, JPEG, WebP, GIF, BMP and TIFF images up to 32 MiB and
40 megapixels. NetDog identifies the format by the file contents and uses the
first frame of an animated GIF. It scales larger images to at most 1600 pixels
on the longest side and keeps a copy on the device. By default the terminal
scales the image to fill the terminal or window and crops around its center. Select
**Show entire image** to keep the whole picture visible. The settings preview
shows the chosen appearance even when the app is using a different one.

In **Entire app** mode, the image stays in place as the user navigates. The
service and management lists show it between cards and settings show it around
the forms. Dense surfaces such as database tables use solid fills. Terminal
panes show their corresponding part of the window image. In **Terminal only**
mode, desktop splits share the image within the terminal workspace. These
settings are available on desktop, Android, iOS and iPadOS.

The app canvas limits image strength to keep text readable. Terminal readability
protection is on by default and can be adjusted separately. Terminal programs
keep their own cell colors and can set a solid background. Programs using the
alternate screen and OS high contrast mode use solid backgrounds. On macOS,
desktop Liquid Glass uses MyGo's in-app material while the window shows a
wallpaper so the navigation can sample the image.
