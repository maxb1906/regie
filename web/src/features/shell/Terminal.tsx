import { useEffect, useRef, useState } from 'react'
import { Terminal as XTerm } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'
import type { Machine } from '@/app/registry'
import { useApi } from '@/lib/hooks'
import { dateTime, bytes } from '@/lib/format'
import { Badge, Button, Notice, Panel, Select } from '@/components/ui'

type State = 'idle' | 'connecting' | 'open' | 'closed'

const shells: Record<string, { value: string; label: string }[]> = {
  windows: [
    { value: '', label: 'PowerShell' },
    { value: 'cmd', label: 'Invite de commandes' },
    { value: 'pwsh', label: 'PowerShell 7' },
  ],
  linux: [{ value: '', label: 'Shell par défaut' }, { value: 'bash', label: 'bash' }, { value: 'sh', label: 'sh' }],
  darwin: [{ value: '', label: 'Shell par défaut' }, { value: 'zsh', label: 'zsh' }, { value: 'bash', label: 'bash' }],
}

export default function Terminal({ machine }: { machine: Machine }) {
  const host = useRef<HTMLDivElement>(null)
  const term = useRef<XTerm | null>(null)
  const ws = useRef<WebSocket | null>(null)
  const [state, setState] = useState<State>('idle')
  const [reason, setReason] = useState('')
  const [shell, setShell] = useState('')
  const sessions = useApi<any[]>(`/api/machines/${machine.id}/terminal-sessions`)

  const disconnect = () => {
    ws.current?.close()
    ws.current = null
  }

  useEffect(() => () => {
    disconnect()
    term.current?.dispose()
  }, [])

  const connect = () => {
    if (!host.current) return
    term.current?.dispose()
    const t = new XTerm({
      cursorBlink: true,
      fontFamily: "'Cascadia Mono', Consolas, 'DejaVu Sans Mono', monospace",
      fontSize: 14,
      theme: { background: '#0d1220', foreground: '#dfe5f2', cursor: '#f2a93b', selectionBackground: '#3a4670' },
      scrollback: 5000,
    })
    const fit = new FitAddon()
    t.loadAddon(fit)
    t.open(host.current)
    fit.fit()
    term.current = t
    setState('connecting')
    setReason('')
    const proto = location.protocol === 'https:' ? 'wss' : 'ws'
    const qs = new URLSearchParams({ cols: String(t.cols), rows: String(t.rows) })
    if (shell) qs.set('shell', shell)
    const sock = new WebSocket(`${proto}://${location.host}/api/machines/${machine.id}/terminal?${qs}`)
    sock.binaryType = 'arraybuffer'
    ws.current = sock
    const enc = new TextEncoder()
    sock.onopen = () => {
      setState('open')
      t.focus()
    }
    sock.onmessage = (ev) => {
      if (typeof ev.data === 'string') {
        try {
          const m = JSON.parse(ev.data)
          if (m.type === 'closed') setReason(m.reason ?? '')
        } catch {
          t.write(ev.data)
        }
        return
      }
      t.write(new Uint8Array(ev.data))
    }
    sock.onclose = (ev) => {
      setState('closed')
      if (ev.reason) setReason((r) => r || ev.reason)
      t.write('\r\n\x1b[33m— session terminée —\x1b[0m\r\n')
      sessions.reload()
    }
    t.onData((d) => sock.readyState === WebSocket.OPEN && sock.send(enc.encode(d)))
    const resize = () => {
      fit.fit()
      if (sock.readyState === WebSocket.OPEN) sock.send(JSON.stringify({ type: 'resize', cols: t.cols, rows: t.rows }))
    }
    const ro = new ResizeObserver(resize)
    ro.observe(host.current)
    sock.addEventListener('close', () => ro.disconnect())
  }

  return (
    <div className="stack">
      <div className="toolbar">
        <Select aria-label="Shell" style={{ width: 'auto' }} value={shell} onChange={(e) => setShell(e.target.value)} options={shells[machine.os] ?? shells.linux} disabled={state === 'open'} />
        {state === 'open' || state === 'connecting' ? (
          <Button icon="stop" onClick={disconnect}>
            Fermer la session
          </Button>
        ) : (
          <Button variant="primary" icon="terminal" onClick={connect} disabled={!machine.online}>
            {state === 'closed' ? 'Rouvrir une session' : 'Ouvrir une session'}
          </Button>
        )}
        {state === 'open' && <Badge tone="ok">Connecté</Badge>}
        {state === 'connecting' && <Badge tone="info">Connexion…</Badge>}
        <span className="muted small">La session s’exécute avec les droits du service de l’agent (SYSTEM / root) et est journalisée.</span>
      </div>
      {!machine.online && <Notice tone="warn">La machine est hors ligne : le terminal sera disponible à sa reconnexion.</Notice>}
      {reason && <Notice tone="info">{reason}</Notice>}
      <div className="term" ref={host} style={{ display: state === 'idle' ? 'none' : undefined }} />
      <Panel flush title="Sessions précédentes">
        <table className="table table-dense">
          <thead>
            <tr>
              <th>Opérateur</th>
              <th>Début</th>
              <th>Fin</th>
              <th>Volume</th>
            </tr>
          </thead>
          <tbody>
            {(sessions.data ?? []).map((s) => (
              <tr key={s.id}>
                <td>{s.username}</td>
                <td>{dateTime(s.started_at)}</td>
                <td>{s.ended_at ? dateTime(s.ended_at) : <Badge tone="info">En cours</Badge>}</td>
                <td className="muted">
                  {bytes(s.bytes_in)} envoyés, {bytes(s.bytes_out)} reçus
                </td>
              </tr>
            ))}
            {sessions.data?.length === 0 && (
              <tr>
                <td colSpan={4} className="table-empty">
                  Aucune session.
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </Panel>
    </div>
  )
}
