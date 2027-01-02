/** "1 face", "2 faces". */
const count = (n: number, one: string, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;

interface Counts {
    /** Photos analyzed by this run. */
    scored: number;
    /** Faces in those photos. */
    faces: number;
    /** People in the whole folder. */
    clusters: number;
    /** Photos that got a description in this run. */
    described: number;
    /** People whose photos were put in order in this run. */
    compared: number;
}

/**
 * What a run of the analysis did. A run that continues an earlier one often
 * analyzes nothing new, so zeros are left out, and so are the folder's people
 * when the run added nothing to them.
 */
export function AnalysisCounts({ summary }: { summary: Counts }) {
    const { scored, faces, clusters, described, compared } = summary;
    return (
        <>
            {scored > 0 && <p>{count(scored, 'photo')} analyzed{faces > 0 && `, ${count(faces, 'face')} found`}.</p>}
            {scored > 0 && clusters > 0 && <p>{count(clusters, 'person', 'people')} in this folder.</p>}
            {described > 0 && <p>{count(described, 'photo')} described.</p>}
            {compared > 0 && <p>Photos of {count(compared, 'person', 'people')} compared.</p>}
            {scored === 0 && described === 0 && compared === 0 && <p>No new photos were analyzed.</p>}
        </>
    );
}
