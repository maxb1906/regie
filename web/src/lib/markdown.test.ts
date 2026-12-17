// node --test web/src/lib/markdown.test.ts
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { parseInline, parseMarkdown, safeHref } from './markdown.ts'

test('le HTML reste du texte', () => {
  const b = parseMarkdown('<script>alert(1)</script>')
  assert.deepEqual(b, [{ t: 'p', c: [{ t: 'text', v: '<script>alert(1)</script>' }] }])
})

test('liens javascript: refusés, http et chemins gardés', () => {
  assert.equal(safeHref('javascript:alert(1)'), null)
  assert.equal(safeHref(' JavaScript:alert(1)'), null)
  assert.equal(safeHref('//evil.example/x'), null)
  assert.equal(safeHref('data:text/html,x'), null)
  assert.equal(safeHref('https://exemple.be/doc'), 'https://exemple.be/doc')
  assert.equal(safeHref('/tickets/1'), '/tickets/1')
  assert.deepEqual(parseInline('[clic](javascript:alert(1))'), [{ t: 'text', v: 'clic' }, { t: 'text', v: ')' }])
  assert.deepEqual(parseInline('[doc](https://a.be)'), [{ t: 'a', href: 'https://a.be', c: [{ t: 'text', v: 'doc' }] }])
})

test('titres, listes, code, gras', () => {
  const b = parseMarkdown('## Solution\n\n1. Ouvrir **le capot**\n2. Retirer\n\n```\nipconfig /renew\n```\n- a\n- b')
  assert.equal(b[0].t, 'h')
  assert.deepEqual(b[1], { t: 'ol', items: [[{ t: 'text', v: 'Ouvrir ' }, { t: 'b', c: [{ t: 'text', v: 'le capot' }] }], [{ t: 'text', v: 'Retirer' }]] })
  assert.deepEqual(b[2], { t: 'code', v: 'ipconfig /renew' })
  assert.equal(b[3].t, 'ul')
})

test('soulignés dans un nom de fichier', () => {
  assert.deepEqual(parseInline('fichier nom_de_fichier.txt'), [{ t: 'text', v: 'fichier nom_de_fichier.txt' }])
})

test('adresse nue devenue lien, sans la ponctuation finale', () => {
  assert.deepEqual(parseInline('voir https://a.be/x.'), [{ t: 'text', v: 'voir ' }, { t: 'a', href: 'https://a.be/x', c: [{ t: 'text', v: 'https://a.be/x' }] }, { t: 'text', v: '.' }])
})
