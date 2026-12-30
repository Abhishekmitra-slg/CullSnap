// The gallery starts the app exactly as main.tsx does, with a stand-in for the
// backend in place first. The page's ?scene= chooses what the backend answers.
import '../compat';
import {installFakeBackend} from './fakeBackend';

installFakeBackend(new URLSearchParams(window.location.search).get('scene') ?? 'empty');
void import('../main');
