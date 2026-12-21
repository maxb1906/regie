// Gestes du studio (1.7) : file d'attente, affichage immédiat, Annuler / Rétablir.
//
// - Les gestes s'exécutent un par un, dans l'ordre : deux gestes rapides ne se
//   croisent jamais sur le serveur.
// - Un geste direct s'affiche tout de suite ; Annuler et Rétablir s'affichent
//   quand leur tour vient, car ils dépendent du geste précédent.
// - Une erreur du serveur retire le geste de l'affichage (la scène revient à
//   l'état précédent) et s'affiche ; la pile n'est alors pas modifiée.
// - Un câble créé avant que son identifiant soit connu peut déjà être visé par
//   un geste en file : son identifiant provisoire est traduit au moment voulu.
import { useCallback, useRef, useState } from 'react'
import { execute } from './actions'
import { describe, emptyHistory, nextRedo, nextUndo, record, redone, undone, type History, type Op } from './history'
import { pendingId, type Pending } from './optimistic'

interface Options {
  /** Relit la scène (différé). */
  reload: () => void
  /** Nombre de lectures de la scène commencées. */
  startedCount: () => number
  /** Message à l'opérateur. */
  notify: (text: string, tone?: 'ok' | 'bad') => void
  /** Un câble a changé d'identifiant (recréé, ou créé alors qu'il était provisoire). */
  onRenamed?: (from: string, to: string) => void
}

export function useGestures({ reload, startedCount, notify, onRenamed }: Options) {
  const [pending, setPending] = useState<Pending[]>([])
  const [history, setHistory] = useState<History>(emptyHistory)
  const [queued, setQueued] = useState(0)
  const hist = useRef<History>(emptyHistory)
  const queue = useRef<Promise<void>>(Promise.resolve())
  const counter = useRef(0)
  /** Identifiant provisoire → identifiant réel. */
  const aliases = useRef(new Map<string, string>())
  const opts = useRef({ reload, startedCount, notify, onRenamed })
  opts.current = { reload, startedCount, notify, onRenamed }

  const setHist = (h: History) => {
    hist.current = h
    setHistory(h)
  }

  const resolve = (op: Op): Op => {
    if (!('id' in op) || !op.id) return op
    const real = aliases.current.get(op.id)
    return real ? { ...op, id: real } : op
  }

  const show = (n: number, op: Op) => setPending((p) => [...p, { n, op, settled: null }])
  const drop = (n: number) => setPending((p) => p.filter((x) => x.n !== n))
  const settle = (n: number, op: Op) => {
    const settled = opts.current.startedCount()
    setPending((p) => p.map((x) => (x.n === n ? { ...x, op, settled } : x)))
    opts.current.reload()
  }

  const enqueue = useCallback((task: () => Promise<void>) => {
    setQueued((q) => q + 1)
    queue.current = queue.current.then(task).catch(() => undefined).finally(() => setQueued((q) => q - 1))
  }, [])

  /** Exécute op déjà affiché sous le numéro n. Rend l'op réussi (avec l'identifiant créé), ou null. */
  const run = async (n: number, raw: Op): Promise<{ op: Op; created?: string } | null> => {
    const op = resolve(raw)
    try {
      const created = await execute(op)
      const done = created && 'id' in op ? { ...op, id: created } : op
      if (created) {
        // Identifiant sous lequel le câble était affiché : provisoire, ou celui du câble supprimé que l'on recrée.
        const shown = op.type === 'connect' && op.id ? op.id : pendingId(n)
        aliases.current.set(pendingId(n), created)
        aliases.current.set(shown, created)
        if (shown !== created) opts.current.onRenamed?.(shown, created)
      }
      settle(n, done)
      return { op: done, created }
    } catch (e) {
      drop(n)
      opts.current.notify((e as Error).message || 'Enregistrement impossible', 'bad')
      return null
    }
  }

  /** Nouveau geste : affiché tout de suite, enregistré à son tour, puis ajouté à la pile Annuler. */
  const perform = useCallback((op: Op) => {
    const n = ++counter.current
    show(n, op)
    enqueue(async () => {
      const r = await run(n, op)
      if (r) setHist(record(hist.current, r.op))
    })
  }, [enqueue])

  const step = useCallback((dir: 'undo' | 'redo') => {
    enqueue(async () => {
      const op = dir === 'undo' ? nextUndo(hist.current) : nextRedo(hist.current)
      if (!op) return
      const n = ++counter.current
      show(n, op)
      const r = await run(n, op)
      if (!r) return
      setHist(dir === 'undo' ? undone(hist.current, r.created) : redone(hist.current, r.created))
      const what = describe(dir === 'undo' ? (hist.current.redo[hist.current.redo.length - 1] ?? op) : op)
      opts.current.notify(`${dir === 'undo' ? 'Annulé' : 'Rétabli'} : ${what}`)
    })
  }, [enqueue])

  const undo = useCallback(() => step('undo'), [step])
  const redo = useCallback(() => step('redo'), [step])

  return {
    pending,
    /** Gestes en file ou en cours. */
    busy: queued > 0,
    canUndo: history.undo.length > 0,
    canRedo: history.redo.length > 0,
    undoLabel: history.undo.length ? describe(history.undo[history.undo.length - 1]) : '',
    redoLabel: history.redo.length ? describe(history.redo[history.redo.length - 1]) : '',
    perform,
    undo,
    redo,
    /** Oublie les gestes affichés que la scène relue contient déjà. */
    prune: (keep: (p: Pending) => boolean) => setPending((p) => (p.every(keep) ? p : p.filter(keep))),
  }
}
