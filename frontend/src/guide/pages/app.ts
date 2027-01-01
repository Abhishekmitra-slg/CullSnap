import type { Page } from '../page.ts';

export const app: readonly Page[] = [
    {
        id: 'activity',
        group: 'CullSnap',
        title: 'Work in the background',
        summary: 'See what runs, and pause or stop it.',
        words: 'progress job running pause stop cancel resume queue',
        text: `
Long work such as an import, an analysis or an export runs in the background. Keep culling meanwhile.

The line at the bottom of the window says what runs and how far it is. Click it to open **Activity**, where you can **Pause** an analysis or **Stop** most work. What was finished until then is kept.

An analysis that was stopped goes on where it was with **Continue**, also after a restart.
`,
        methods: ['GetJobs', 'PauseJob', 'StopJob'],
        sources: ['shell/Activity.tsx', 'shell/StatusLine.tsx', 'jobText.ts'],
    },
    {
        id: 'settings',
        group: 'CullSnap',
        title: 'Settings',
        summary: 'Where they are, and how to go back to the start.',
        words: 'preferences options configure defaults reset',
        text: `
Press [key:app.settings]. Type in the search box to find a setting in any section. A change is saved at once, and there is no button for it.

The pages of this guide list the settings that belong to them.

[setting:reset] brings the settings back. The theme, the imports folder and [setting:ratingsInXMP] stay as you set them. Your photos, marks and stars are not touched.
`,
        commands: ['app.settings'],
        settings: ['reset'],
        methods: ['GetAppConfig', 'SetSetting', 'SaveAppConfig', 'ResetAppConfig'],
        sources: ['settings/SettingsView.tsx', 'settings/controls.tsx'],
    },
    {
        id: 'storage',
        group: 'CullSnap',
        title: 'Disk space',
        summary: 'What CullSnap stores besides your photos, and how to clear it.',
        words: 'storage cache size gigabytes clean thumbnails data free',
        text: `
- [setting:cacheSizes]: small pictures for the grid. They are made again when needed.
- [setting:aiStorage]: the models, the program that runs them and the scores of the AI analysis. The largest part is the model that describes photos, and [setting:aiData] can delete it.
- [setting:cloudAlbums]: copies of albums from the cloud. See [page:cloud].

Your photos and imports are never part of this.
`,
        settings: ['cacheSizes', 'aiStorage'],
        methods: ['GetCacheSizes', 'GetAIStorageInfo'],
        sources: ['settings/controls.tsx'],
    },
    {
        id: 'updates',
        group: 'CullSnap',
        title: 'Updates',
        summary: 'Get new versions, and see what changed.',
        words: 'version upgrade homebrew release check about licence',
        text: `
Under [setting:autoUpdate] you choose whether CullSnap looks for new versions, only tells you, or also installs them. To look now, open [setting:about] and press **Check for Updates**.

If you installed CullSnap with Homebrew, update it there. CullSnap shows the command to copy.

After an update, CullSnap shows what is new once. You find it again under [setting:whatsNew], and the changes of all versions at the end of this guide.
`,
        settings: ['autoUpdate', 'about', 'whatsNew'],
        methods: [
            'CheckForUpdate', 'DownloadUpdate', 'RestartForUpdate', 'GetAboutInfo', 'GetChangelog', 'GetChangelogForCurrentVersion',
            'ShouldShowWhatsNew', 'AcknowledgeWhatsNew',
        ],
        sources: ['components/UpdateToast.tsx', 'components/AboutModal.tsx', 'components/Licences.tsx', 'components/WhatsNewModal.tsx'],
    },
    {
        id: 'problems',
        group: 'CullSnap',
        title: 'When something goes wrong',
        summary: 'What to try first, and what to send with a report.',
        words: 'error bug crash slow log help support troubleshoot diagnostics performance missing photos',
        text: `
- **Photos are missing:** look at the filters first, see [page:filters]. Also look under **Rejected** in the sidebar, and in the folder “duplicates” beside them, where moved similar shots go.
- **Files could not be read:** check that the drive is still connected and that you may open the folder.
- **Videos have no picture:** CullSnap could not download its video tools. Check the connection and start CullSnap again.
- **It is slow:** [setting:metrics] shows what the computer is doing. A photo on a network drive or an old card takes longer.

## Report a problem
Open [setting:logs]. The newest file says what CullSnap did. It can hold names of files and folders, so read it before you send it to anyone.

The settings below are for special cases. CullSnap chooses them to fit your computer.
`,
        settings: ['logs', 'systemInfo', 'metrics', 'maxConnections', 'thumbnailWorkers', 'scannerWorkers'],
        methods: ['OpenLog', 'WatchMetrics', 'LogFrontendError'],
        sources: ['components/ErrorBoundary.tsx', 'settings/Diagnostics.tsx'],
    },
];
