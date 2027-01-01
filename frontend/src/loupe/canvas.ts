/** How bright it is behind the large photo. 'theme' is the theme's own grey. */
export type Canvas = 'theme' | 'black' | 'dark' | 'grey' | 'white';

export const CANVAS_CHOICES: { value: Canvas; label: string }[] = [
    { value: 'theme', label: 'Follow the theme' },
    { value: 'black', label: 'Black' },
    { value: 'dark', label: 'Dark grey' },
    { value: 'grey', label: 'Mid grey' },
    { value: 'white', label: 'White' },
];
