import { useMemo, useState, type ReactNode } from 'react'
import { Icon } from './Icon'

export interface Column<T> {
  key: string
  label: ReactNode
  render?: (row: T) => ReactNode
  /** Valeur utilisée pour le tri côté client (défaut : row[key]). */
  value?: (row: T) => string | number | boolean | null | undefined
  sortable?: boolean
  align?: 'left' | 'right'
  width?: string
  className?: string
}

export type Sort = { key: string; dir: 'asc' | 'desc' }

export function DataTable<T>({
  rows,
  columns,
  rowKey,
  onRowClick,
  empty = 'Aucun élément.',
  sort,
  onSort,
  clientSort = true,
  selectable,
  selected,
  onSelect,
  dense,
  activeKey,
}: {
  rows: T[]
  columns: Column<T>[]
  rowKey: (row: T) => string
  onRowClick?: (row: T) => void
  empty?: ReactNode
  sort?: Sort
  onSort?: (s: Sort) => void
  clientSort?: boolean
  selectable?: boolean
  selected?: Set<string>
  onSelect?: (s: Set<string>) => void
  dense?: boolean
  /** Ligne ouverte dans le tiroir latéral (1.5.1). */
  activeKey?: string | null
}) {
  const [localSort, setLocalSort] = useState<Sort | undefined>(undefined)
  const current = sort ?? localSort
  const setSort = (s: Sort) => (onSort ? onSort(s) : setLocalSort(s))

  const sorted = useMemo(() => {
    if (!clientSort || !current || onSort) return rows
    const col = columns.find((c) => c.key === current.key)
    if (!col) return rows
    const get = col.value ?? ((r: T) => (r as any)[col.key])
    const out = [...rows].sort((a, b) => {
      const x = get(a)
      const y = get(b)
      if (x == null && y == null) return 0
      if (x == null) return 1
      if (y == null) return -1
      if (typeof x === 'number' && typeof y === 'number') return x - y
      return String(x).localeCompare(String(y), 'fr', { numeric: true, sensitivity: 'base' })
    })
    return current.dir === 'desc' ? out.reverse() : out
  }, [rows, columns, current, clientSort, onSort])

  const allKeys = rows.map(rowKey)
  const allSelected = selectable && allKeys.length > 0 && allKeys.every((k) => selected?.has(k))

  return (
    <div className="table-wrap">
      <table className={`table ${dense ? 'table-dense' : ''} ${onRowClick ? 'table-click' : ''}`}>
        <thead>
          <tr>
            {selectable && (
              <th className="col-check">
                <input
                  type="checkbox"
                  aria-label="Tout sélectionner"
                  checked={!!allSelected}
                  onChange={(e) => onSelect?.(e.target.checked ? new Set(allKeys) : new Set())}
                />
              </th>
            )}
            {columns.map((c) => {
              const active = current?.key === c.key
              return (
                <th key={c.key} style={{ width: c.width, textAlign: c.align }} className={c.className}>
                  {c.sortable ? (
                    <button
                      className={`th-sort ${active ? 'active' : ''}`}
                      onClick={() => setSort({ key: c.key, dir: active && current?.dir === 'asc' ? 'desc' : 'asc' })}
                    >
                      {c.label}
                      <span className={`sort-arrow ${active ? current?.dir : ''}`} aria-hidden>
                        ▴
                      </span>
                    </button>
                  ) : (
                    c.label
                  )}
                </th>
              )
            })}
          </tr>
        </thead>
        <tbody>
          {sorted.length === 0 && (
            <tr>
              <td colSpan={columns.length + (selectable ? 1 : 0)} className="table-empty">
                {empty}
              </td>
            </tr>
          )}
          {sorted.map((row) => {
            const k = rowKey(row)
            return (
              <tr
                key={k}
                onClick={onRowClick ? () => onRowClick(row) : undefined}
                className={[selected?.has(k) ? 'selected' : '', activeKey === k ? 'active' : ''].join(' ').trim() || undefined}
                aria-current={activeKey === k ? 'true' : undefined}
                tabIndex={onRowClick ? 0 : undefined}
                onKeyDown={onRowClick ? (e) => e.key === 'Enter' && onRowClick(row) : undefined}
              >
                {selectable && (
                  <td className="col-check" onClick={(e) => e.stopPropagation()}>
                    <input
                      type="checkbox"
                      aria-label="Sélectionner"
                      checked={!!selected?.has(k)}
                      onChange={(e) => {
                        const s = new Set(selected)
                        if (e.target.checked) s.add(k)
                        else s.delete(k)
                        onSelect?.(s)
                      }}
                    />
                  </td>
                )}
                {columns.map((c) => (
                  <td key={c.key} style={{ textAlign: c.align }} className={c.className}>
                    {c.render ? c.render(row) : ((row as any)[c.key] ?? '—')}
                  </td>
                ))}
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}

export function Pager({ page, perPage, total, onPage }: { page: number; perPage: number; total: number; onPage: (p: number) => void }) {
  const pages = Math.max(1, Math.ceil(total / perPage))
  if (total <= perPage) return <div className="pager muted">{total.toLocaleString('fr-FR')} élément(s)</div>
  return (
    <div className="pager">
      <span className="muted">
        {((page - 1) * perPage + 1).toLocaleString('fr-FR')}–{Math.min(total, page * perPage).toLocaleString('fr-FR')} sur {total.toLocaleString('fr-FR')}
      </span>
      <div className="pager-btns">
        <button className="icon-btn" disabled={page <= 1} onClick={() => onPage(page - 1)} aria-label="Page précédente">
          <Icon name="chevron" size={16} className="flip" />
        </button>
        <span>
          {page} / {pages}
        </span>
        <button className="icon-btn" disabled={page >= pages} onClick={() => onPage(page + 1)} aria-label="Page suivante">
          <Icon name="chevron" size={16} />
        </button>
      </div>
    </div>
  )
}
