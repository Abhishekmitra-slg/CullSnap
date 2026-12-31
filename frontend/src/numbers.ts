// Counts are written as the system writes numbers: "1,284" in English.
const format = new Intl.NumberFormat();

export function formatCount(count: number): string {
    return format.format(count);
}
