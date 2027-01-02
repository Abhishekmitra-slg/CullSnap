<p align="center">
  <img src="build/appicon.png" width="128" alt="CullSnap icon" />
</p>

<h1 align="center">CullSnap</h1>

<p align="center">
  <strong>A fast, native photo and video culling tool for photographers.</strong>
</p>

<p align="center">
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.26-00ADD8?style=flat-square&logo=go" alt="Go Version" /></a>
  <a href="wails.json"><img src="https://img.shields.io/badge/Wails-v2.17-E34F26?style=flat-square" alt="Wails Version" /></a>
  <a href="https://github.com/Abhishekmitra-slg/CullSnap/releases/latest"><img src="https://img.shields.io/github/v/release/Abhishekmitra-slg/CullSnap?style=flat-square&color=blue" alt="Latest Release" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-AGPL--3.0-blue?style=flat-square" alt="License" /></a>
</p>

<p align="center">
  <a href="#-installation">Install</a> &middot;
  <a href="#-features">Features</a> &middot;
  <a href="#-usage-guide">Usage</a> &middot;
  <a href="#-architecture">Architecture</a> &middot;
  <a href="#-contributing">Contributing</a> &middot;
  <a href="#-license">License</a> &middot;
  <a href="https://github.com/Abhishekmitra-slg/CullSnap/releases/latest">Download</a>
</p>

---

CullSnap takes a shoot from the memory card to a folder of keepers: look closely, pick and reject with one key, compare similar shots side by side and export. The window is neutral grey in a dark and a light theme, so the only colours are your photos and your marks. Any AI result is advice: it never picks, rejects or moves a photo. The [privacy page](PRIVACY.md) says what is stored and what is sent.

<p align="center">
  <img src="frontend/screenshots/photos-dark.png" width="100%" alt="CullSnap with the photo grid beside one large photo, dark theme" />
</p>

<p align="center">
  <img src="frontend/screenshots/compare-similar-light.png" width="100%" alt="Similar shots side by side with the suggested one marked, light theme" />
</p>

<sub>The pictures are drawn by the app's interface tests, with made-up photos.</sub>

## ✨ Features

-   **One key per decision**: pick, reject and rate without the mouse, undo and redo, a command box (`Ctrl/⌘+K`) that finds every command, and a guide in the app (`F1`).
-   **Filter and sort**: by stars, picked, unreviewed, type or exported, and in order of capture time, name, stars or AI score.
-   **Compare**: two to six photos side by side with one zoom for all of them.
-   **Similar shots**: bursts are grouped, and CullSnap suggests the one to keep with its reason. Nothing moves until you confirm.
-   **Rejects**: rejected photos are dimmed, and move to a `CullSnap Rejects` folder only after you confirm. Nothing is deleted.
-   **AI analysis on your computer**: finds faces, groups them by person, measures sharpness and says when eyes may be closed. An optional description model (Gemma 4) also judges aesthetics and composition. The inspector shows each score with its reasons.
-   **People**: after an analysis, see each person's photos, name, merge or hide people, and check faces at 100%.
-   **Star ratings** are also saved in `.xmp` files beside the photos, which Lightroom reads for RAW photos (it ignores them for JPEG and HEIC). Stars changed in another program are picked up, and CullSnap asks when both sides changed. Only the rating inside an `.xmp` file changes, never a photo. Settings turns this off.
-   **Export** the photos you chose, with their `.xmp` files and Live Photo video. Exported photos get a mark of their own.
-   **RAW and HEIC**: CR2, CR3, ARW, NEF, DNG, RAF, RW2, ORF, NRW, PEF and SRW, and iPhone HEIC photos. A RAW and its JPEG can be shown as one photo.
-   **Video**: MP4, MOV, WEBM, MKV and AVI, with lossless trimming on export.
-   **Import**: from a phone, camera or memory card over USB, or from Google Drive and iCloud Photos. Imported photos are saved to **CullSnap Imports** in your Pictures folder, or a folder you choose. CullSnap never deletes them. If that folder is synced, for example by OneDrive or iCloud, they are uploaded there.

CullSnap runs on macOS 12 or later, Windows and Linux.

### Under the hood

-   The grid only draws what is on screen, and thumbnails are cached on disk, made by parallel workers.
-   RAW previews are read by CullSnap's own Go parsers. HEIC uses `sips` on macOS, and elsewhere CullSnap's own reader with FFmpeg.
-   FFmpeg is downloaded on first use (native `arm64` on Apple Silicon) and checked against a pinned hash.
-   The pictures reach the window from a server that only the app can use.
-   Cloud sign-in uses OAuth 2.0 with PKCE, and tokens are kept in the system keychain.
-   Settings shows CPU, memory, disk and network use under Diagnostics.

## 🏗️ Architecture

CullSnap natively binds a high-performance **Go** backend to a modern **React/Vite** frontend using the **Wails Framework**.

<p align="center">
  <img src="docs/assets/architecture.svg" alt="CullSnap Architecture Diagram" width="100%" />
</p>

## 🛠️ Installation

### Direct Download

Pre-built binaries for all platforms are available on the [Releases](https://github.com/Abhishekmitra-slg/CullSnap/releases/latest) page:

| Platform | File | Notes |
|----------|------|-------|
| **macOS** (Intel & Apple Silicon) | `CullSnap-macos-universal.zip` | Universal binary, works on all Macs |
| **Windows** (64-bit) | `CullSnap-windows-amd64.exe` | Standalone executable. AI scoring also needs the [Visual C++ Redistributable](https://aka.ms/vs/17/release/vc_redist.x64.exe) |
| **Linux** (64-bit) | `CullSnap-linux-amd64` | Requires GTK3 + WebKit2GTK |

### 🍎 macOS via Homebrew (Recommended)
The easiest way to install on macOS and bypass Gatekeeper warnings:

```bash
brew tap abhishekmitra-slg/tap
brew install --cask cullsnap
```

---

### 🍎 Manual macOS Installation (Troubleshooting)
If you download the `.zip` manually instead of using Homebrew, macOS will flag it with *"Apple could not verify CullSnap is free of malware."*

To run the manually downloaded app:
1. Open your Terminal.
2. Run:
```bash
xattr -cr /Applications/CullSnap.app
```

### Building from Source
Ensure you have [Go 1.26+](https://go.dev/) and Node.js 22.22.2 or newer installed. Then install the Wails CLI:
```bash
# Run inside the cloned repository: this installs the version go.mod requires.
go install "github.com/wailsapp/wails/v2/cmd/wails@$(go list -m -f '{{.Version}}' github.com/wailsapp/wails/v2)"
```

To build a Native Application Bundle (`.app` for Mac):
```bash
make build
# Output lands in ./build/bin/CullSnap.app
```

To run in Developer Watch-Mode:
```bash
make dev
```

## 🤖 AI Analysis Setup

The analysis with the models below runs on your computer.

### Included Models

| Model | Purpose | Size | Source |
|-------|---------|------|--------|
| **YuNet** | Face detection with 5-point landmarks | ~230 KB | [OpenCV Zoo](https://github.com/opencv/opencv_zoo/tree/main/models/face_detection_yunet) (MIT) |
| **AuraFace v1** | Face identity embeddings (512D) for grouping photos by person | ~260 MB | [fal](https://huggingface.co/fal/AuraFace-v1) (Apache 2.0) |
| **MediaPipe Face Mesh v2 + Blendshapes** | Says when eyes may be closed. Never changes a score. Misses on real photos are not measured. Part of the app, not downloaded | ~4 MB | [Google](https://ai.google.dev/edge/mediapipe/solutions/vision/face_landmarker) (Apache 2.0) |

YuNet and AuraFace are downloaded when you click **Download models** in Settings → AI → AI analysis. The eye models come with CullSnap.

### Quick Start

1. Open **Settings** → **AI** → **AI analysis**, and switch on **Turn on AI analysis**
2. Click **Download models** (~270 MB download)
3. Open a photo folder, click **Analyze with AI** in the sidebar
4. Follow it in the status line or in Activity, and keep culling meanwhile
5. Open the inspector (`Ctrl/⌘+I`) to read the scores and their reasons, and **People** to browse by person

### Score Weights

Tune how different factors contribute to the overall score:

| Weight | Default | Best For |
|--------|---------|----------|
| Aesthetic | 30% | Landscapes, architecture, food |
| Composition | 30% | Framing and layout |
| Sharpness | 20% | Technical quality, detail |
| Face Quality | 20% | Portraits and group photos |

The overall score is a weighted average of only what was measured for each photo: sharpness is always measured, and face quality counts only when a face was found. Aesthetic and composition come from the optional photo description model (Gemma 4, set up in Settings) and count only for photos it has described, so described and undescribed photos in one folder are not fully comparable. The search for similar shots only uses these two when every scored photo in a group was described.

Adjust in **Settings** → **AI** → **AI analysis** → **Score weights**. Changing the weights updates existing scores at once, without analyzing again.

## 🎮 Usage Guide

1.  **Add photos**: **Open Folder**, or **Add photos** in the sidebar for a folder, a phone, camera or card, or Google Drive and iCloud Photos. Imported photos are saved to **CullSnap Imports** in your Pictures folder, or a folder you choose in Settings. For Android on macOS, install `gphoto2` (`brew install gphoto2`) or switch the phone to PTP. On Linux, install `libimobiledevice-utils usbmuxd gphoto2`.
2.  **Look**: `G` shows the grid and `E` one large photo beside it. `Z` zooms to 100%. Panes can be resized by dragging the lines between them, and `H` hides the side panels.
3.  **Mark**: `P` or `S` picks, `X` rejects, `1` to `5` give stars. Hold `Shift` to mark and move on. `Ctrl/⌘+Z` takes a step back.
4.  **Compare**: `C` puts the selected photos side by side.
5.  **Similar shots**: click **Similar shots** in the sidebar to group bursts. A RAW file and the JPEG with the same name count as one photo, and `.xmp` edit files and the video of an iPhone Live Photo move with their photo. The photo the search would keep is marked **Suggested** with its reason. Your own picks and stars count first. After you confirm, the others move into a `duplicates` folder, and **Undo Last Move** puts them back.
6.  **Trim videos**: set start and end below a video. Only that part is exported, without re-encoding.
7.  **Export**: click **Export (N)** and choose the photos, the place and the files that come along. The files of one shot arrive together or not at all, and nothing is overwritten.

Every feature is explained in the app: press `F1`.

### Keys

<!-- keys:start -->
| Keys | What they do |
|---|---|
| `P` `S` | Pick, or take the pick away |
| `X` | Reject |
| `U` | Take pick and reject away |
| `1` `2` `3` `4` `5` | 1 to 5 stars (the same again clears them) |
| `0` | Clear stars |
| `Shift+P` `Shift+S` `Shift+X` `Shift+1` `Shift+2` `Shift+3` `Shift+4` `Shift+5` | Mark and move on |
| `←` `→` `↑` `↓` | Move |
| `Shift+←` `Shift+→` `Shift+↑` `Shift+↓` | Select on the way |
| `Ctrl/⌘+A` `Ctrl/⌘+D` | Select all, or only the current photo |
| `G` `E` | Grid, or one large photo |
| `C` | Compare side by side (there Enter picks one and rejects the others that have no mark yet) |
| `K` `N` `Shift+N` | Similar shots: keep or not, next group, previous group |
| `Enter` `Esc` | Look at the photo large, and back |
| `Ctrl/⌘+=` `Ctrl/⌘+-` | Larger or smaller photos in the grid |
| `Z` | Zoom to 100% or fit |
| `F` | Zoom to the next face |
| `Shift+←` `Shift+→` `Shift+↑` `Shift+↓` | Move around a zoomed photo |
| `Ctrl/⌘+Z` `Ctrl/⌘+Shift+Z` `Ctrl/⌘+Y` | Undo, redo |
| `I` `A` `Ctrl/⌘+I` | Inspector |
| `H` | Both side panels |
| `Ctrl/⌘+B` | Sidebar |
| `Ctrl/⌘+O` | Open a folder |
| `Ctrl/⌘+K` | Command box |
| `?` | This list of keys |
| `F1` `Ctrl/⌘+/` | The guide, at the page for what is on the screen |
| `Ctrl/⌘+,` | Settings |
<!-- keys:end -->

## 🛟 Restoring a Database Backup

Before an update changes the database, CullSnap saves a copy next to it. This needs as much free disk space as the database itself. If there is not enough, CullSnap changes nothing and does not start until you free some. The [privacy page](PRIVACY.md#data-storage) lists the data folder for each system. To go back to a copy:

1.  Quit CullSnap.
2.  Move `cullsnap.db`, `cullsnap.db-wal` and `cullsnap.db-shm` (the last two may not exist) to another folder.
3.  Rename the backup, for example `cullsnap.db.backup-v0-20270115T093000Z`, to `cullsnap.db`. The date and time in its name are in UTC.

Ratings, selections and names changed after that time are not in the copy. If photos were moved since then, the copy still lists their old location. Your photo files are not affected.

## 📷 Supported Formats

| Category | Formats |
|----------|---------|
| **Images** | JPG, JPEG, PNG, HEIC, HEIF |
| **RAW** | CR2 (Canon DSLR), CR3 (Canon mirrorless), ARW (Sony), NEF (Nikon), DNG (Adobe/Leica/Ricoh), RAF (Fujifilm), RW2 (Panasonic), ORF (Olympus/OM System), NRW (Nikon compact), PEF (Pentax), SRW (Samsung) |
| **Video** | MP4, MOV, WEBM, MKV, AVI (requires FFmpeg) |

RAW files are displayed with format badges in both the grid and viewer. When RAW+JPEG pairs are detected (same filename, same directory), CullSnap automatically links them as companions.

> **Note:** All 11 RAW formats are handled natively in Pure Go with zero external dependencies. HEIC/HEIF decoding uses `sips` on macOS, and elsewhere CullSnap's own reader with FFmpeg.

## 📁 Project Structure

```
CullSnap/
├── main.go           # Puts the app together
├── internal/         # Go backend: scanning, RAW and HEIC, moves and export, AI, storage
└── frontend/src/     # React window: grid, large view, compare, settings, guide
```

[The map of the code](.agents/context/code-map.md) describes every package. [AGENTS.md](AGENTS.md) holds the house rules for people and AI agents who change CullSnap.

## 🔒 Security

### Windows Device Import Security

CullSnap's Windows device import uses a 5-layer defense model to ensure zero attack surface when executing PowerShell scripts for MTP device access:

<p align="center">
  <img src="docs/assets/windows-security-architecture.svg" alt="Windows Device Import 5-Layer Security Architecture" width="100%" />
</p>

The PowerShell scripts are compiled into the signed binary as Go constants. External data (device serials, file paths) is passed via stdin JSON — never interpolated into scripts. This provides the same security guarantee as parameterized SQL queries: data is always data, never code.

Found a vulnerability? Please report it privately — see [SECURITY.md](SECURITY.md) for the responsible disclosure policy. **Do not open public issues for security bugs.**

### Device Compatibility

| Device | macOS | Windows | Linux |
|--------|-------|---------|-------|
| iPhone/iPad | Native (Image Capture) | Native (MTP) | gphoto2 / GVFS |
| Android | gphoto2 or PTP mode | Native (MTP) | GVFS / gphoto2 |
| Digital Camera | Native (Image Capture) | Native (PTP) | gphoto2 / GVFS |
| SD Card / USB Drive | Native | Native | Native |

**Optional dependencies:**
- **macOS**: `brew install gphoto2` — enables Android MTP import
- **Linux**: `sudo apt install libimobiledevice-utils usbmuxd gphoto2` (Debian/Ubuntu) — see in-app setup guide for other distros

## 🤝 Contributing

Contributions are welcome! Please see [CONTRIBUTING.md](CONTRIBUTING.md) for details.

All contributors must sign a [Contributor License Agreement (CLA)](COMMERCIAL-LICENSE.md#contributor-license-agreement-cla) before their first PR can be merged.

## 📄 License

CullSnap is dual-licensed:

- **Open Source**: [GNU Affero General Public License v3.0 (AGPLv3)](LICENSE) — free to use, modify, and distribute under AGPLv3 terms. All derivative works must also be released under AGPLv3.
- **Commercial**: A commercial license is available for organizations that cannot comply with AGPLv3. See [COMMERCIAL-LICENSE.md](COMMERCIAL-LICENSE.md) for details.

## ⚖️ Code of Conduct

This project follows the [Contributor Covenant v2.1](CODE_OF_CONDUCT.md). Please read it before participating.
