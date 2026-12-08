# Terminal backgrounds

Open **Settings → Terminal → Customize background** and choose Light or Dark.
Each appearance has its own image, strength, fit and readability setting. NetDog
uses the matching background when the app appearance changes, including when it
follows the system. Choose **Use solid background** to remove the selected image.

The picker accepts PNG, JPEG, WebP, GIF, BMP and TIFF images up to 32 MiB and
40 megapixels. NetDog identifies the format by the file contents and uses the
first frame of an animated GIF. It scales larger images to at most 1600 pixels
on the longest side and keeps a copy on the device. By default the terminal
scales the image to fill the viewport and crops around its center. Select
**Show entire image** to keep the whole picture visible. The settings preview
shows the chosen appearance even when the app is using a different one.

Readability protection is on by default. It reduces the picture's strength if
its brightest or darkest regions would make normal or gray text difficult to
read. Terminal programs keep their own cell colors and can set a solid
background. Fullscreen terminal apps using the alternate screen and OS high
contrast mode use a solid background. Desktop splits show their respective parts
of the same workspace image. Android, iOS and iPadOS use the same settings in
their native terminal view.
