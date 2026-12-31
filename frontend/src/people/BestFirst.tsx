import { ArrowLeft } from 'lucide-react';
import type { storage } from '../../wailsjs/go/models';
import { baseName } from '../paths';
import { takeFocus } from './people';
import { Button } from '../ui/Button/Button';
import styles from './PeopleView.module.css';

interface BestFirstProps {
    name: string;
    ranking: storage.VLMRankingGroupRow;
    /** The small picture of a photo. */
    pictureOf: (path: string) => string;
    onShowPhoto: (path: string) => void;
    onBack: () => void;
}

/** The photos of one person, the best first, with what the AI noted about each. */
export function BestFirst({ name, ranking, pictureOf, onShowPhoto, onBack }: BestFirstProps) {
    const photos = [...(ranking.rankings ?? [])].sort((a, b) => a.rank - b.rank);
    return (
        <>
            <Button kind="quiet" size="small" icon={<ArrowLeft size={16} strokeWidth={1.5} />} onClick={onBack} ref={takeFocus}>
                All people
            </Button>
            <h3 className={styles.rankTitle}>Best first: {name}</h3>
            {/* Text of the model: React shows it as text, never as markup. */}
            {ranking.explanation && <p className={styles.quiet}>{ranking.explanation}</p>}
            <ol className={styles.ranks}>
                {photos.map(photo => (
                    <li key={photo.photoPath}>
                        <button type="button" className={styles.rank} onClick={() => onShowPhoto(photo.photoPath)}>
                            <span className={styles.position}>{photo.rank}</span>
                            <img src={pictureOf(photo.photoPath)} alt="" />
                            <span className={styles.rankText}>
                                <span>{baseName(photo.photoPath)}</span>
                                {photo.notes && <span className={styles.quiet}>{photo.notes}</span>}
                            </span>
                        </button>
                    </li>
                ))}
            </ol>
        </>
    );
}
