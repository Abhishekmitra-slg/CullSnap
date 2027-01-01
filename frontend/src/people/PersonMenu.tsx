import { useEffect, useState } from 'react';
import { clickedWithoutFocus } from '../focusOpener';
import { Menu } from '../ui/Menu/Menu';

interface Props {
    /** Corner of the menu in the window. It is moved if the menu would not fit there. */
    x: number;
    y: number;
    label: string;
    onRename: () => void;
    onMerge: () => void;
    onHide: () => void;
    onClose: () => void;
}

/** Menu for one person in the People view. */
export function PersonMenu({ x, y, label, onRename, onMerge, onHide, onClose }: Props) {
    // Taken while rendering, before the menu takes the focus.
    const [opener] = useState(() => clickedWithoutFocus() ?? document.activeElement as HTMLElement | null);

    // Return the focus, so that keyboard users continue where they were, unless the
    // action moved it, as renaming does.
    useEffect(() => () => {
        if (document.activeElement === document.body && opener?.isConnected) opener.focus();
    }, [opener]);

    useEffect(() => {
        window.addEventListener('scroll', onClose, true);
        window.addEventListener('resize', onClose);
        return () => {
            window.removeEventListener('scroll', onClose, true);
            window.removeEventListener('resize', onClose);
        };
    }, [onClose]);

    return (
        <Menu
            label={label}
            at={{ x, y }}
            onClose={onClose}
            items={[
                { label: 'Rename', onSelect: onRename },
                { label: 'Merge with...', onSelect: onMerge },
                { label: 'Hide from filter', onSelect: onHide },
            ]}
        />
    );
}
