import { useState, useEffect, useRef } from 'react';
import { Shield, Bug, FileText, Zap, Wrench, AlertTriangle } from 'lucide-react';
import type { LucideIcon } from 'lucide-react';
import { GetChangelogForCurrentVersion, AcknowledgeWhatsNew } from '../../wailsjs/go/app/App';
import { Button } from '../ui/Button/Button';
import { Dialog } from '../ui/Dialog/Dialog';
import styles from './WhatsNewModal.module.css';

interface WhatsNewModalProps {
    onClose: () => void;
}

interface ChangelogSection {
    title: string;
    items: string[];
}

function parseChangelog(raw: string): { version: string; date: string; sections: ChangelogSection[] } {
    const lines = raw.split('\n');
    let version = '';
    let date = '';
    const sections: ChangelogSection[] = [];
    let currentSection: ChangelogSection | null = null;

    for (const line of lines) {
        const versionMatch = line.match(/^## \[(.+?)\] - (.+)$/);
        if (versionMatch) {
            version = versionMatch[1];
            date = versionMatch[2];
            continue;
        }
        const sectionMatch = line.match(/^### (.+)$/);
        if (sectionMatch) {
            if (currentSection && currentSection.items.length > 0) {
                sections.push(currentSection);
            }
            currentSection = { title: sectionMatch[1], items: [] };
            continue;
        }
        if (line.startsWith('- ') && currentSection) {
            let item = line.slice(2);
            item = item.replace(/\*\(([^)]+)\)\*\s*/, '[$1] ');
            currentSection.items.push(item);
        }
    }
    if (currentSection && currentSection.items.length > 0) {
        sections.push(currentSection);
    }
    return { version, date, sections };
}

const sectionIcons: Record<string, LucideIcon> = {
    'Security': Shield,
    'Bug Fixes': Bug,
    'Documentation': FileText,
    'Performance': Zap,
    'Miscellaneous': Wrench,
    'Breaking Changes': AlertTriangle,
};

export function WhatsNewModal({ onClose }: WhatsNewModalProps) {
    const [changelog, setChangelog] = useState<{ version: string; date: string; sections: ChangelogSection[] } | null>(null);
    const [loading, setLoading] = useState(true);
    // Enter should do what the person came to do, not press the close button.
    const dismiss = useRef<HTMLButtonElement>(null);

    useEffect(() => {
        GetChangelogForCurrentVersion()
            .then(raw => {
                if (raw) {
                    setChangelog(parseChangelog(raw));
                }
                setLoading(false);
            })
            .catch(() => setLoading(false));
    }, []);

    const handleDismiss = () => {
        AcknowledgeWhatsNew().catch(console.error);
        onClose();
    };

    useEffect(() => {
        if (!loading && (!changelog || changelog.sections.length === 0)) {
            AcknowledgeWhatsNew().catch(console.error);
            onClose();
        }
    }, [loading, changelog, onClose]);

    if (loading) return null;
    if (!changelog || changelog.sections.length === 0) return null;

    return (
        <Dialog
            guide="updates"
            title={`What's new in ${changelog.version}`}
            initialFocus={dismiss}
            onClose={handleDismiss}
            footer={<Button ref={dismiss} onClick={handleDismiss}>Dismiss</Button>}
        >
            <p className={styles.date}>Released {changelog.date}</p>
            {changelog.sections.map(section => {
                const Icon = sectionIcons[section.title];
                return (
                    <div key={section.title} className={styles.section}>
                        <h3 className={styles.heading}>
                            {Icon && <Icon size={14} strokeWidth={1.5} aria-hidden="true" />} {section.title}
                        </h3>
                        <ul className={styles.items}>
                            {section.items.map((item, i) => <li key={i}>{item}</li>)}
                        </ul>
                    </div>
                );
            })}
        </Dialog>
    );
}
