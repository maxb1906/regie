import { useEffect, useMemo, useRef, useState } from 'react'

export interface Series {
  label: string
  color: string
  values: (number | null)[]
}

/** Courbes temporelles simples en SVG (0–100 par défaut). */
export function LineChart({ times, series, max = 100, unit = '%', height = 180 }: { times: string[]; series: Series[]; max?: number; unit?: string; height?: number }) {
  const [hover, setHover] = useState<number | null>(null)
  const box = useRef<HTMLDivElement>(null)
  const [W, setW] = useState(640)
  useEffect(() => {
    const el = box.current
    if (!el) return
    const ro = new ResizeObserver(() => setW(Math.max(200, Math.round(el.clientWidth))))
    ro.observe(el)
    return () => ro.disconnect()
  }, [])
  const H = height
  const pad = { l: 34, r: 8, t: 10, b: 22 }
  const n = times.length
  const x = (i: number) => pad.l + (n <= 1 ? 0 : (i * (W - pad.l - pad.r)) / (n - 1))
  const y = (v: number) => pad.t + (1 - Math.min(v, max) / max) * (H - pad.t - pad.b)
  const paths = useMemo(
    () =>
      series.map((s) => {
        let d = ''
        s.values.forEach((v, i) => {
          if (v == null) return
          d += `${d && s.values[i - 1] != null ? 'L' : 'M'}${x(i).toFixed(1)},${y(v).toFixed(1)}`
        })
        return d
      }),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [series, n, max, W],
  )
  const ticks = [0, 0.25, 0.5, 0.75, 1].map((f) => f * max)
  const fmtT = (t: string) => new Date(t).toLocaleTimeString('fr-FR', { hour: '2-digit', minute: '2-digit' })
  const labelIdx = n > 1 ? [0, Math.floor(n / 2), n - 1] : [0]

  return (
    <div className="chart" ref={box}>
      <div className="chart-legend">
        {series.map((s) => (
          <span key={s.label}>
            <i style={{ background: s.color }} /> {s.label}
            {hover != null && s.values[hover] != null && (
              <strong>
                {' '}
                {Math.round(s.values[hover]!)}
                {unit}
              </strong>
            )}
          </span>
        ))}
        {hover != null && <span className="muted">{new Date(times[hover]).toLocaleString('fr-FR')}</span>}
      </div>
      <svg
        viewBox={`0 0 ${W} ${H}`}
        role="img"
        aria-label={series.map((s) => s.label).join(', ')}
        onMouseLeave={() => setHover(null)}
        onMouseMove={(e) => {
          const r = (e.currentTarget as SVGSVGElement).getBoundingClientRect()
          const px = ((e.clientX - r.left) / r.width) * W
          const i = Math.round(((px - pad.l) / (W - pad.l - pad.r)) * (n - 1))
          setHover(i >= 0 && i < n ? i : null)
        }}
      >
        {ticks.map((t) => (
          <g key={t}>
            <line x1={pad.l} x2={W - pad.r} y1={y(t)} y2={y(t)} className="chart-grid" />
            <text x={pad.l - 6} y={y(t) + 4} className="chart-axis" textAnchor="end">
              {Math.round(t)}
            </text>
          </g>
        ))}
        {n > 0 &&
          labelIdx.map((i) => (
            <text key={i} x={x(i)} y={H - 6} className="chart-axis" textAnchor={i === 0 ? 'start' : i === n - 1 ? 'end' : 'middle'}>
              {fmtT(times[i])}
            </text>
          ))}
        {paths.map((d, i) => (
          <path key={i} d={d} fill="none" stroke={series[i].color} strokeWidth={1.8} vectorEffect="non-scaling-stroke" />
        ))}
        {hover != null && <line x1={x(hover)} x2={x(hover)} y1={pad.t} y2={H - pad.b} className="chart-cursor" />}
      </svg>
    </div>
  )
}
