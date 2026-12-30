// TRIAL ONLY: a bare 44 px bar, to see how it works as the Mac title bar.
import { createRoot } from 'react-dom/client'
import { useEffect, useState } from 'react'
import {
    WindowFullscreen,
    WindowIsFullscreen,
    WindowToggleMaximise,
    WindowUnfullscreen,
} from '../wailsjs/runtime/runtime'

function Trial() {
    const [clicks, setClicks] = useState(0)
    const [full, setFull] = useState(false)
    useEffect(() => {
        const check = () => { WindowIsFullscreen().then(setFull) }
        window.addEventListener('resize', check)
        return () => window.removeEventListener('resize', check)
    }, [])
    const noDrag = { ['--wails-draggable' as string]: 'no-drag', height: 28, fontSize: 13 }
    return (
        <div style={{ color: '#fff', fontFamily: 'system-ui', height: '100vh', background: '#161616' }}>
            <div
                style={{ ['--wails-draggable' as string]: 'drag', height: 52, background: '#333', display: 'flex', alignItems: 'center', gap: 12, paddingLeft: full ? 8 : 86, borderBottom: '1px solid red' }}
                onDoubleClick={e => { if (e.target === e.currentTarget) WindowToggleMaximise() }}
            >
                <button style={{ ...noDrag, width: 80 }} onClick={() => setClicks(c => c + 1)}>Sidebar</button>
                <button style={{ ...noDrag, width: 120 }} onClick={() => (full ? WindowUnfullscreen() : WindowFullscreen())}>Full screen</button>
            </div>
            <p style={{ fontSize: 48, margin: 24 }}>clicks: {clicks} · full screen: {String(full)}</p>
        </div>
    )
}

document.body.style.margin = '0'
createRoot(document.getElementById('root')!).render(<Trial />)
