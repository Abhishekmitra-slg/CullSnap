---
layout: default
title: Privacy Policy
---

# Privacy Policy

**Last updated:** January 1, 2027

## Overview

CullSnap is a desktop photo and video culling application. Your privacy is important to us. This policy explains what data CullSnap accesses and how it is handled.

## Data CullSnap Accesses

### Local Files
CullSnap reads photos and videos from directories you explicitly open. Files are only accessed from folders you select — CullSnap never scans your system without your action.

### Google Drive (Optional)
When you connect Google Drive, CullSnap requests read-only access to your Drive files. CullSnap:
- Downloads photos from folders you select to a local cache for culling
- Stores your OAuth authentication token securely in your operating system's keychain (macOS Keychain, Windows Credential Manager, or Linux Secret Service)
- Never modifies, deletes, or uploads files to your Google Drive
- Never shares your Google Drive data with any third party

You can disconnect Google Drive at any time from Settings, which deletes the stored token and local cache.

### iCloud Photos (Optional, macOS)
When you use the iCloud Photos integration, CullSnap communicates with the Photos app on your Mac to export albums locally. CullSnap does not access iCloud servers directly.

## Data Storage

CullSnap keeps its data on your device. What it sends over the network is listed under [Network Access](#network-access). The folders are in a different place on each system:

| System | Data folder | Cache folder |
|---|---|---|
| macOS | `~/Library/Application Support/CullSnap/` | `~/Library/Caches/CullSnap/thumbs/` |
| Windows | `%AppData%\CullSnap\` | `%LocalAppData%\CullSnap\thumbs\` |
| Linux | `~/.config/CullSnap/` | `~/.cache/CullSnap/thumbs/` |

- **Thumbnails:** Cached in the cache folder
- **Cloud mirrors:** Cached in its `cloud` subfolder
- **Device imports:** Saved in `CullSnap Imports` in your Pictures folder, or in a folder you choose in Settings. Photos imported with earlier versions are moved there from the `imports` subfolder of the cache folder at the first start. CullSnap asks first if they have to be copied or if OneDrive would upload them. Until they are moved, deleting the cache folder deletes them, and tools that clean up caches can do so too. If your Pictures folder or the folder you choose is synced, for example by OneDrive or iCloud, that service uploads the imported photos, also the moved ones
- **Selections and ratings:** Stored in a local SQLite database in the data folder
- **OAuth tokens:** Stored in your OS keychain (never in plaintext)
- **AI provider keys:** Stored in your OS keychain, or, if you choose so on a computer without one, kept only in memory until CullSnap closes. Never written to a file or to the log
- **AI providers:** Their settings, the last four characters of each key, your agreement, your budgets and the counts of requests, tokens and cost are stored in the local database

CullSnap does not operate any servers and collects no telemetry, analytics or usage data of its own. On Windows, Microsoft's WebView2, which draws the window, sends Microsoft diagnostic data and crash reports; some is sent whatever your settings, and the rest follows Settings > Privacy & security > Diagnostics & feedback. The library for AI scoring (ONNX Runtime) has Microsoft diagnostic events on Windows. CullSnap switches them off, but Windows can switch them on again while CullSnap runs.

## Database Backups

When a new version of CullSnap changes its database, it first saves a copy of the old one, named `cullsnap.db.backup-v…`, in the data folder listed above. The three newest copies are kept. If the database is damaged, the copy is named `cullsnap.db.backup-damaged-v…` and stays until you delete it.

A copy holds everything the database held at that time: selections, ratings, folder and file names, settings, AI scores and face data. Clearing AI data in CullSnap does not remove it from these copies. You can delete them at any time.

## AI Providers with Your Own Key (Optional)

You can add an AI provider with your own API key, such as OpenAI, Google Gemini, OpenRouter or a server whose address you enter. No provider is set up when you install CullSnap. Photos are sent to a provider only after you have added it, agreed to sending, chosen it and confirmed a run.

For a run that you confirm, CullSnap sends to the provider:

- A small copy of each photo in the run, at most 1024 pixels wide or high, without its metadata
- The number of faces and the sharpness that CullSnap measured
- Earlier AI scores, when it compares photos of a person
- CullSnap's instructions, and yours if you wrote any
- Your API key with each request, so that the provider knows your account

CullSnap does not send the original file, file or folder names, date, place, camera data or people's names. People in the photos can be recognised in the copy.

Setting up a provider also contacts it: listing its models sends your key, and testing the connection sends your key and a drawing that CullSnap makes, never a photo.

The provider's own terms decide how long it keeps what you send and what it uses it for. With a free Google Gemini key, Google uses what you send to improve its products. OpenRouter passes the photos on to the company that runs the model; CullSnap asks it to use only companies that don't collect the data. If these are a client's photos, check that you may share them.

For requests to a provider, CullSnap takes the system proxy from the environment variables `HTTPS_PROXY` and `NO_PROXY` only; it does not read the proxy settings of your operating system. Unencrypted connections, which CullSnap allows only to your own computer or network, do not use a proxy.

You can withdraw your agreement or remove a provider at any time in Settings under AI. Removing a provider deletes its key. The counts of what was used stay on your device. What a provider already received is subject to its terms.

## Network Access

CullSnap makes network requests only for:
1. **Google Drive and Google sign-in** — When you explicitly use the Cloud Albums feature
2. **GitHub** — To check for and download application updates (configurable in Settings), and to show the contributors' pictures in the About window
3. **Downloads of programs and AI models from GitHub and Hugging Face** — FFmpeg for video support, the AI scoring runtime and models, and the photo description engine and its model when you set them up
4. **AI providers** — Only those that you add with your own key, as described above

No other network connections are made.

## Third-Party Services

CullSnap uses the Google Drive API under Google's Terms of Service. When you authenticate with Google, you are subject to [Google's Privacy Policy](https://policies.google.com/privacy).

## Data Deletion

- Disconnect cloud sources in Settings to delete cached tokens and mirrored files
- Remove AI providers in Settings under AI to delete their keys from the keychain. Deleting the data folders does not delete keychain entries
- Clear cloud mirrors in Settings, one album at a time or all at once
- Photos imported from a device are your originals, so CullSnap never deletes them; open their folder from Settings to remove them yourself. Settings also shows the folder of earlier imports while it holds photos
- Uninstall CullSnap and delete its data and cache folders (see Data Storage) and `~/.cullsnap/` to remove all other local data. Your imports folder is not affected. Photos imported with earlier versions are in the cache folder until they are moved, so check Settings before deleting it

## Contact

For privacy questions, open an issue at [github.com/Abhishekmitra-slg/CullSnap](https://github.com/Abhishekmitra-slg/CullSnap/issues) or email the developer contact listed in the repository.
