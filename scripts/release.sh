#!/usr/bin/env bash
# Construit les archives de publication de Régie :
#   dist/regie-<version>-linux-<arch>.tar.gz  (serveur + agents de toutes plateformes + install.sh)
# Usage : scripts/release.sh [version]     (défaut : git describe, sinon 0.0.0-dev)
# Nécessite Go et Node (npm). Fonctionne sous Linux, macOS et Git Bash (Windows).
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
ROOT="$(pwd)"
V="${1:-$(git describe --tags --always --dirty 2>/dev/null || echo 0.0.0-dev)}"
V="${V#v}"
export CGO_ENABLED=0
SRV_LD="-s -w -X github.com/maxb1906/regie/server/internal/app.Version=$V"
AGT_LD="-s -w -X github.com/maxb1906/regie/agent/internal/core.Version=$V"

echo "▸ Console web"
(cd web && { [ -d node_modules ] || npm ci; } && npm run build >/dev/null)

STAGE="$ROOT/dist/stage-$V"
mkdir -p "$STAGE/agents"
echo "▸ Agents $V"
for t in windows/amd64 windows/arm64 linux/amd64 linux/arm64 darwin/amd64 darwin/arm64; do
	os="${t%/*}"; arch="${t#*/}"; ext=""
	if [ "$os" = windows ]; then ext=".exe"; fi
	(cd agent && GOOS=$os GOARCH=$arch go build -trimpath -ldflags "$AGT_LD" -o "$STAGE/agents/regie-agent-$os-$arch$ext" ./cmd/regie-agent)
	echo "  regie-agent-$os-$arch$ext"
done
echo "$V" > "$STAGE/agents/VERSION"

for arch in amd64 arm64; do
	PKG="regie-$V-linux-$arch"
	OUT="$STAGE/$PKG"
	echo "▸ Serveur linux/$arch"
	mkdir -p "$OUT/bin" "$OUT/agents"
	(cd server && GOOS=linux GOARCH=$arch go build -trimpath -ldflags "$SRV_LD" -o "$OUT/bin/regie-server" ./cmd/regie-server)
	cp "$STAGE"/agents/* "$OUT/agents/"
	cp installer/install.sh "$OUT/install.sh"
	cp docs/installation.md docs/exploitation.md "$OUT/"
	chmod +x "$OUT/install.sh" "$OUT/bin/regie-server"
	# Modes forcés : un build sous Windows ne conserve pas le bit exécutable.
	TAR="$ROOT/dist/$PKG.tar"
	tar -C "$STAGE" --owner=0 --group=0 --mode=0755 -cf "$TAR" "$PKG/bin" "$PKG/install.sh" "$PKG/agents"
	tar -C "$STAGE" --owner=0 --group=0 --mode=0644 -rf "$TAR" "$PKG/installation.md" "$PKG/exploitation.md"
	gzip -9f "$TAR"
	echo "  dist/$PKG.tar.gz"
done
(cd dist && sha256sum regie-"$V"-*.tar.gz > "SHA256SUMS-$V")
echo "▸ Terminé : dist/ (le dossier de travail dist/stage-$V peut être supprimé)"
