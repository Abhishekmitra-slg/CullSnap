// The gallery starts the app exactly as main.tsx does, with a stand-in for the
// backend in place first. The page's ?scene= chooses what the backend answers.
import '../compat';
import {installFakeBackend} from './fakeBackend';

const query = new URLSearchParams(window.location.search);
const scene = query.get('scene') ?? 'empty';

if (scene === 'components') {
    void import('./components').then(page => page.showComponents(query.get('theme') ?? 'dark'));
} else {
    installFakeBackend(scene);
    void import('../main');
}
