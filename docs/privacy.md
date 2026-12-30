---
layout: default
title: Privacy Policy
---

# Privacy Policy

**Last updated:** December 30, 2026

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

All data stays on your device. The folders are in a different place on each system:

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

CullSnap does not operate any servers. No telemetry, analytics, or usage data is collected or transmitted.

## Database Backups

When a new version of CullSnap changes its database, it first saves a copy of the old one, named `cullsnap.db.backup-v…`, in the data folder listed above. The three newest copies are kept. If the database is damaged, the copy is named `cullsnap.db.backup-damaged-v…` and stays until you delete it.

A copy holds everything the database held at that time: selections, ratings, folder and file names, settings, AI scores and face data. Clearing AI data in CullSnap does not remove it from these copies. You can delete them at any time.

## Network Access

CullSnap makes network requests only for:
1. **Google Drive API** — When you explicitly use the Cloud Albums feature
2. **GitHub Releases API** — To check for application updates (configurable in Settings)
3. **FFmpeg download** — One-time download of FFmpeg binary for video support

No other network connections are made.

## Third-Party Services

CullSnap uses the Google Drive API under Google's Terms of Service. When you authenticate with Google, you are subject to [Google's Privacy Policy](https://policies.google.com/privacy).

## Data Deletion

- Disconnect cloud sources in Settings to delete cached tokens and mirrored files
- Clear cloud mirrors in Settings, one album at a time or all at once
- Photos imported from a device are your originals, so CullSnap never deletes them; open their folder from Settings to remove them yourself. Settings also shows the folder of earlier imports while it holds photos
- Uninstall CullSnap and delete its data and cache folders (see Data Storage) and `~/.cullsnap/` to remove all other local data. Your imports folder is not affected. Photos imported with earlier versions are in the cache folder until they are moved, so check Settings before deleting it

## Contact

For privacy questions, open an issue at [github.com/Abhishekmitra-slg/CullSnap](https://github.com/Abhishekmitra-slg/CullSnap/issues) or email the developer contact listed in the repository.
