// Stands in for ../mediaURL in the gallery: every path gets a picture drawn from
// its name, so no picture files are needed and each run looks the same.
const pictures = new Map<string, string>();

/** The gallery has no media server to ask for. */
export async function loadMediaURL(): Promise<void> {}

/** A drawn picture for this path. */
export function mediaURL(path: string): string {
    let picture = pictures.get(path);
    if (!picture) {
        picture = draw([...path].reduce((sum, letter) => (sum * 31 + letter.charCodeAt(0)) % 997, 7));
        pictures.set(path, picture);
    }
    // The viewer adds parameters to the address. After a # they are ignored.
    return `${picture}#`;
}

// A landscape of flat shapes: sharp enough to show cropping, small enough to be quick.
function draw(seed: number): string {
    const canvas = document.createElement('canvas');
    canvas.width = 600;
    canvas.height = 400;
    const paint = canvas.getContext('2d');
    if (!paint) return '';
    const hue = (seed * 47) % 360;
    paint.fillStyle = `hsl(${hue}, 45%, 70%)`;
    paint.fillRect(0, 0, 600, 400);
    paint.fillStyle = `hsl(${(hue + 40) % 360}, 80%, 85%)`;
    paint.beginPath();
    paint.arc(90 + (seed % 420), 110, 45, 0, 2 * Math.PI);
    paint.fill();
    paint.fillStyle = `hsl(${(hue + 180) % 360}, 35%, 30%)`;
    paint.beginPath();
    paint.moveTo(0, 400);
    paint.lineTo(150 + (seed % 200), 170 + (seed % 60));
    paint.lineTo(600, 400);
    paint.fill();
    return canvas.toDataURL('image/png');
}
