import type { Page } from '../page.ts';

export const cull: readonly Page[] = [
    {
        id: 'marks',
        group: 'Cull',
        title: 'Pick, reject and rate',
        summary: 'Say what you keep, one key for each photo.',
        words: 'flag select star rating mark favourite keep multiple range batch',
        text: `
- [key:photo.pick] picks a photo. The same key again takes the pick away.
- [key:photo.reject] rejects it. Nothing is deleted or moved. See [page:rejects].
- [key:photo.stars.1] to [key:photo.stars.5] give stars, [key:photo.stars.0] clears them.
- [key:photo.unflag] takes a pick or a reject away.

Under the large photo there are buttons for the same.

## Go faster
Hold Shift with a mark to go on to the next photo. To do that after every mark, turn on [setting:advance].

## Several photos at once
Click the first, then hold Shift and click the last. To add single photos, hold Ctrl (Command on a Mac) and click. A mark then goes to all of them. [key:go.select.one] leaves only the current one.

## What is left
**Unreviewed** in the sidebar lists the photos without a pick, a reject or stars.
`,
        commands: ['photo.*', 'go.extend.*', 'go.select.all', 'go.select.one'],
        settings: ['advance'],
        methods: [
            'SetMarks', 'SetPhotoFlags', 'SetPhotoRating', 'SetPhotoRatings', 'ToggleSelection', 'GetSelections', 'GetRejected', 'GetRatingsForDirectory',
        ],
        sources: ['loupe/ActionBar.tsx', 'components/SelectionBar.tsx', 'hooks/useMarks.ts'],
    },
    {
        id: 'view',
        group: 'Cull',
        title: 'Look closely',
        summary: 'Grid, one large photo, 100% and faces.',
        words: 'zoom loupe grid thumbnail filmstrip focus sharp blurry full screen pixel size pan',
        text: `
- [key:view.grid] shows the grid, [key:view.cull] one large photo beside it.
- [key:go.open] opens the current photo large, [key:go.back] goes back.

## Is it sharp?
1. Press [key:view.zoom], or click the photo, to see it at 100%.
2. Drag to move around in it.
3. Press [key:view.face] to jump to the next face. This needs an AI analysis first, see [page:ai].
4. Press [key:view.zoom.end] or [key:view.zoom] to see the whole photo again.

- With the inspector open, **Face boxes** at the top left of the photo draws a box around each face. Choose a box to see only that person's photos.

## Make it yours
- [key:view.cells.larger] and [key:view.cells.smaller] change the size of the photos in the grid.
- [setting:strip] puts the photos in one row below the large one.
`,
        commands: ['view.grid', 'view.cull', 'view.cells.*', 'view.zoom', 'view.zoom.end', 'view.face', 'view.pan.*', 'go.left', 'go.right', 'go.up', 'go.down', 'go.open', 'go.back'],
        settings: ['strip', 'photoSize'],
        methods: ['GetMediaURL', 'PreloadThumbnails', 'PreloadThumbnailsForPhotos'],
        sources: ['grid/', 'loupe/Filmstrip.tsx', 'loupe/Viewer.tsx', 'loupe/ZoomControls.tsx'],
    },
    {
        id: 'filters',
        group: 'Cull',
        title: 'Filter and sort',
        summary: 'Show only the photos you want to see now, in the order you want.',
        words: 'search order capture time date name hide show only chips missing photos disappeared',
        text: `
The filters are in the bar above the photos. In a narrow window they are in one menu named **Filters**.

- **Stars:** a number or more. Turn on **Exactly this many** for only that number.
- **Picked**, **Unreviewed** and, once there are any, **Rejected**.
- **Type:** RAW, JPEG or video.
- **More:** exported photos, photos with faces, a lowest AI score, and people.
- **Marked by** is under **More** once an assistant or a connected program has marked a photo in the folder. It shows the photos that have a pick, a reject or stars from you, from an assistant or from a connected program. A suggestion that you apply counts as from whoever suggested it, so one of an assistant is under **An assistant**. Marks read from a file, or made before CullSnap recorded who made them, are under none of the three.
- **One AI run** is there after **Show these photos** in **Activity**, see [page:ai]. Press it to turn it off.

Filters add up: with two of them, a photo has to pass both. **Clear filters** shows everything again. If photos seem to be missing, look here first.

## Order
The menu at the right sorts by **Capture time**, **Name**, **Stars** or **AI score**.
`,
        methods: ['ReadPhotoInfo', 'GetPhotoInfo', 'GetMarkMakers'],
        sources: ['filters/'],
    },
    {
        id: 'compare',
        group: 'Cull',
        title: 'Compare side by side',
        summary: 'Two to six photos with one zoom for all, to keep the best.',
        words: 'versus best of series burst choose winner',
        text: `
1. Select the photos, or stand on one of a group of similar shots. With neither, CullSnap takes the current photo and the next one.
2. Press [key:view.compare].
3. Press [key:view.zoom] for 100%. All photos zoom and move together. Hold Alt and drag to move only one.
4. Press [key:view.face] to put every photo on the same face.
5. Go to the best one with the left and right arrows and press [key:go.open]. It is picked, and the others are rejected unless they already have a pick, a reject or stars.

[key:go.back] goes back without deciding. All other marks work here too, for the photo that has the frame.

With more than six photos, the rest are in a row below. The up and down arrows swap the current one for the next of them.
`,
        commands: ['view.compare'],
        sources: ['compare/'],
    },
    {
        id: 'similar',
        group: 'Cull',
        title: 'Similar shots',
        summary: 'Find series of almost the same photo and move the extra ones aside.',
        words: 'duplicates dedupe burst stack group near identical copies clean up',
        text: `
1. Press **Similar shots** in the sidebar. CullSnap compares all photos of the folder, then shows the first group side by side.
2. CullSnap marks one photo of each group as “Suggested” and says why, for example “Sharpest”. The photos that stay say **Kept**. Press [key:compare.keep] to keep another one too, or to let one go. At least one of each group stays.
3. Press [key:compare.next] for the next group and [key:compare.previous] for the one before. Zoom and marks work as in [page:compare].
4. Press the **Move** button at the top. It takes the photos of all groups that are neither kept, picked, starred nor rejected. A list shows what stays and what goes, and nothing moves before you confirm it.

To go on later, press **Similar shots** again. Rejected photos are not moved here, see [page:rejects].

Moved photos go to a folder named “duplicates” beside the originals. Nothing is deleted. **Undo Last Move** in the sidebar puts them back. For photos that an earlier version of CullSnap moved there is no record to undo from: the sidebar then says how many are in the folder, and **Show duplicates folder** opens it.

## Stacks
In the grid, similar shots lie on one pile with their number. Click the number to open the pile, and again to close it. Press [key:go.open] on a pile to go through its group as above.

Your own marks come first: a picked or starred photo always stays, and the best of them is the suggested one, marked “Your pick” or “Your stars”. In a group without marks, CullSnap suggests one by sharpness, exposure and noise. That is only a suggestion: it can't know which smile you like.
`,
        commands: ['compare.keep', 'compare.next', 'compare.previous'],
        methods: [
            'FindDuplicates', 'CheckDedupStatus', 'CancelDeduplicate', 'GetSimilarGroups', 'SetSimilarKeep', 'MoveDuplicates', 'UndoDuplicateMove',
        ],
        sources: ['components/DuplicateReviewModal.tsx', 'hooks/useDuplicates.ts', 'grid/GridCell.tsx', 'compare/'],
    },
    {
        id: 'rejects',
        group: 'Cull',
        title: 'Move rejects aside',
        summary: 'Get rejected photos out of the folder, and back if you change your mind.',
        words: 'delete trash remove bin reject clean',
        text: `
1. Press **Rejected** in the sidebar and look through them once more.
2. Press the button that moves them, below the list in the sidebar. CullSnap first shows which files will move.
3. Press **Move rejects**.

They go to a folder named “CullSnap Rejects” beside the photos. CullSnap never deletes them. To free the space, delete that folder yourself once you are sure.

The button **Put back** in the sidebar returns the files to where they were.
`,
        methods: ['PlanRejects', 'MoveRejects', 'CancelRejects', 'UndoRejectMove', 'GetRejectUndoCount'],
        sources: ['components/RejectsDialog.tsx', 'hooks/useRejects.ts'],
    },
    {
        id: 'pairs',
        group: 'Cull',
        title: 'RAW and JPEG together',
        summary: 'How photos that consist of several files are treated.',
        words: 'pair sidecar live photo companion raw+jpeg heic video',
        text: `
A RAW file and the JPEG or HEIC of the same name are shown as one photo, marked RAW+JPEG. A pick, a reject or a star goes to both files. To see them as two, turn off [setting:pairs], or **RAW and JPEG as one photo** in the filter **Type**.

Files that belong to a photo go with it when CullSnap moves or exports it: the .xmp file with its stars and edits, and the video of a Live Photo. A RAW file is exported with its JPEG only if you ask for it. See [page:export].
`,
        settings: ['pairs'],
        sources: ['hooks/usePairs.ts', 'filters/FilterBar.tsx'],
    },
    {
        id: 'xmp',
        group: 'Cull',
        title: 'Stars in other programs',
        summary: 'How stars get to Lightroom and back.',
        words: 'xmp sidecar lightroom digikam capture one metadata sync rating conflict',
        text: `
CullSnap saves stars in an .xmp file beside each photo. Lightroom reads it for RAW photos and ignores it for JPEG and HEIC. darktable and digiKam can use it for those too. Of an .xmp file that is already there, only the stars change, and your edits stay.

Picks and rejects are only in CullSnap.

## Stars changed somewhere else
CullSnap notices them when you open the folder or come back to the window. If the stars changed on both sides, it asks: **Use the files’ stars** or **Keep CullSnap’s stars**.

Stars from an early version of CullSnap are saved beside the photos only when you say so.

To keep stars in CullSnap only, turn off [setting:ratingsInXMP].
`,
        settings: ['ratingsInXMP'],
        methods: ['CheckRatingFiles', 'GetRatingFiles', 'ResolveRatings', 'SaveOlderRatings', 'ShownRatingQuestion', 'AnnouncedRatingFiles'],
        sources: ['components/RatingFilesNotice.tsx'],
    },
    {
        id: 'info',
        group: 'Cull',
        title: 'Photo details',
        summary: 'Histogram, camera settings and file of the current photo.',
        words: 'exif metadata iso aperture shutter lens histogram dimensions inspector',
        text: `
Press [key:view.inspector] and choose **Info**.

- **Histogram:** dark tones at the left, bright ones at the right. For a RAW file it is that of the preview in the file.
- **Camera:** camera, lens, ISO, aperture and shutter, if the file has them.
- **File:** name, size, dimensions, when it was taken, and whether its stars are saved beside it.
- **AI opinion:** the score with its reasons, see [page:ai].
`,
        methods: ['GetPhotoDetails', 'GetHistogram'],
        sources: ['inspector/Histogram.tsx', 'inspector/InfoTab.tsx'],
    },
    {
        id: 'video',
        group: 'Cull',
        title: 'Videos',
        summary: 'Watch clips and export only the part you need.',
        words: 'trim cut clip movie length ffmpeg',
        text: `
Videos are in the grid with the photos, and take the same marks.

## Export a part of a video
1. Open the video large and play it to where the part begins.
2. Press **Set Start**. Go to the end and press **Set End**. You can also drag the two handles.
3. Pick the video and export it. Only that part is written. The original stays whole.

Export before you open another folder: the start and end are not kept.

Videos are left out of Compare and of similar shots, and are never sent to an AI provider.
`,
        sources: ['loupe/Viewer.tsx'],
    },
    {
        id: 'undo',
        group: 'Cull',
        title: 'Undo',
        summary: 'What can be taken back, and what can’t.',
        words: 'revert restore back mistake redo history',
        text: `
[key:edit.undo] takes back the last step, and the one before when you press it again. [key:edit.redo] does it again.

- **It reaches:** picks, rejects, stars, and photos moved as rejects or similar shots, in the open folder.
- **It does not reach:** exports, imports, settings, results of the AI, and merged people.

A mark on many photos at once is one step. If a photo was changed somewhere else since, CullSnap leaves it alone and says so.

Moved photos can also be put back later, with the buttons in the sidebar.
`,
        commands: ['edit.*'],
        sources: ['hooks/useHistory.ts', 'history.ts'],
    },
];
