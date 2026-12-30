/// <reference types="vitest/config" />
import {defineConfig} from 'vite'
import react from '@vitejs/plugin-react'

// https://vitejs.dev/config/
export default defineConfig({
  plugins: [react()],
  server: {
    host: '127.0.0.1'
  },
  test: {
    // The interface runs in a webview, so tests need a DOM.
    environment: 'jsdom',
    include: ['src/**/*.test.{ts,tsx}'],
    // Without this, the calls and results set on a mock in one test leak into the next.
    mockReset: true
  }
})
