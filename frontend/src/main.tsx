// First, so that everything after it finds what an old web view lacks.
import './compat'
import React from 'react'
import { createRoot } from 'react-dom/client'
import '@fontsource-variable/inter/wght.css'
import './index.css'
import App from './App'
import { ErrorBoundary } from './components/ErrorBoundary'
import { ToastRegion } from './ui/Toast/ToastRegion'
import { loadMediaURL } from './mediaURL'
import { watchForErrors } from './errorLog'

// First, so that errors during startup reach the log too.
watchForErrors()

const container = document.getElementById('root')

const root = createRoot(container!)

loadMediaURL()
    .catch(err => console.error('Failed to get the media server address:', err))
    .finally(() => root.render(
        <React.StrictMode>
            <ErrorBoundary>
                <App />
                <ToastRegion />
            </ErrorBoundary>
        </React.StrictMode>
    ))
