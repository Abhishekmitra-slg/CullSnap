import type { Page } from './page.ts';
import { add } from './pages/add.ts';
import { ai } from './pages/ai.ts';
import { app } from './pages/app.ts';
import { cull } from './pages/cull.ts';
import { exporting } from './pages/export.ts';
import { start } from './pages/start.ts';

/** Every page of the guide, in the order of the list. */
export const PAGES: readonly Page[] = [...start, ...add, ...cull, ...ai, ...exporting, ...app];
