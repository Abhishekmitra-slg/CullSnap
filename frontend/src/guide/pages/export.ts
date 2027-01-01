import type { Page } from '../page.ts';

export const exporting: readonly Page[] = [
    {
        id: 'export',
        group: 'Export',
        title: 'Export photos',
        summary: 'Copy your keepers to a new folder.',
        words: 'copy save deliver output rename session destination',
        text: `
1. Press the export button at the top right.
2. Choose what to export: the picked photos, the selected ones, or all that are shown.
3. Press **Choose…** and select a place. CullSnap makes a new folder there, and you can change its name.
4. Look at the number of files and the free space, then press **Export**.

The originals stay where they are, and nothing at the destination is replaced. All files of a photo arrive together or not at all.

## What comes along
- **.xmp files** with stars and edits.
- **Live Photo videos.**
- **RAW files of picked JPEG or HEIC photos**, which are off at first.

**Put the date taken first** starts each name with the date, so that photos of two cameras sort together. Your choices are remembered, and are also in the settings below.

## Afterwards
The photos stay picked and get a mark that says they were exported. To see only those, use the filter **Exported** under **More**. If a file could not be copied, CullSnap names it and offers **Try these again**.
`,
        settings: ['exportSidecars', 'exportLiveVideo', 'exportRAW', 'exportDatePrefix'],
        methods: ['ExportPhotos', 'EstimateExport', 'SelectExportDirectory', 'GetExportPlace', 'GetExportedStatus'],
        sources: ['export/', 'components/ExportFailuresModal.tsx', 'filters/FilterBar.tsx'],
    },
];
