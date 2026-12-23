<img src="web/icons/icon.svg" width="96" alt="">

# mado

[Website](https://iiinno.github.io/mado/en/) · [Releases](https://github.com/iiinno/mado/releases/latest) · [日本語](README.md)

[![Watch the mado introduction on the website](docs/img/en/poster.webp)](https://iiinno.github.io/mado/en/)

A read-only viewer for reading files on your PC from your phone over Tailscale. It loads only the parts you need without downloading the whole file first. Viewed images and other assets may remain in your browser cache.

The server runs as a single Go binary. On your phone, use the Android app or a browser.

mado was built for working with AI agents running on your PC while you're away, handling everything on your phone except typing prompts. You can review generated files, compare and pick options, answer AI questions, and inspect dev servers in progress.

## Supported formats

| Format | Details |
|---|---|
| Markdown | Tables, math, Mermaid diagrams, callouts, footnotes, and `[[note]]` wikilinks |
| HTML | Runs scripts and opens multi-page sites without starting a local server |
| Code, JSON | Syntax highlighting and line numbers; long lines wrap aligned to indentation; single-line JSON is formatted |
| Logs, large text | Loads incrementally as you read and automatically picks up appended lines |
| CSV, TSV | Renders up to the first 2,000 rows as a table; supports Shift_JIS and EUC-JP |
| PDF | Renders only the pages around your current position |
| Images | Swipe left or right to move through images in the same folder; pinch to zoom |
| Video, audio | Streams by playback position with no transcoding. Audio up to 30 minutes and under 16 MB shows a waveform you can tap to seek. For video, double-tap left/right to seek 10 seconds, press and hold for 2x speed |

Word, Excel, and ZIP files aren't rendered directly. Use **Save** in the menu to download them to your device and open them in another app.

### Markdown

- Paths written in text such as `web/app.js:300` become tappable links when the file exists. Relative paths are resolved from the document's folder upward.
- Wide tables scroll horizontally with the first column frozen. Tap the button in the top-right corner of a table to switch to a stacked card view.
- Code blocks longer than 28 lines are collapsed and can be expanded with **Show all**.
- Tap a Mermaid diagram to zoom it full screen.
- Tap a footnote number to read the footnote without losing your place.

### HTML

Open HTML files directly without starting a dev server on your PC or exposing ports over Tailscale.

- Folders containing `index.html` show an **Open page** card. Builds inside `dist`, `build`, and similar folders are detected too.
- Root-relative paths such as `/assets/app.js` resolve within the site folder. Links between pages and client-side routing work as expected.
- Editing HTML, CSS, scripts, or images reloads the view within a few seconds while keeping your scroll position.
- For built apps such as React or Vue, opening the source HTML displays the adjacent built output when available, or shows a notice if it hasn't been built yet.
- Features that require server-side code (such as Next.js dev mode or custom API endpoints) won't run statically. Start the dev server on your PC and open it using the next section.

### Running dev servers

When Vite, Next.js, or another dev server is running on your PC, a **Running server** entry appears on the Home screen and in that project's folder. Tap it to open the app immediately. No config edits, `--host` flags, or manual Tailscale serve setup are required.

- Saving code updates the view just like in a desktop browser.
- Calls from the page to another local API port such as `http://localhost:8123` work as-is.
- You can also enter `localhost:5173` in search, or copy `http://localhost:5173` from chat and tap the large bottom-right button on the Home screen.
- `http://localhost:5173` links inside Markdown documents open on tap.
- If the server stops, mado shows a notice and automatically reopens the page when you restart it on your PC.
- Buttons at the top switch between desktop width and full screen. Page errors show as a count; tap to inspect messages and line numbers.
- Login sessions and other state persist even after closing mado.

Only servers you started whose working directory is inside your shared roots are listed. Servers started directly under your home directory or `/tmp`, servers running inside Docker, and `https://` listeners can't be opened.

### Starting and stopping scripts

Folders with a `package.json` show a **Scripts** section. Tapping a script such as `dev` runs it on your PC and opens the page once it's ready. Non-UI commands such as `lint` show their output. To stop a running server, open the menu and tap **Stop server**.

Only commands defined under `scripts` in `package.json` can be run. Arbitrary commands can't be sent from your phone. On macOS and Windows, commands started by mado end when you update or stop mado.

### Keeping changes made on a page

Data an HTML page writes to `localStorage` is saved on your PC and restored next time you open it. Pages in the same folder share the same storage, and AI agents can read it to use in their work.

On a running dev server, changes sent by the page are saved directly by that server. Even if a page debounces saves slightly after input, it's safe to navigate back right away. mado keeps the page alive for about 2.5 seconds after you leave.

## Working with AI

Running `make install` (or the installer) detects AI tools on your PC and registers mado as an MCP server. New conversations can use mado automatically, and usage guidance is provided by mado itself with no extra setup.

- When an AI asks a question, options appear in a list with previews for option files. Compare them, pick one, add notes if needed, and send your reply so the AI can continue.
- When long-running work finishes or something is ready for review, the AI can notify you.
- Responses include links you can open directly on your phone.
- AI agents can read input you entered in HTML pages and act on it.

You can also ask directly, such as "Make 3 options and let me pick in mado" or "Notify me in mado when it's done."

Supported tools are Claude Code, Codex, Gemini CLI, Antigravity, Grok, Pi, Cursor, and ZCode. If you install another AI tool later, register it with the command below (mado backs up existing config files before editing; remove with `mado agents off`):

```bash
mado agents on
```

For other AI tools, register `mado mcp` as an MCP server command. See [docs/protocol.en.md](docs/protocol.en.md) for details.

In-progress agent output and permission prompts from your AI app aren't shown in mado. Check those in your AI app.

### Notifications

The Android app notifies you of AI questions and results. You can reply directly from a question notification; if sending fails, tapping the notification opens the question screen with your draft reply intact. Choose how notifications work under **AI notifications** in Settings (off by default).

- **Auto**: stays connected to your PC only while you're actively using AI (for 2 hours after the last AI interaction with mado, or while an unanswered question is open). Otherwise it checks roughly every 15 minutes, and less often when the device sits idle.
- **Always**: stays connected continuously. Notifications arrive immediately at the cost of higher battery usage.

## Installation

You need two things:

- A PC (`x86_64` or `arm64`) running Linux with systemd, macOS 13 or later, or Windows 10 or later. A Chromium-based browser adds HTML previews, and `ffmpeg` adds video thumbnails.
- An Android 11+ 64-bit ARM device, or any mobile browser if you don't install the app.

Install [Tailscale](https://tailscale.com/download) on both your PC and phone, sign in to the same account, and run on your PC:

Linux and macOS:

```bash
curl -fsSL https://iiinno.github.io/mado/install.sh | sh
```

Windows (PowerShell):

```powershell
irm https://iiinno.github.io/mado/install.ps1 | iex
```

If anything is missing, the installer explains what to fix and stops so you can rerun it. Once ready, it prints a QR code. Scan it on your phone and tap **Install app** to install the Android app. You can display the QR code again anytime with `mado setup`.

Files are installed under `~/.local/share/mado` on Linux and macOS, and under `%LOCALAPPDATA%\mado` on Windows. The server runs while you are logged in to your PC. `config.json` is generated on first run by inspecting your PC's folders. After editing it, run `mado setup`.

A few things differ by system:

- macOS asks for permission to open folders such as Documents, Desktop, and Downloads. Folders you deny can't be opened from your phone either. To change this later, open **Files and Folders** under **Privacy & Security** in System Settings. macOS may ask again after an update.
- The Windows executables aren't code-signed, so antivirus software may block them.
- To view files inside WSL, install Tailscale and mado inside WSL as well, using the Linux steps.

### Updating

Run the same install command again. Your configuration is preserved. The next time you open the app, **Update available** appears on the Home screen so you can update in place.

### Building from source

Requires Go and Make. These steps are for Linux and macOS. On Linux, run `make deploy` after making code changes.

```bash
git clone https://github.com/iiinno/mado && cd mado && make install
```

## Android app

Install the app from mado running on your PC. When serving the APK, your PC's mado embeds its own hostname into the package. An APK downloaded directly from GitHub won't know which PC to connect to. If your PC's hostname changes, reinstall from your PC's mado.

Android will ask you to allow installing from this source the first time you install and the first time you update.

The app connects to your PC in this order:

1. If your phone's Tailscale app is on, it uses that connection.
2. If it's off, it uses the Tailscale client built into the app. On first use, you sign in to Tailscale once in your browser, which adds a `mado-android` device to your tailnet.

You can also sign in to or sign out of built-in Tailscale from **PC connection** in Settings. If the device entry remains after signing out, remove it in the Tailscale admin console.

### Building the app yourself

```bash
make apk
```

This builds `dist/mado.apk`. Building requires JDK 21, the Android SDK, and the NDK. By default it uses `~/.local/opt/jdk-21` and `~/.local/opt/android-sdk`.

A signing key is generated at `data/android.jks` on the first `make apk` run, with its password in `data/android.properties`. Neither file is tracked in Git. Back both up, since losing the key prevents in-place updates and requires uninstalling the app first. Because the signing key differs from the release build, switching between self-built and release APKs also requires uninstalling first.

## Navigation and UI

Controls float near the bottom of the screen. The left arrow goes up one folder, the large bottom-right button returns to Home, and the center pill shows the current filename and opens search. To its right are a context-specific tool button and the menu.

| Open view | Button left of the menu |
|---|---|
| Markdown with 2+ headings | Contents |
| Code, tables, etc. | Find in file |
| Logs, large text | Jump to end |

On the Home screen, the large button becomes **Open copied path** and the menu button becomes the Settings gear.

HTML pages and running servers show a full-screen button in the top right; videos show it below the playback controls. Landscape videos rotate the screen automatically; press Back to return.

From top to bottom, the Home screen shows type filters, frequently used and pinned folders, items from AI, and **New files**. **New files** lists recently created documents, HTML pages, images, and videos with previews. Code edits are grouped into one row per project. Bulk writes of 25 or more files across 3+ folders at once are treated as copies or extractions and excluded.

While scrolling down, the bottom bar hides (leaving only the Contents button on Markdown documents) and reappears when you scroll slightly up. As you cross into a new heading, the Contents button expands for about 1.5 seconds to show the current heading.

### Peeking without opening

Long-press any file, folder, or mado link to preview it while holding. This works inside documents and search results, and links with line numbers jump straight to that line.

- Release to return to your previous screen without losing your scroll position.
- Swipe up to open it.
- Pull down slightly and release to pin the preview open so you can scroll inside it or use the action buttons below to copy, share, pin, or save. Tap outside to close.

### Search

Tap the center search pill. mado searches file and folder names and groups matches by project, putting your current project and recently edited projects first. Projects with many matches collapse the rest under a **4 more** button that expands on tap.

### Moving between files

At the bottom of a file, a card shows the next file in the same order as the list you opened it from.

- Pull further up past the end until **Release to open** appears, then release to open the next file.
- Pull down from the top to go to the previous file.
- Swipe left or right on the bottom bar to move to the next or previous file, even partway through a long document.
- No matter how many files you step through, one Back action returns to the original list.

### Draft replies and offline behavior

Draft replies to AI are saved on your phone until sent and survive switching screens or closing the app (up to the 20 most recent drafts).

While your PC is unreachable, mado displays the reason and reloads automatically once reconnected. The Home screen continues to show the last loaded view along with its timestamp.

After jumping via Contents or the scrollbar handle, a **Back to position** button appears for 6 seconds so you can jump back to where you were.

### Settings

Open Settings via the gear icon on the Home screen or in the top right of any menu.

- Choose **Light**, **Dark**, or **System** theme. On Android 12+, the splash screen and status bar match; on Android 11, only the mado UI changes.
- On Android 12+, the app uses dynamic colors from your wallpaper. Turn off **Use wallpaper colors** to use mado's default palette.
- Adjust text size, folder sort order, hidden files, code line wrapping, and table layout.
- In the Android app, PC connection, link handling, and app updates live here too.

Settings are stored per device.

## Opening files

- Tap a mado link in chat. Turning on **Open links in this app** on the Home screen opens links directly in the app instead of a browser (Android 12+).
- Copy a path from chat and tap the large bottom-right button on the Home screen. Formats like `mado/main.go:42` are recognized too.
- Pick mado from Android's Share menu (available with the Android app or when added to the Home screen).

### Link format

| Target | Path after `https://<PC-name>:8600` |
|---|---|
| Inside a project | `/mado/web/app.js` |
| With line number | `/mado/web/app.js:300` |
| Inside home | `/~/Documents/memo.md` |
| Outside home | `/f/tmp/build.log` |
| Running server | `/localhost:5173/cart` |

Project-name prefixes work for directories directly under `projects` in `config.json`. First-time setup looks for common folder names such as `~/Projects` or `~/dev`.

Generate links from your PC with `mado link <path>`, or `mado link -m <path>` for a Markdown `[filename](URL)` link ready to paste into chat. If a file can't be opened, mado prints the reason instead. You can also pass a running dev server URL like `mado link http://localhost:5173/cart`.

### Picking PC files from other apps

Installing the Android app adds **mado** to Android's system file picker. You can attach files from your PC directly to emails or chats without saving them to your phone first.

## Access and security

Configuration lives in `config.json`.

- When `devices` is empty, only your own Android/iOS devices and this PC are allowed; other PCs and servers on your tailnet are rejected. Listing device names restricts access to those devices only. Callers are verified directly via Tailscale.
- Nothing outside `roots` can be opened. Symlinks are checked against the same rules.
- Hidden directories directly under your home directory are shown only if listed in `hidden`. `~/Library` on macOS and `~/AppData` on Windows are treated the same way. The Windows temp folder is listed in `hidden` by default because AI agents work there.
- Common key and credential filenames (`.env`, `.ssh`, `*.pem`, etc.) are blocked. Because blocking is name-based, secrets stored in ordinary filenames aren't hidden. See `fence.go` for the full list.
- On Linux, systemd confines the server so it can write only to its `data` folder. macOS and Windows don't have this confinement.
- The server accepts local connections (`127.0.0.1:4600`) without device checks. On a shared multi-user PC, other logged-in users can view your files.
- mado has no features to edit or delete files. However, running `package.json` scripts or interacting with a running dev server has the same effects as doing so on your PC.
- Running dev servers are exposed through the ports listed in `servers`, up to that many simultaneously, with the same device restrictions as mado itself. Setting `servers` to empty disables this feature. Run `mado setup` after changing the count.

HTML pages run in an isolated sandbox and can't access the mado UI or unrelated files. They can read only within the same Git repository. Outside a repository, they can read within the top-level directory under `projects` or `hidden`, or otherwise just the site folder itself. `localStorage` data is stored under `data/kept` on your PC, and cookies are cleared when the page closes.

## Project layout

| File | Role |
|---|---|
| `config.go` | Initial configuration |
| `fence.go` | Allowed-path checks |
| `access.go` | Allowed-device checks |
| `index.go` | Filename search and Recent changes |
| `doc.go`, `markdown.go`, `highlight.go` | Content rendering |
| `link.go`, `setup.go` | Link formatting and setup flow |
| `sandbox.go` | HTML sandboxing and file serving |
| `site.go`, `web/shim.js` | Opening static sites without a server |
| `mcp.go`, `desk.go`, `agents.go` | MCP tools, Q&A exchange, and AI tool registration |
| `made.go`, `shot.go`, `thumb.go` | New files list and previews |
| `run.go` | `package.json` scripts |
| `pc_linux.go`, `pc_darwin.go`, `pc_windows.go`, etc. | System-specific parts: autostart, dev server detection, running scripts |
| `ci/` | Script that tests installing through uninstalling on macOS and Windows |
| `keep.go` | Saving data written by HTML pages |
| `servers.go`, `gate.go` | Detecting and proxying running dev servers |
| `apk.go` | Embedding the PC hostname when serving the APK |
| `android/` | Android app (`android/core/` is the built-in Tailscale module) |
| `web/` | Web UI (`web/hold.js` for long-press preview; `web/vendor/` for PDF.js, KaTeX, Mermaid) |

## Uninstalling

Run this on your PC to remove the AI registration, autostart, and Tailscale endpoints. Then delete the folder it prints to remove your settings and data. On your phone, uninstall the app as usual.

```bash
mado remove
```

## License

[MIT](LICENSE). Licenses for bundled components are listed in [THIRD_PARTY.md](THIRD_PARTY.md).

If you find a security vulnerability, please report it via a [private advisory](https://github.com/iiinno/mado/security/advisories/new) instead of a public issue.
