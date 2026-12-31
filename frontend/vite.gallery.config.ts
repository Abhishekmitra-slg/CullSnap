import {fileURLToPath} from 'node:url'
import {defineConfig, mergeConfig} from 'vite'
import app from './vite.config'

const pictures = fileURLToPath(new URL('./src/gallery/mediaURL.ts', import.meta.url))

// The gallery is the app with a stand-in backend, for the picture tests. It has
// its own config so that nothing of it can end up in the app.
export default mergeConfig(app, defineConfig({
  plugins: [{
    name: 'gallery-pictures',
    enforce: 'pre',
    // There is no media server, so photos are drawn on a canvas instead.
    resolveId: source => (source.endsWith('/mediaURL') ? pictures : undefined)
  }],
  build: {
    outDir: 'dist-gallery',
    rollupOptions: {input: 'gallery.html'}
  }
}))
