// Logique pure de la navigation par modules (sans dépendance React, testée
// avec node --test : voir modules.test.ts).

/**
 * Entrée de menu correspondant à l'adresse : celle dont le chemin est le plus
 * long préfixe de `pathname`, segment par segment. Le chemin vide (accueil)
 * ne correspond qu'à « / ». Une fiche détaillée (machines/abc) allume ainsi
 * sa page parente (machines).
 */
export function matchNav<T extends { path: string }>(items: T[], pathname: string): T | undefined {
  const segs = pathname.split('/').filter(Boolean)
  let best: T | undefined
  let bestLen = -1
  for (const it of items) {
    const p = it.path.split('/').filter(Boolean)
    if (p.length === 0) {
      if (segs.length === 0 && bestLen < 0) {
        best = it
        bestLen = 0
      }
      continue
    }
    if (p.length > segs.length || p.length <= bestLen) continue
    if (p.every((s, i) => s === segs[i])) {
      best = it
      bestLen = p.length
    }
  }
  return best
}
