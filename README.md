# Download Progress Tracker

A Claude Code mod that shows a live pixel progress bar above the prompt whenever the session downloads something.

![A download running from start to finish](docs/demo.gif)

You get the file name, percent, size, speed and time left. Each pixel stays in place and drifts through a loop of colors. The bar turns mint when the download is done and red if it fails, then the popup folds away by itself.

Want the same bar for your own downloads, from any app? Get the [Windows app](https://github.com/MaasAhsan/Download-Progress-Tracker/releases/tag/windows-v1.1.0). Its source is in [`windows/`](windows/).

## Install

At the prompt of a terminal session:

```
/plugin install download-tracker --marketplace MaasAhsan/Download-Progress-Tracker
```

From a shell:

```bash
claude plugin install download-tracker --marketplace MaasAhsan/Download-Progress-Tracker
```

In the desktop app, click **+** next to the prompt box, then **Plugins** and **Add marketplace**. Enter `MaasAhsan/Download-Progress-Tracker`, then choose **Add plugin**.

## Showcase

**One download**

![One download at 46 percent](docs/active.png)

**Several at once**, each with its own figures and one shared footer

![Three downloads, one of them finished](docs/several.png)

**Finished and failed**

![A finished download](docs/done.png)

![A failed download](docs/failed.png)

**The downloads pane**, opened with `/downloads` or the Details button, with a speed graph and the session's history

![The downloads pane](docs/pane.png)

These images are rendered in a browser from the mod's own output, with sample file names and figures. Fonts, buttons and the frame around the popup depend on the app you use.

## What it follows

- **Files:** `curl`, `wget`, `Invoke-WebRequest`, `aria2c`, `yt-dlp`
- **Repositories, models and images:** `git clone`, `hf download`, `ollama pull`, `docker pull`
- **Packages:** npm, pip, apt, brew and similar

Commands are followed in the foreground and the background. A script it doesn't know is picked up when its output prints a percent along with a byte rate.

npm and pip print no progress when they aren't on a terminal, so they show as running without a percent.

## Controls

| Control | What it does |
| --- | --- |
| `/downloads` or **Details** | Opens the downloads pane |
| **Hide** | Closes the popup until the next batch of downloads |
| **Clear** | Empties the finished list in the pane |

## Network use

The mod never changes a command. For a file saved by `curl`, `wget` or PowerShell, it asks the same URL for the total size once the download has begun. That is one `HEAD` request, then a one-byte range request if the first answer names no size.

## Development

```bash
claude --plugin-dir .
```

```bash
claude plugin test .
```

| Path | What's there |
| --- | --- |
| `hooks/register.tsx` | Tracking, layout and the popup's timing |
| `hooks/parse.ts` | Reads commands and their progress output |
| `hooks/pixels.ts` | Draws the pixel bar |
| `hooks/bar.tsx` | The terminal's version of the bar |

## License

[MIT](LICENSE)
