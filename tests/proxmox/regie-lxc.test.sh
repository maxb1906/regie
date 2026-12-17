#!/usr/bin/env bash
# Essais de installer/proxmox/regie-lxc.sh sans Proxmox : les commandes du nœud
# (pct, pveam, pvesm, pvesh, pveversion, ip, id, dpkg) sont simulées, et une
# fausse version est signée par une clé de test substituée à celle de l'éditeur.
#
#   bash tests/proxmox/regie-lxc.test.sh        (Linux ou Git Bash ; openssl 3 requis)
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
W="$(mktemp -d)"
trap 'rm -rf "$W"' EXIT
PASS=0; FAIL=0
ok()  { PASS=$((PASS+1)); printf '  ok   %s\n' "$1"; }
ko()  { FAIL=$((FAIL+1)); printf '  ÉCHEC %s\n' "$1"; [ -z "${2:-}" ] || printf '%s\n' "$2" | sed 's/^/       /'; }

# ---------------------------------------------------------------- fausse version signée
V=9.9.9
REL="$W/release"; mkdir -p "$REL" "$W/pkg/regie-$V-linux-amd64"
echo 'echo install' > "$W/pkg/regie-$V-linux-amd64/install.sh"
tar -C "$W/pkg" -czf "$REL/regie-$V-linux-amd64.tar.gz" "regie-$V-linux-amd64"
(cd "$REL" && sha256sum "regie-$V-linux-amd64.tar.gz" > "SHA256SUMS-$V")
openssl genpkey -algorithm ed25519 -out "$W/test.key" 2>/dev/null
openssl pkeyutl -sign -inkey "$W/test.key" -rawin -in "$REL/SHA256SUMS-$V" -out "$W/sig.bin"
base64 -w0 "$W/sig.bin" > "$REL/SHA256SUMS-$V.sig"
TESTPUB="$(openssl pkey -in "$W/test.key" -pubout -outform DER | tail -c 32 | base64 -w0)"
SCRIPT="$W/regie-lxc.sh"
grep -q '^PUBLISHER_KEY=' "$ROOT/installer/proxmox/regie-lxc.sh" || { echo "PUBLISHER_KEY absent du script"; exit 1; }
sed "s#^PUBLISHER_KEY=.*#PUBLISHER_KEY=\"$TESTPUB\"#" "$ROOT/installer/proxmox/regie-lxc.sh" > "$SCRIPT"

# ---------------------------------------------------------------- nœud simulé
M="$W/bin"; mkdir -p "$M"
printf "MemTotal:       32768000 kB\nMemFree:         2000000 kB\nMemAvailable:   16384000 kB\n" > "$W/meminfo"
LOG="$W/calls.log"
mock() { printf '#!/usr/bin/env bash\n%s\n' "$2" > "$M/$1"; chmod +x "$M/$1"; }
mock id         'if [ "${1:-}" = -u ]; then echo "${MOCK_UID:-0}"; else command id "$@"; fi'
mock dpkg       'echo amd64'
mock nproc      'echo 8'
mock ip         'if [ "$1 $2 $3" = "link show vmbr0" ]; then exit 0; fi; exit 1'
mock pveversion 'echo "pve-manager/${MOCK_PVE:-9.2.5}/0123abcd (running kernel: 6.14.8-2-pve)"'
mock pvesh      'echo "pvesh $*" >> '"$LOG"'
case "$*" in
  "get /cluster/nextid") echo 105 ;;
  "get /cluster/nextid --vmid 100") echo "VM 100 already exists" >&2; exit 1 ;;
  "get /cluster/nextid --vmid "*) echo "${4}" ;;
  *) exit 1 ;;
esac'
mock pvesm      'case "$*" in
  "status --content rootdir") printf "Name Type Status Total Used Available %%\nlocal-lvm lvmthin active 471859200 10485760 461373440 2.22%%\nbackup-nfs nfs inactive 0 0 0 0%%\n" ;;
  "status --content vztmpl") printf "Name Type Status Total Used Available %%\nlocal dir active 98497780 13240216 80208016 13.44%%\n" ;;
  *) exit 1 ;;
esac'
mock pveam      'echo "pveam $*" >> '"$LOG"'
case "$1" in
  list) echo "NAME SIZE"; [ -z "${MOCK_TPL:-}" ] || echo "local:vztmpl/$MOCK_TPL 120.00MB" ;;
  update) echo "update successful" ;;
  available) printf "system          debian-12-standard_12.12-1_amd64.tar.zst\nsystem          debian-13-standard_13.1-1_amd64.tar.zst\nsystem          debian-13-standard_13.1-2_amd64.tar.zst\nsystem          ubuntu-24.04-standard_24.04-2_amd64.tar.zst\n" ;;
  download) exit 0 ;;
esac'
mock pct        'echo "pct $*" >> '"$LOG"'
case "$1" in
  create|start|set) exit 0 ;;
  push) cp "$3" '"$W"'/pushed.tar.gz ;;
  exec)
    shift 3
    case "$*" in
      "ip -4 -o addr show dev eth0 scope global") echo "2: eth0    inet 192.168.1.77/24 metric 1024 brd 192.168.1.255 scope global dynamic eth0" ;;
      *getent*) exit 0 ;;
      *apt-get*) exit 0 ;;
      *install.sh*) echo "INSTALL ${*: -3}"; exit "${MOCK_INSTALL_RC:-0}" ;;
    esac ;;
esac'

run() { # run [VAR=val…] -- args… : lance le script, sortie dans $OUT, code dans $RC
	local envs=()
	while [ "$1" != -- ]; do envs+=("$1"); shift; done; shift
	: > "$LOG"
	set +e
	OUT="$(env PATH="$M:$PATH" REGIE_LXC_MEMINFO="$W/meminfo" "${envs[@]}" bash "$SCRIPT" "$@" 2>&1)"; RC=$?
	set -e
}
has()  { grep -qF -- "$2" <<<"$1"; }
expect_ok()   { if [ "$RC" -eq 0 ]; then ok "$1"; else ko "$1 (code $RC)" "$OUT"; fi; }
expect_fail() { if [ "$RC" -ne 0 ] && has "$OUT" "$2"; then ok "$1"; else ko "$1 (code $RC, « $2 » attendu)" "$OUT"; fi; }

echo "▸ regie-lxc.sh"

run -- --help
if [ "$RC" -eq 0 ] && has "$OUT" "--memory MO"; then ok "aide"; else ko "aide" "$OUT"; fi

run -- --yes --from "$REL"
expect_ok "installation par défaut (--yes)"
CREATE="$(grep '^pct create' "$LOG" || true)"
for want in "pct create 105 local:vztmpl/debian-13-standard_13.1-2_amd64.tar.zst" "--cores 2" "--memory 4096" "--swap 512" \
	"--rootfs local-lvm:40" "--unprivileged 1" "--features nesting=1" "--onboot 1" "name=eth0,bridge=vmbr0,ip=dhcp" "--timezone host"; do
	if has "$CREATE" "$want"; then ok "pct create : $want"; else ko "pct create : $want" "$CREATE"; fi
done
if grep -q '^pveam download local debian-13-standard_13.1-2_amd64.tar.zst' "$LOG"; then ok "modèle Debian 13 le plus récent téléchargé"; else ko "téléchargement du modèle" "$(cat "$LOG")"; fi
if has "$OUT" "INSTALL regie-$V-linux-amd64 --hostname 192.168.1.77"; then ok "install.sh lancé avec l'IP du conteneur"; else ko "arguments de install.sh" "$OUT"; fi
if cmp -s "$W/pushed.tar.gz" "$REL/regie-$V-linux-amd64.tar.gz"; then ok "archive vérifiée copiée dans le conteneur"; else ko "archive copiée"; fi
if has "$OUT" "réservez 192.168.1.77"; then ok "conseil de réservation DHCP"; else ko "conseil DHCP" "$OUT"; fi
if grep -q "pct exec 105 -- env -i .*LANG=C.UTF-8" "$LOG"; then ok "commandes du conteneur en locale C.UTF-8"; else ko "locale" "$(cat "$LOG")"; fi

run MOCK_TPL=debian-13-standard_13.1-2_amd64.tar.zst -- --yes --from "$REL" --ctid 120 --hostname rmm --cores 4 --memory 8192 --disk 60 \
	--ip 192.168.1.30/24 --gateway 192.168.1.1 --dns 192.168.1.2 --vlan 20 --console-name regie.maison.lan --no-rustdesk
expect_ok "installation avec options"
CREATE="$(grep '^pct create' "$LOG" || true)"
for want in "pct create 120 " "--hostname rmm" "--cores 4" "--memory 8192" "--rootfs local-lvm:60" \
	"ip=192.168.1.30/24,gw=192.168.1.1,tag=20" "--nameserver 192.168.1.2"; do
	if has "$CREATE" "$want"; then ok "pct create : $want"; else ko "pct create : $want" "$CREATE"; fi
done
if grep -q '^pveam download' "$LOG"; then ko "modèle déjà présent retéléchargé"; else ok "modèle déjà présent réutilisé"; fi
if has "$OUT" "--hostname regie.maison.lan --no-rustdesk"; then ok "nom de console et --no-rustdesk transmis"; else ko "options de install.sh" "$OUT"; fi

echo "▸ refus"
run MOCK_UID=1000 -- --yes --from "$REL";            expect_fail "pas root" "en root"
run MOCK_PVE=8.2.4 -- --yes --from "$REL";           expect_fail "Proxmox VE 8.2" "8.4 ou plus récent"
run MOCK_PVE=8.4.1 -- --yes --from "$REL";           expect_ok   "Proxmox VE 8.4 accepté"
run -- --yes --from "$REL" --memory 1024;            expect_fail "RAM sous le minimum" "minimum 2048"
run -- --yes --from "$REL" --memory 99999999;        expect_fail "RAM au-delà du total du nœud" "le nœud n'a que 32000 Mo"
run -- --yes --from "$REL" --memory 20000;           expect_fail "RAM au-delà du disponible sans --force" "disponibles en ce moment"
run -- --yes --from "$REL" --memory 20000 --force;   expect_ok   "RAM au-delà du disponible avec --force"
run -- --yes --from "$REL" --memory 3072;            expect_fail "RAM sous le conseillé sans --force" "--force"
run -- --yes --from "$REL" --memory 3072 --force;    expect_ok   "RAM sous le conseillé avec --force"
run -- --yes --from "$REL" --cores 0;                expect_fail "0 vCPU" "minimum 1"
run -- --yes --from "$REL" --cores 64;               expect_fail "vCPU au-delà du nœud" "n'a que 8"
run -- --yes --from "$REL" --disk 10;                expect_fail "disque sous le minimum" "minimum 20"
run -- --yes --from "$REL" --disk 600;               expect_fail "disque au-delà de l'espace libre" "Go libres sur local-lvm"
run -- --yes --from "$REL" --storage backup-nfs;     expect_fail "stockage inactif" "absent, inactif"
run -- --yes --from "$REL" --ctid 100;               expect_fail "numéro déjà utilisé" "déjà utilisé"
run -- --yes --from "$REL" --bridge vmbr9;           expect_fail "pont inconnu" "vmbr9 introuvable"
run -- --yes --from "$REL" --ip 192.168.1.30/24;     expect_fail "IP fixe sans passerelle" "passerelle invalide"
run -- --yes --from "$REL" --ip 192.168.1.300/24 --gateway 192.168.1.1; expect_fail "IP invalide" "adresse invalide"
run -- --yes --from "$REL" --vlan 5000;              expect_fail "VLAN invalide" "VLAN invalide"
if [ "$(grep -c '^pct create' "$LOG")" = 0 ]; then ok "aucun conteneur créé après un refus"; else ko "conteneur créé malgré un refus"; fi
run -- --from "$REL" </dev/null;                     expect_fail "sans terminal ni --yes" "--yes"

echo "▸ version signée"
BAD="$W/bad"; cp -r "$REL" "$BAD"
printf 'x' >> "$BAD/regie-$V-linux-amd64.tar.gz"
run -- --yes --from "$BAD";                          expect_fail "archive modifiée" "empreinte"
cp "$REL/regie-$V-linux-amd64.tar.gz" "$BAD/"
sed -i 's/^\(.\)/0\1/' "$BAD/SHA256SUMS-$V"
run -- --yes --from "$BAD";                          expect_fail "SHA256SUMS modifié" "signature de l'éditeur invalide"
if grep -q '^pct create' "$LOG"; then ko "conteneur créé avec une archive refusée"; else ok "rien créé avec une archive refusée"; fi
cp "$REL/SHA256SUMS-$V" "$BAD/"
openssl genpkey -algorithm ed25519 -out "$W/other.key" 2>/dev/null
openssl pkeyutl -sign -inkey "$W/other.key" -rawin -in "$BAD/SHA256SUMS-$V" -out "$W/sig2.bin"
base64 -w0 "$W/sig2.bin" > "$BAD/SHA256SUMS-$V.sig"
run -- --yes --from "$BAD";                          expect_fail "signée par une autre clé" "signature de l'éditeur invalide"
run -- --yes --from "$REL" --version 1.0.0;          expect_fail "version absente du dossier" "fichier manquant"

echo "▸ échec de l'installation"
run MOCK_INSTALL_RC=1 -- --yes --from "$REL";        expect_fail "install.sh en échec" "pct destroy 105"

printf '\n%d réussis, %d échoués\n' "$PASS" "$FAIL"
[ "$FAIL" -eq 0 ]
