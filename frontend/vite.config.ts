/// <reference types="vitest/config" />
import {defineConfig} from 'vite'
import react from '@vitejs/plugin-react'

// macOS 12, the oldest system CullSnap runs on, has a Safari 15 web view. With
// Vite's default the component library leaves the page blank there.
export const buildTarget = ['safari15', 'chrome111'];

// https://vitejs.dev/config/
export default defineConfig({
  plugins: [react()],
  build: {
    target: buildTarget
  },
  server: {
    host: '127.0.0.1'
  },
  test: {
    // The interface runs in a webview, so tests need a DOM.
    environment: 'jsdom',
    include: ['src/**/*.test.{ts,tsx}'],
    // Vitest leaves stylesheets empty by default. The token tests read them.
    css: {include: [/\.css\?raw$/]},
    // Without this, the calls and results set on a mock in one test leak into the next.
    mockReset: true
  }
})
