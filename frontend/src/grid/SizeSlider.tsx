import { Slider } from '../ui/Slider/Slider';
import styles from './Grid.module.css';
import { CELL } from './gridLayout';

export function SizeSlider({ size, onChange }: { size: number; onChange: (size: number) => void }) {
    return (
        <div className={styles.footer}>
            <Slider label="Photo size" min={CELL.min} max={CELL.max} step={CELL.step} value={size} onChange={onChange} />
        </div>
    );
}
