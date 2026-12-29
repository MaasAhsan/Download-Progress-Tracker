# Download Tracker for Windows

A small popup with a live pixel bar for the files you download. It sits above the taskbar while a download runs and folds away when it's done.

![The popup with two downloads](assets/popup.png)

This image is drawn by the app's own code, with sample file names and figures.

## Install

Get `DownloadTracker-Setup-1.1.0.exe` from the [releases page](https://github.com/MaasAhsan/Download-Progress-Tracker/releases). If it isn't there yet, [build it](#build). Open it and follow the steps. It installs for your account only, with no administrator rights. The installer isn't signed, so Windows may show "Windows protected your PC". Choose **More info**, then **Run anyway**.

To remove it, open Windows **Settings**, then **Apps**. Your downloads are left alone.

It waits in the tray, next to the clock. Click its icon to:

- open your Downloads folder
- turn finding downloads in every folder on or off
- watch another folder too
- show downloads you hid
- start it with Windows
- quit

## What it shows

The name, size so far, speed and time. There is no percent, because a half-finished file doesn't say how big it will get.

It works with any app, not one in particular:

- **Downloads and folders you add:** every new file shows up, whichever app saves it.
- **Everywhere else on your computer's own drives:** unfinished browser downloads show live progress. Other files show as done if they're new and Windows has marked them as coming from the internet.

It can't see game launchers such as Steam, updates, or files an app keeps in its own data folders. USB drives are left alone so you can still eject them; add a folder on one if you want it watched. To limit the app to Downloads and the folders you add, untick **Find downloads in every folder** in the tray menu.

A file that only appears once it's complete shows as done, with no progress before that.

## What it reads

File names, sizes and times, and whether Windows has marked a file as coming from the internet. It never opens a file's contents, reads your browser history or uses the network. Settings are kept in `%APPDATA%\DownloadTracker`.

## Build

With Go and NSIS installed, run `./build.sh`. Test with `go test .`

The Inter font is included under its own license, `assets/Inter-LICENSE.txt`.

The code is under the repository's [MIT license](../LICENSE).
