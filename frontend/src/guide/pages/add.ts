import type { Page } from '../page.ts';

export const add: readonly Page[] = [
    {
        id: 'folders',
        group: 'Add photos',
        title: 'Open a folder',
        summary: 'Work on photos where they are, on the computer, a card or a drive.',
        words: 'directory disk external drive memory card recent drop drag',
        text: `
1. Press [key:shoot.open], **Open Folder** on the first screen, or **Add photos** in the sidebar.
2. Choose the folder. CullSnap also reads the folders inside it.

You can also drop a folder on the window. Nothing is copied: the photos stay where they are.

## Recent folders
Folders you opened are listed under **Sources**, and with no folder open as **Recent shoots**. If one can't be found, its drive may not be plugged in. Plug it in, or press **Remove from list**. That only shortens the list and deletes no photos.
`,
        commands: ['shoot.open'],
        methods: ['SelectDirectory', 'DroppedFolder', 'FolderExists', 'GetRecentFolders', 'GetRecentShoots', 'RemoveRecentFolder', 'ScanDirectory'],
        sources: ['add/AddSheet.tsx', 'add/FolderTab.tsx', 'welcome/Welcome.tsx'],
    },
    {
        id: 'devices',
        group: 'Add photos',
        title: 'Phone, camera or card',
        summary: 'Copy photos from a device that is connected by USB.',
        words: 'import iphone ipad android usb ptp mtp gphoto2 image capture sd',
        text: `
1. Connect the device by USB and unlock it. If it asks, tap “Trust This Computer”.
2. Press **Add photos** in the sidebar, then **Device…**.
3. Press **Import Photos** beside the device. **Activity** shows how far it is.
4. Open the new folder when the import has finished.

Do not delete photos from the device until the import has finished. CullSnap itself never deletes anything on it.

A memory card or a drive can also be opened as a folder, without an import. See [page:folders].

## On a Mac
CullSnap can't copy the photos of an iPhone or a camera itself. Press **Open Image Capture** and follow the steps shown there. For Android, choose the USB mode “Photo Transfer (PTP)”.

## On Linux
Some system packages are needed. The **Device** tab shows which are missing and the command that installs them. For Android, choose “File Transfer” mode.

## Where the photos go
Imports go to the folder under [setting:importsDir], at first “CullSnap Imports” in your Pictures folder. They are your originals and CullSnap never deletes them. If a program such as OneDrive or iCloud syncs that folder, the photos are uploaded there, and CullSnap says so.

Versions of CullSnap before this folder existed kept imports in a cache. If you have such photos, CullSnap offers **Move now**.
`,
        settings: ['importsDir'],
        methods: [
            'GetConnectedDevices', 'ImportFromDevice', 'CancelImport', 'CheckDeviceDependencies', 'OpenImageCapture',
            'GetImportsStatus', 'ChooseImportsFolder', 'UseDefaultImportsFolder', 'GetImportsMove', 'MoveImports',
            'CancelImportsMove', 'DismissImportsMoveNotice',
        ],
        sources: [
            'add/DeviceTab.tsx', 'add/LinuxSetup.tsx', 'add/useImports.ts', 'components/DeviceToast.tsx',
            'components/ImportsMoveModal.tsx', 'settings/ImportsFolder.tsx',
        ],
    },
    {
        id: 'cloud',
        group: 'Add photos',
        title: 'Google Drive and iCloud',
        summary: 'Download an album and cull it like a folder.',
        words: 'cloud album sync mirror online photos app cache',
        onSystem: {
            windows: 'iCloud albums need a Mac. Google Drive works on this computer.',
            linux: 'iCloud albums need a Mac. Google Drive works on this computer.',
        },
        text: `
1. Press **Add photos** in the sidebar, then **Cloud albums…**.
2. Press **Connect** beside the service. Google Drive opens your browser to sign in.
3. Press **Browse**, then **Download** beside an album.

The album is copied to this computer. What you mark, move or delete here changes nothing in the cloud.

## iCloud on a Mac
CullSnap reads albums through the Photos app, and macOS asks you to allow that. If you said no, turn on Photos for CullSnap in System Settings, Privacy & Security, Automation. Photos that are only in iCloud can't be copied: in Photos, open Settings, iCloud, choose “Download Originals to this Mac”, then press **Try again**.

## Space on your disk
Downloaded albums stay within [setting:maxCloudCacheMB]. You can remove each one, or all, under [setting:cloudAlbums]. **Disconnect** signs CullSnap out of Google Drive on this computer. To take the permission back altogether, remove CullSnap in your Google account.
`,
        settings: ['maxCloudCacheMB', 'cloudAlbums'],
        methods: [
            'GetCloudSources', 'AuthenticateCloudSource', 'DisconnectCloudSource', 'ListCloudAlbums', 'MirrorCloudAlbum',
            'CancelMirror', 'ListCachedAlbums', 'DeleteCachedAlbum', 'ClearCloudMirror', 'ClearAllCache', 'GetMirrorStats', 'GetCacheStats',
        ],
        sources: [
            'add/CloudTab.tsx', 'add/CloudAlbums.tsx', 'add/CloudResultDialog.tsx', 'add/PermissionHelp.tsx', 'add/useCloud.ts',
            'settings/CloudAlbums.tsx',
        ],
    },
    {
        id: 'formats',
        group: 'Add photos',
        title: 'File types',
        summary: 'Which photos and videos CullSnap shows.',
        words: 'raw cr2 cr3 nef arw dng raf rw2 orf nrw pef srw heic heif jpg png mp4 mov avi mkv webm supported ffmpeg',
        text: `
- **Photos:** JPG, JPEG, PNG, HEIC and HEIF.
- **RAW:** CR2, CR3, NEF, NRW, ARW, DNG, RAF, RW2, ORF, PEF and SRW.
- **Video:** MP4, MOV, AVI, MKV and WEBM.

For a RAW file CullSnap shows the preview that the camera stored in it. It may be smaller than the photo itself, and the zoom says so.

Videos need FFmpeg, which CullSnap downloads by itself. If that failed, it tries again at the next start.

On a Mac, HEIC photos are read by the system. Turn off [setting:useNativeSips] only if some of them look wrong, because the other way is slower.
`,
        settings: ['useNativeSips'],
    },
];
