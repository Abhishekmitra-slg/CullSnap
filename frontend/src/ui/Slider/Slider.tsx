import { Slider as Base } from '@base-ui/react/slider';
import styles from './Slider.module.css';

interface SliderProps {
    /** Names the slider for screen readers. */
    label: string;
    min: number;
    max: number;
    step: number;
    value: number;
    onChange: (value: number) => void;
}

/** Chooses a number from a range, by dragging or with the arrow keys. */
export function Slider({ label, min, max, step, value, onChange }: SliderProps) {
    return (
        <Base.Root className={styles.slider} min={min} max={max} step={step} value={value} onValueChange={next => onChange(next as number)}>
            <Base.Control className={styles.control}>
                <Base.Track className={styles.track}>
                    <Base.Indicator className={styles.indicator} />
                    <Base.Thumb className={styles.thumb} getAriaLabel={() => label} />
                </Base.Track>
            </Base.Control>
        </Base.Root>
    );
}
