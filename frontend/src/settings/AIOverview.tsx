import type {AIProviders} from '../backend';
import {ON_THIS_COMPUTER} from '../aiWords';
import {summarize} from '../usage/summary';
import {useUsage} from '../usage/usageStore';
import type {SectionId} from './settings';
import {useAssistants} from './useAssistants';
import {useProgramsOffered} from '../connect/useProgramsOffered';
import styles from './settings.module.css';

const ON_THIS_MACHINE = /^(localhost|127(\.\d+){3}|\[::1\])(:\d+)?$/i;

/** Where the analysis sends photos: nowhere, unless a provider was chosen. */
function whereabouts(providers: AIProviders): string {
    const chosen = providers.providers.find(p => p.id === providers.active);
    if (!chosen) return `stays ${ON_THIS_COMPUTER}`;
    if (ON_THIS_MACHINE.test(chosen.host)) return `stays ${ON_THIS_COMPUTER}, with the program at ${chosen.host}`;
    return `small copies go to ${chosen.name}`;
}

interface AIOverviewProps {
    enabled: boolean;
    /** null until they are read. */
    providers: AIProviders | null;
    goTo: (section: SectionId) => void;
}

/** One live line for each page about AI, which opens it. */
export function AIOverview({enabled, providers, goTo}: AIOverviewProps) {
    const used = summarize(useUsage(), enabled);
    const names = providers?.providers.map(p => p.name).join(', ');
    const assistants = useAssistants();
    const added = assistants?.filter(a => a.setUp).map(a => a.name).join(', ');
    const programs = useProgramsOffered();
    const connected = programs?.programs.map(p => p.name).join(', ');
    const lines: {section: SectionId; title: string; state: string}[] = [
        {section: 'aiAnalysis', title: 'AI analysis', state: !enabled ? 'off' : providers ? `on · ${whereabouts(providers)}` : 'on'},
        {section: 'aiProviders', title: 'AI providers', state: providers ? names || 'none' : ''},
        ...(assistants ? [{section: 'aiAssistants' as const, title: 'Assistants', state: added || 'none added'}] : []),
        ...(programs ? [{section: 'aiPrograms' as const, title: 'Connected programs', state: connected || 'none'}] : []),
        {section: 'aiUse', title: 'Use and cost', state: used ? [used.tokens, used.amount].filter(Boolean).join(' · ') : 'nothing this month'},
    ];
    return (
        <div className={styles.overview}>
            {lines.map(line => (
                <button key={line.section} type="button" onClick={() => goTo(line.section)}>
                    <strong>{line.title}</strong>
                    <span className={styles.muted}>{line.state}</span>
                </button>
            ))}
        </div>
    );
}
