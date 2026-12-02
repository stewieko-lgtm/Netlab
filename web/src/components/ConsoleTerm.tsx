import { useCallback, useEffect, useRef, useState } from 'react'
import { Terminal, type ITheme } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'
import { useUi, type Theme } from '../store/ui'

const DARK: ITheme = {
  background: '#0a0f16', foreground: '#dbe5f0', cursor: '#5aa2ff', cursorAccent: '#0a0f16', selectionBackground: '#2d4a73',
  black: '#1b2431', red: '#ff6b6b', green: '#3ddc97', yellow: '#f5b942', blue: '#5aa2ff', magenta: '#b794f6', cyan: '#4fd1d9', white: '#dbe5f0',
  brightBlack: '#5d6b7e', brightRed: '#ff8f8f', brightGreen: '#6ff0b8', brightYellow: '#ffd479', brightBlue: '#8abfff', brightMagenta: '#cdb0fa', brightCyan: '#7fe3e9', brightWhite: '#ffffff',
}
const LIGHT: ITheme = {
  background: '#ffffff', foreground: '#16202c', cursor: '#1f6feb', cursorAccent: '#ffffff', selectionBackground: '#b9d4f8',
  black: '#16202c', red: '#c62828', green: '#0f8a5b', yellow: '#8a5a00', blue: '#1f6feb', magenta: '#7a46d6', cyan: '#0b7a85', white: '#d3dbe6',
  brightBlack: '#566579', brightRed: '#e53935', brightGreen: '#12a36b', brightYellow: '#b36b00', brightBlue: '#3b82f6', brightMagenta: '#9061e8', brightCyan: '#0e95a3', brightWhite: '#ffffff',
}
export const termTheme = (t: Theme): ITheme => (t === 'dark' ? DARK : LIGHT)

const CLOSED_LINE = '\r\n\x1b[33m[bağlantı kapandı — yeniden bağlan]\x1b[0m\r\n'

/** Tek düğümün xterm konsolu: /ws/console/{lab}/{node}; ikili mesaj = terminal verisi, metin = resize. */
export function ConsoleTerm({ labId, nodeId, active }: { labId: string; nodeId: string; active: boolean }) {
  const host = useRef<HTMLDivElement>(null)
  const termRef = useRef<Terminal | null>(null)
  const fitRef = useRef<FitAddon | null>(null)
  const wsRef = useRef<WebSocket | null>(null)
  const theme = useUi((s) => s.theme)
  const [state, setState] = useState<'connecting' | 'open' | 'closed'>('connecting')

  const sendSize = useCallback(() => {
    const t = termRef.current
    const ws = wsRef.current
    if (t && ws && ws.readyState === WebSocket.OPEN) ws.send(JSON.stringify({ type: 'resize', cols: t.cols, rows: t.rows }))
  }, [])

  const fit = useCallback(() => {
    const el = host.current
    if (!el || el.clientWidth === 0 || el.clientHeight === 0) return // gizli sekme
    try {
      fitRef.current?.fit()
    } catch {
      /* ölçü henüz yok */
    }
    sendSize()
  }, [sendSize])

  const connect = useCallback(() => {
    const term = termRef.current
    if (!term) return
    wsRef.current?.close()
    const proto = location.protocol === 'https:' ? 'wss' : 'ws'
    const ws = new WebSocket(`${proto}://${location.host}/ws/console/${encodeURIComponent(labId)}/${encodeURIComponent(nodeId)}`)
    ws.binaryType = 'arraybuffer'
    wsRef.current = ws
    setState('connecting')
    ws.onopen = () => {
      if (wsRef.current !== ws) return
      setState('open')
      fit()
      sendSize()
    }
    ws.onmessage = (ev: MessageEvent) => {
      if (ev.data instanceof ArrayBuffer) term.write(new Uint8Array(ev.data))
    }
    ws.onclose = () => {
      if (wsRef.current !== ws) return
      wsRef.current = null
      setState('closed')
      term.write(CLOSED_LINE)
    }
  }, [labId, nodeId, fit, sendSize])

  useEffect(() => {
    const el = host.current
    if (!el) return
    const term = new Terminal({
      fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace',
      fontSize: 13,
      cursorBlink: true,
      scrollback: 5000,
      theme: termTheme(useUi.getState().theme),
    })
    const fitAddon = new FitAddon()
    term.loadAddon(fitAddon)
    term.open(el)
    termRef.current = term
    fitRef.current = fitAddon
    const enc = new TextEncoder()
    term.onData((d) => {
      const ws = wsRef.current
      if (ws && ws.readyState === WebSocket.OPEN) ws.send(enc.encode(d))
    })
    term.onBinary((d) => {
      const ws = wsRef.current
      if (ws && ws.readyState === WebSocket.OPEN) ws.send(Uint8Array.from(d, (c) => c.charCodeAt(0)))
    })
    let debounce: number | undefined
    const ro = new ResizeObserver(() => {
      window.clearTimeout(debounce)
      debounce = window.setTimeout(fit, 80)
    })
    ro.observe(el)
    fit()
    connect()
    return () => {
      window.clearTimeout(debounce)
      ro.disconnect()
      const ws = wsRef.current
      wsRef.current = null
      ws?.close()
      term.dispose()
      termRef.current = null
      fitRef.current = null
    }
  }, [connect, fit])

  useEffect(() => {
    if (termRef.current) termRef.current.options.theme = termTheme(theme)
  }, [theme])

  // Sekme görünür olunca yeniden sığdır ve odakla.
  useEffect(() => {
    if (!active) return
    const id = window.requestAnimationFrame(() => {
      fit()
      termRef.current?.focus()
    })
    return () => window.cancelAnimationFrame(id)
  }, [active, fit])

  return (
    <div className="console-wrap" data-testid={`console-${nodeId}`} data-state={state}>
      <div className="console-host" ref={host} />
      {state === 'closed' && (
        <button type="button" className="btn btn-small console-reconnect" onClick={connect}>
          Yeniden bağlan
        </button>
      )}
    </div>
  )
}
