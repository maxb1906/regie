#!/usr/bin/env bash
# Publie une version de Régie sur le dépôt GitHub : archives, SHA256SUMS signé
# par la clé de l'éditeur, étiquette vX.Y.Z et version GitHub. Les serveurs
# Régie la voient alors dans « Mise à jour de Régie » et peuvent l'installer.
#
#   scripts/publish.sh 1.2.0 [--prerelease] [--notes FICHIER]
#
# Prérequis : arbre Git propre sur main (ou sur la branche corrective fix/X.Y.Z
# de la version publiée), poussé ; gh connecté ; Go et Node ;
# clé privée de l'éditeur dans REGIE_RELEASE_KEY_FILE (défaut ~/.regie/release.key).
# Notes : FICHIER, sinon docs/releases/<version>.md, sinon notes générées par GitHub.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

V="${1:-}"
shift || true
V="${V#v}"
PRE=""
NOTES=""
while [ $# -gt 0 ]; do
	case "$1" in
		--prerelease) PRE="--prerelease"; shift ;;
		--notes) NOTES="${2:?}"; shift 2 ;;
		*) echo "option inconnue : $1" >&2; exit 2 ;;
	esac
done
die() { printf 'Erreur : %s\n' "$*" >&2; exit 1; }

[[ "$V" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]] || die "version attendue : X.Y.Z (ex. 1.2.0)"
KEY="${REGIE_RELEASE_KEY_FILE:-$HOME/.regie/release.key}"
[ -r "$KEY" ] || die "clé de l'éditeur introuvable ($KEY) : REGIE_RELEASE_KEY_FILE"
[ -z "$(git status --porcelain)" ] || die "arbre Git non propre : commiter d'abord"
BR="$(git rev-parse --abbrev-ref HEAD)"
[ "$BR" = main ] || [ "$BR" = "fix/$V" ] || die "publier depuis main ou fix/$V"
git fetch -q origin "$BR"
[ "$(git rev-parse HEAD)" = "$(git rev-parse "origin/$BR")" ] || die "$BR n'est pas à jour sur origin (git push)"
if git rev-parse -q --verify "refs/tags/v$V" >/dev/null; then die "l'étiquette v$V existe déjà"; fi

PUB="$(sed -n 's/^const PublisherKey = "\(.*\)"$/\1/p' server/internal/selfupdate/publisher.go)"
[ "$(cd tools && go run ./releasekey pub -key "$KEY")" = "$PUB" ] || die "la clé $KEY ne correspond pas à PublisherKey (server/internal/selfupdate/publisher.go)"

echo "▸ Construction de Régie $V"
scripts/release.sh "$V"

echo "▸ Signature de SHA256SUMS-$V"
SUMS="$(pwd)/dist/SHA256SUMS-$V"
(cd tools && go run ./releasekey sign -key "$KEY" "$SUMS" && go run ./releasekey verify -pub "$PUB" "$SUMS")

echo "▸ Étiquette v$V"
git tag -a "v$V" -m "Régie $V"
git push -q origin "v$V"

echo "▸ Version GitHub"
ARGS=(--title "Régie $V" $PRE)
if [ -z "$NOTES" ] && [ -f "docs/releases/$V.md" ]; then NOTES="docs/releases/$V.md"; fi
if [ -n "$NOTES" ]; then ARGS+=(--notes-file "$NOTES"); else ARGS+=(--generate-notes); fi
gh release create "v$V" "${ARGS[@]}" \
	"dist/regie-$V-linux-amd64.tar.gz" "dist/regie-$V-linux-arm64.tar.gz" \
	"dist/SHA256SUMS-$V" "dist/SHA256SUMS-$V.sig"
echo "▸ Publié : les serveurs Régie la proposeront à leur prochaine vérification."
