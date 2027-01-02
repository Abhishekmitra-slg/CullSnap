// The gallery starts the app exactly as main.tsx does, with a stand-in for the
// backend in place first. The page's ?scene= chooses what the backend answers.
import '../compat';
import {installFakeBackend} from './fakeBackend';

const query = new URLSearchParams(window.location.search);
const scene = query.get('scene') ?? 'empty';

if (scene === 'components') {
    void import('./components').then(page => page.showComponents(query.get('theme') ?? 'dark'));
} else if (scene === 'assistant' || scene === 'assistant-cards' || scene === 'assistant-narrow' || scene === 'assistant-own' || scene === 'assistant-own-ready') {
    installFakeBackend('empty'); // for the link that opens in the browser
    void import('./assistant').then(page => page.showAssistant(query.get('theme') ?? 'dark', scene));
} else {
    installFakeBackend(scene);
    void import('../main');
}
