import React from 'react'
import { createRoot } from 'react-dom/client'
import './index.css'
import App from './App'
import { ErrorBoundary } from './components/ErrorBoundary'
import { loadMediaURL } from './mediaURL'

const container = document.getElementById('root')

const root = createRoot(container!)

loadMediaURL()
    .catch(err => console.error('Failed to get the media server address:', err))
    .finally(() => root.render(
        <React.StrictMode>
            <ErrorBoundary>
                <App />
            </ErrorBoundary>
        </React.StrictMode>
    ))
