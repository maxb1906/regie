import { Fragment, type ReactNode } from 'react'
import { parseMarkdown, type Inline } from '@/lib/markdown'

function inl(list: Inline[]): ReactNode {
  return list.map((n, i) => {
    switch (n.t) {
      case 'text':
        return <Fragment key={i}>{n.v}</Fragment>
      case 'b':
        return <strong key={i}>{inl(n.c)}</strong>
      case 'i':
        return <em key={i}>{inl(n.c)}</em>
      case 'code':
        return <code key={i}>{n.v}</code>
      case 'a':
        return n.href.startsWith('/') ? (
          <a key={i} href={n.href} className="link">
            {inl(n.c)}
          </a>
        ) : (
          <a key={i} href={n.href} className="link" target="_blank" rel="noopener noreferrer">
            {inl(n.c)}
          </a>
        )
    }
  })
}

/** Rendu du Markdown réduit de la base de connaissances (aucun HTML brut). */
export function Markdown({ source, className = '' }: { source: string; className?: string }) {
  const blocks = parseMarkdown(source)
  return (
    <div className={`md ${className}`}>
      {blocks.map((b, i) => {
        switch (b.t) {
          case 'h': {
            const H = (['h3', 'h3', 'h4', 'h5', 'h6'] as const)[b.level] ?? 'h6'
            return <H key={i}>{inl(b.c)}</H>
          }
          case 'p':
            return <p key={i}>{inl(b.c)}</p>
          case 'ul':
            return (
              <ul key={i}>
                {b.items.map((it, j) => (
                  <li key={j}>{inl(it)}</li>
                ))}
              </ul>
            )
          case 'ol':
            return (
              <ol key={i}>
                {b.items.map((it, j) => (
                  <li key={j}>{inl(it)}</li>
                ))}
              </ol>
            )
          case 'quote':
            return <blockquote key={i}>{inl(b.c)}</blockquote>
          case 'code':
            return (
              <pre key={i} className="md-code">
                {b.v}
              </pre>
            )
          case 'hr':
            return <hr key={i} />
        }
      })}
    </div>
  )
}
