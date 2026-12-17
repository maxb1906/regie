#!/usr/bin/env bash
# Régie sur Proxmox VE : crée un conteneur LXC Debian 13 dimensionné pour Régie,
# puis y installe la dernière version publiée (archive signée par l'éditeur).
#
#   bash -c "$(curl -fsSL https://raw.githubusercontent.com/maxb1906/regie/main/installer/proxmox/regie-lxc.sh)"
#
# À lancer en root dans le shell d'un nœud Proxmox VE 8.4 ou plus récent (amd64).
# Sans option : menus « paramètres par défaut » ou « paramètres avancés ».
# Avec --yes : aucun menu, les options ci-dessous complètent les valeurs par défaut.
set -euo pipefail

REPO="maxb1906/regie"
# Clé publique de l'éditeur : identique à server/internal/selfupdate/publisher.go
# (vérifié par un test). Toute archive dont SHA256SUMS n'est pas signé par la clé
# privée correspondante est refusée.
PUBLISHER_KEY="QF/5t7a7B/zBTeWm11Q9Gf+Uoi7AprP6DVKvHnbYf8U="

# Besoins de Régie (docs/installation.md, ≈ 500 machines) et plancher en dessous
# duquel le conteneur n'est pas créé (Debian 13 + PostgreSQL + nginx + Régie).
REC_CPU=2;  MIN_CPU=1
REC_RAM=4096; MIN_RAM=2048   # Mo
REC_DISK=40; MIN_DISK=20     # Go
SWAP=512                     # Mo

CTID=""
CT_NAME="regie"
CPU=$REC_CPU
RAM=$REC_RAM
DISK=$REC_DISK
STORAGE=""
TPL_STORAGE=""
BRIDGE="vmbr0"
IPCFG="dhcp"
GATEWAY=""
DNS=""
VLAN=""
CONSOLE_NAME=""
VERSION="latest"
FROM_DIR=""
WITH_RUSTDESK=1
ASSUME_YES=0
FORCE=0

BOLD=$'\033[1m'; YEL=$'\033[1;33m'; RED=$'\033[1;31m'; GRN=$'\033[1;32m'; RST=$'\033[0m'
say()  { printf '\n%s▸%s %s\n' "$YEL" "$RST" "$*"; }
info() { printf '  %s\n' "$*"; }
warn() { printf '  %sAttention :%s %s\n' "$YEL" "$RST" "$*"; }
die()  { printf '\n%sErreur :%s %s\n' "$RED" "$RST" "$*" >&2; exit 1; }

usage() {
	cat <<EOF
Régie sur Proxmox VE : crée un conteneur LXC Debian 13 et y installe Régie.

  bash -c "\$(curl -fsSL https://raw.githubusercontent.com/$REPO/main/installer/proxmox/regie-lxc.sh)"
  bash -c "\$(curl -fsSL …/regie-lxc.sh)" _ --yes --ip 192.168.1.30/24 --gateway 192.168.1.1

À lancer en root dans le shell d'un nœud Proxmox VE 8.4 ou plus récent (amd64).

Options (avec --yes, ou pour préremplir les menus) :
  --yes                  pas de menu : valeurs par défaut + options données
  --ctid N               numéro du conteneur (défaut : prochain libre du cluster)
  --hostname NOM         nom du conteneur (défaut $CT_NAME)
  --cores N              vCPU (défaut $REC_CPU, minimum $MIN_CPU)
  --memory MO            RAM en Mo (défaut $REC_RAM, minimum $MIN_RAM)
  --disk GO              disque en Go (défaut $REC_DISK, minimum $MIN_DISK)
  --storage NOM          stockage du disque (défaut : local-lvm, sinon le premier possible)
  --template-storage NOM stockage du modèle Debian 13 (défaut : local, sinon le premier possible)
  --bridge NOM           pont réseau (défaut $BRIDGE)
  --ip dhcp|IP/CIDR      adresse du conteneur (défaut dhcp ; ex. 192.168.1.30/24)
  --gateway IP           passerelle (obligatoire avec une IP fixe)
  --dns IP               serveur DNS (défaut : celui du nœud)
  --vlan N               étiquette VLAN
  --console-name NOM     nom DNS ou IP de la console et de la passerelle agents
                         (défaut : l'adresse IP du conteneur)
  --version X.Y.Z        version de Régie (défaut : la dernière publiée)
  --from DOSSIER         archive, SHA256SUMS et .sig déjà téléchargés (hors ligne)
  --no-rustdesk          ne pas installer le serveur RustDesk (prise en main)
  --force                créer même sous les valeurs conseillées (jamais sous le minimum)
EOF
	exit 0
}

while [ $# -gt 0 ]; do
	case "$1" in
		--yes|-y) ASSUME_YES=1; shift ;;
		--ctid) CTID="${2:?}"; shift 2 ;;
		--hostname) CT_NAME="${2:?}"; shift 2 ;;
		--cores) CPU="${2:?}"; shift 2 ;;
		--memory) RAM="${2:?}"; shift 2 ;;
		--disk) DISK="${2:?}"; shift 2 ;;
		--storage) STORAGE="${2:?}"; shift 2 ;;
		--template-storage) TPL_STORAGE="${2:?}"; shift 2 ;;
		--bridge) BRIDGE="${2:?}"; shift 2 ;;
		--ip) IPCFG="${2:?}"; shift 2 ;;
		--gateway) GATEWAY="${2:?}"; shift 2 ;;
		--dns) DNS="${2:?}"; shift 2 ;;
		--vlan) VLAN="${2:?}"; shift 2 ;;
		--console-name) CONSOLE_NAME="${2:?}"; shift 2 ;;
		--version) VERSION="${2:?}"; VERSION="${VERSION#v}"; shift 2 ;;
		--from) FROM_DIR="${2:?}"; shift 2 ;;
		--no-rustdesk) WITH_RUSTDESK=0; shift ;;
		--force) FORCE=1; shift ;;
		-h|--help) usage ;;
		*) die "option inconnue : $1 (voir --help)" ;;
	esac
done

TMP="$(mktemp -d)"
CREATED=""
cleanup() {
	local rc=$?
	rm -rf "$TMP"
	if [ "$rc" -ne 0 ] && [ -n "$CREATED" ]; then
		printf '\n  Le conteneur %s est conservé pour diagnostic. Pour le supprimer : pct stop %s; pct destroy %s --purge\n' "$CREATED" "$CREATED" "$CREATED" >&2
	fi
}
trap cleanup EXIT

# ------------------------------------------------------------------ nœud Proxmox
is_uint() { [[ "$1" =~ ^[0-9]+$ ]]; }
is_ipv4() {
	[[ "$1" =~ ^([0-9]{1,3})\.([0-9]{1,3})\.([0-9]{1,3})\.([0-9]{1,3})$ ]] || return 1
	local o; for o in "${BASH_REMATCH[@]:1}"; do [ "$o" -le 255 ] || return 1; done
}

check_node() {
	[ "$(id -u)" -eq 0 ] || die "à lancer en root dans le shell d'un nœud Proxmox VE."
	local c
	for c in pct pveam pvesm pvesh pveversion; do
		command -v "$c" >/dev/null || die "commande $c introuvable : ce script se lance sur un nœud Proxmox VE, pas dans une VM ni un conteneur."
	done
	for c in curl openssl sha256sum base64 awk; do
		command -v "$c" >/dev/null || die "commande $c introuvable sur le nœud (apt install $c)."
	done
	local pv major minor
	pv="$(pveversion | sed -n 's#^pve-manager/\([0-9]*\)\.\([0-9]*\).*#\1 \2#p' | head -1)"
	read -r major minor <<<"$pv" || true
	is_uint "${major:-}" || die "version de Proxmox VE illisible ($(pveversion | head -1))."
	if [ "$major" -lt 8 ] || { [ "$major" -eq 8 ] && [ "${minor:-0}" -lt 4 ]; }; then
		die "Proxmox VE $major.${minor:-0} : Debian 13 demande Proxmox VE 8.4 ou plus récent (mettre le nœud à jour)."
	fi
	PVE_VERSION="$major.$minor"
	local arch
	arch="$(dpkg --print-architecture 2>/dev/null || uname -m)"
	case "$arch" in amd64|x86_64) ;; *) die "architecture $arch non prise en charge (amd64 seulement)." ;; esac
}

# Nombre de processeurs du nœud.
# Mémoire du nœud en Mo (REGIE_LXC_MEMINFO : autre fichier, pour les essais).
MEMINFO="${REGIE_LXC_MEMINFO:-/proc/meminfo}"
node_mem_avail() { awk '/^MemAvailable:/ {a=$2} /^MemFree:/ {f=$2} END {print int((a ? a : f)/1024)}' "$MEMINFO"; }
node_mem_total() { awk '/^MemTotal:/ {print int($2/1024)}' "$MEMINFO"; }
node_cpus() { nproc 2>/dev/null || grep -c ^processor /proc/cpuinfo; }

# Stockages actifs acceptant un contenu (rootdir ou vztmpl) : « nom espace_libre_Go ».
storages_for() {
	pvesm status --content "$1" 2>/dev/null | awk 'NR>1 && $3=="active" {printf "%s %d\n", $1, $6/1048576}'
}
storage_free_gb() { storages_for "$2" | awk -v s="$1" '$1==s {print $2}'; }

default_storages() {
	if [ -z "$STORAGE" ]; then
		if storages_for rootdir | awk '{print $1}' | grep -qx local-lvm; then STORAGE=local-lvm
		else STORAGE="$(storages_for rootdir | head -1 | awk '{print $1}')"; fi
	fi
	if [ -z "$TPL_STORAGE" ]; then
		if storages_for vztmpl | awk '{print $1}' | grep -qx local; then TPL_STORAGE=local
		else TPL_STORAGE="$(storages_for vztmpl | head -1 | awk '{print $1}')"; fi
	fi
	[ -n "$STORAGE" ] || die "aucun stockage actif n'accepte les conteneurs (contenu « Container ») sur ce nœud."
	[ -n "$TPL_STORAGE" ] || die "aucun stockage actif n'accepte les modèles (contenu « Container template ») sur ce nœud."
}

next_ctid() { pvesh get /cluster/nextid 2>/dev/null; }

# ------------------------------------------------------------------ contrôles
ERRORS=()
WARNINGS=()
validate() {
	ERRORS=(); WARNINGS=()
	local mem_avail mem_total cpus free
	if [ -z "$CTID" ]; then CTID="$(next_ctid)"; fi
	if ! is_uint "$CTID" || [ "$CTID" -lt 100 ]; then
		ERRORS+=("numéro de conteneur invalide : $CTID (100 ou plus)")
	elif ! pvesh get /cluster/nextid --vmid "$CTID" >/dev/null 2>&1; then
		ERRORS+=("le numéro $CTID est déjà utilisé dans le cluster")
	fi
	[[ "$CT_NAME" =~ ^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$ ]] || ERRORS+=("nom de conteneur invalide : $CT_NAME (lettres, chiffres, tirets)")

	cpus="$(node_cpus)"
	if ! is_uint "$CPU" || [ "$CPU" -lt "$MIN_CPU" ]; then ERRORS+=("vCPU : $CPU (minimum $MIN_CPU)")
	elif [ "$CPU" -gt "$cpus" ]; then ERRORS+=("vCPU : $CPU, mais le nœud n'a que $cpus processeurs")
	elif [ "$CPU" -lt "$REC_CPU" ]; then WARNINGS+=("vCPU : $CPU, $REC_CPU conseillés pour ≈ 500 machines"); fi

	mem_avail="$(node_mem_avail)"
	mem_total="$(node_mem_total)"
	is_uint "$mem_avail" && is_uint "$mem_total" || die "mémoire du nœud illisible ($MEMINFO)."
	if ! is_uint "$RAM" || [ "$RAM" -lt "$MIN_RAM" ]; then ERRORS+=("RAM : $RAM Mo (minimum $MIN_RAM Mo)")
	elif [ "$RAM" -gt "$mem_total" ]; then ERRORS+=("RAM : $RAM Mo demandés, le nœud n'a que $mem_total Mo")
	else
		[ "$RAM" -ge "$REC_RAM" ] || WARNINGS+=("RAM : $RAM Mo, $REC_RAM Mo conseillés")
		[ "$RAM" -le "$mem_avail" ] || WARNINGS+=("RAM : $RAM Mo demandés, $mem_avail Mo disponibles en ce moment sur le nœud")
	fi

	if [ -z "$(storages_for rootdir | awk -v s="$STORAGE" '$1==s')" ]; then
		ERRORS+=("stockage $STORAGE absent, inactif ou n'acceptant pas les conteneurs")
	elif ! is_uint "$DISK" || [ "$DISK" -lt "$MIN_DISK" ]; then ERRORS+=("disque : $DISK Go (minimum $MIN_DISK Go)")
	else
		free="$(storage_free_gb "$STORAGE" rootdir)"
		if [ "$DISK" -gt "${free:-0}" ]; then ERRORS+=("disque : $DISK Go demandés, ${free:-0} Go libres sur $STORAGE")
		elif [ "$DISK" -lt "$REC_DISK" ]; then WARNINGS+=("disque : $DISK Go, $REC_DISK Go conseillés (+ taille des paquets du catalogue)"); fi
	fi
	[ -n "$(storages_for vztmpl | awk -v s="$TPL_STORAGE" '$1==s')" ] || ERRORS+=("stockage de modèles $TPL_STORAGE absent, inactif ou n'acceptant pas les modèles")

	ip link show "$BRIDGE" >/dev/null 2>&1 || ERRORS+=("pont réseau $BRIDGE introuvable sur ce nœud")
	if [ "$IPCFG" != dhcp ]; then
		local addr="${IPCFG%%/*}" prefix="${IPCFG#*/}"
		if [[ "$IPCFG" == */* ]] && is_ipv4 "$addr" && is_uint "$prefix" && [ "$prefix" -ge 8 ] && [ "$prefix" -le 32 ]; then
			is_ipv4 "$GATEWAY" || ERRORS+=("passerelle invalide ou absente : « $GATEWAY » (obligatoire avec une IP fixe)")
		else
			ERRORS+=("adresse invalide : $IPCFG (dhcp ou IP/CIDR, ex. 192.168.1.30/24)")
		fi
	fi
	[ -z "$DNS" ] || is_ipv4 "$DNS" || ERRORS+=("DNS invalide : $DNS")
	[ -z "$VLAN" ] || { is_uint "$VLAN" && [ "$VLAN" -ge 1 ] && [ "$VLAN" -le 4094 ]; } || ERRORS+=("VLAN invalide : $VLAN (1 à 4094)")
	[ -z "$CONSOLE_NAME" ] || [[ "$CONSOLE_NAME" =~ ^[a-zA-Z0-9]([a-zA-Z0-9.-]*[a-zA-Z0-9])?$ ]] || ERRORS+=("nom de console invalide : $CONSOLE_NAME")
	[ -z "$FROM_DIR" ] || [ -d "$FROM_DIR" ] || ERRORS+=("dossier --from introuvable : $FROM_DIR")
	[ "$VERSION" = latest ] || [[ "$VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]] || ERRORS+=("version invalide : $VERSION")
}

summary() {
	local net="$IPCFG"
	[ "$IPCFG" = dhcp ] || net="$IPCFG, passerelle $GATEWAY"
	[ -z "$VLAN" ] || net="$net, VLAN $VLAN"
	cat <<EOF
Conteneur      $CTID « $CT_NAME » (Debian 13, non privilégié, démarrage automatique)
Ressources     $CPU vCPU, $RAM Mo de RAM (+ $SWAP Mo de swap), $DISK Go sur $STORAGE
Réseau         $BRIDGE, $net, DNS ${DNS:-du nœud}
Console        https://${CONSOLE_NAME:-<IP du conteneur>}
Régie          ${VERSION/latest/dernière version publiée}, RustDesk $([ "$WITH_RUSTDESK" = 1 ] && echo oui || echo non)
EOF
}

# ------------------------------------------------------------------ menus
W_TITLE="Régie — conteneur Proxmox"
wt() { whiptail --backtitle "Régie sur Proxmox VE" --title "$W_TITLE" "$@" 3>&1 1>&2 2>&3; }
ask() { # ask VAR "question" : remplace VAR par la saisie (annuler = quitter)
	local v
	v="$(wt --inputbox "$2" 10 70 "${!1}")" || die "annulé."
	printf -v "$1" '%s' "$v"
}

advanced_menus() {
	ask CTID "Numéro du conteneur"
	ask CT_NAME "Nom du conteneur"
	ask CPU "vCPU ($REC_CPU conseillés, minimum $MIN_CPU ; le nœud en a $(node_cpus))"
	ask RAM "RAM en Mo ($REC_RAM conseillés, minimum $MIN_RAM ; $(node_mem_avail) Mo disponibles sur le nœud)"
	ask DISK "Disque en Go ($REC_DISK conseillés, minimum $MIN_DISK)"
	local items=() s f
	while read -r s f; do items+=("$s" "$f Go libres"); done < <(storages_for rootdir)
	if [ "${#items[@]}" -gt 2 ]; then
		STORAGE="$(wt --default-item "$STORAGE" --menu "Stockage du disque du conteneur" 15 60 6 "${items[@]}")" || die "annulé."
	fi
	ask BRIDGE "Pont réseau"
	ask IPCFG "Adresse IPv4 : « dhcp » ou IP/CIDR (ex. 192.168.1.30/24).
Une IP fixe est conseillée : les agents se connectent à cette adresse."
	if [ "$IPCFG" != dhcp ]; then
		ask GATEWAY "Passerelle"
	fi
	ask DNS "Serveur DNS (vide : celui du nœud)"
	ask VLAN "Étiquette VLAN (vide : aucune)"
	ask CONSOLE_NAME "Nom DNS de la console et de la passerelle agents, résolu par les postes
(vide : l'adresse IP du conteneur)"
	if wt --yesno "Installer le serveur RustDesk (prise en main à distance) ?" 8 60; then WITH_RUSTDESK=1; else WITH_RUSTDESK=0; fi
}

interactive() {
	local choice
	while :; do
		choice="$(wt --menu "Régie sera installé dans un nouveau conteneur LXC Debian 13.

$(summary)" 22 90 3 \
			defaut "Installer avec ces paramètres" \
			avance "Modifier les paramètres" \
			quitter "Annuler")" || die "annulé."
		case "$choice" in
			quitter) die "annulé." ;;
			avance) advanced_menus ;;
		esac
		validate
		if [ "${#ERRORS[@]}" -gt 0 ]; then
			wt --msgbox "Paramètres refusés :

$(printf '• %s\n' "${ERRORS[@]}")" 16 90 || true
			continue
		fi
		if [ "${#WARNINGS[@]}" -gt 0 ]; then
			wt --defaultno --yesno "Points d'attention :

$(printf '• %s\n' "${WARNINGS[@]}")

Continuer quand même ?" 16 90 || continue
		fi
		[ "$choice" = defaut ] && return 0
		wt --yesno "Confirmer la création :

$(summary)" 16 90 && return 0
	done
}

# ------------------------------------------------------------------ version signée
verify_release() { # verify_release DOSSIER VERSION : signature de l'éditeur puis empreinte
	local d="$1" v="$2" a="regie-$2-linux-amd64.tar.gz" want got
	for f in "$a" "SHA256SUMS-$v" "SHA256SUMS-$v.sig"; do [ -s "$d/$f" ] || die "fichier manquant : $f"; done
	# Clé ed25519 brute → SubjectPublicKeyInfo (DER), lisible par openssl.
	{ printf '\x30\x2a\x30\x05\x06\x03\x2b\x65\x70\x03\x21\x00'; printf '%s' "$PUBLISHER_KEY" | base64 -d; } > "$TMP/pub.der"
	tr -d '\r\n' < "$d/SHA256SUMS-$v.sig" | base64 -d > "$TMP/sig.bin" 2>/dev/null || die "signature illisible (SHA256SUMS-$v.sig)."
	openssl pkeyutl -verify -pubin -keyform DER -inkey "$TMP/pub.der" -rawin \
		-in "$d/SHA256SUMS-$v" -sigfile "$TMP/sig.bin" >/dev/null 2>&1 \
		|| die "signature de l'éditeur invalide pour Régie $v : archive refusée."
	want="$(awk -v f="$a" '{n=$2; sub(/^\*/, "", n); if (n == f) print $1}' "$d/SHA256SUMS-$v")"
	got="$(sha256sum "$d/$a" | awk '{print $1}')"
	[ -n "$want" ] && [ "$want" = "$got" ] || die "empreinte de $a différente de SHA256SUMS-$v : archive refusée."
}

fetch_release() {
	say "Régie : version signée"
	if [ -n "$FROM_DIR" ]; then
		if [ "$VERSION" = latest ]; then
			VERSION="$(find "$FROM_DIR" -maxdepth 1 -name 'regie-*-linux-amd64.tar.gz' -printf '%f\n' 2>/dev/null \
				| sed 's/^regie-\(.*\)-linux-amd64\.tar\.gz$/\1/' | sort -V | tail -1)"
			[ -n "$VERSION" ] || die "aucune archive regie-X.Y.Z-linux-amd64.tar.gz dans $FROM_DIR."
		fi
		REL_DIR="$FROM_DIR"
	else
		if [ "$VERSION" = latest ]; then
			VERSION="$(curl -fsSL -H 'Accept: application/vnd.github+json' "https://api.github.com/repos/$REPO/releases/latest" \
				| sed -n 's/^ *"tag_name": *"v\{0,1\}\([^"]*\)".*/\1/p' | head -1)" \
				|| die "impossible de joindre GitHub (api.github.com) depuis le nœud."
			[ -n "$VERSION" ] || die "aucune version publiée trouvée sur github.com/$REPO."
		fi
		REL_DIR="$TMP/release"
		mkdir -p "$REL_DIR"
		local f
		for f in "regie-$VERSION-linux-amd64.tar.gz" "SHA256SUMS-$VERSION" "SHA256SUMS-$VERSION.sig"; do
			curl -fsSL --retry 3 -o "$REL_DIR/$f" "https://github.com/$REPO/releases/download/v$VERSION/$f" \
				|| die "téléchargement de $f impossible (version $VERSION publiée et signée ?)."
		done
	fi
	verify_release "$REL_DIR" "$VERSION"
	info "Régie $VERSION : signature de l'éditeur et empreinte vérifiées."
}

# ------------------------------------------------------------------ conteneur
template() {
	say "Modèle Debian 13"
	TEMPLATE="$(pveam list "$TPL_STORAGE" 2>/dev/null | awk '$1 ~ /debian-13-standard_.*_amd64/ {print $1}' | sort -V | tail -1)"
	if [ -z "$TEMPLATE" ]; then
		info "Téléchargement du modèle sur $TPL_STORAGE…"
		pveam update >/dev/null || warn "mise à jour de la liste des modèles impossible, essai avec la liste connue."
		local name
		name="$(pveam available --section system 2>/dev/null | awk '$2 ~ /^debian-13-standard_.*_amd64/ {print $2}' | sort -V | tail -1)"
		[ -n "$name" ] || die "aucun modèle debian-13-standard proposé par pveam (accès à download.proxmox.com ?)."
		pveam download "$TPL_STORAGE" "$name" >/dev/null || die "téléchargement du modèle $name impossible."
		TEMPLATE="$TPL_STORAGE:vztmpl/$name"
	fi
	info "$TEMPLATE"
}

# Commande dans le conteneur, avec un environnement propre : la locale du shell
# du nœud n'existe pas dans le modèle et ferait échouer la création de la base.
in_ct() { pct exec "$CTID" -- env -i PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin HOME=/root LANG=C.UTF-8 LC_ALL=C.UTF-8 TERM="${TERM:-xterm}" "$@"; }

create_ct() {
	say "Création du conteneur $CTID"
	local net0="name=eth0,bridge=$BRIDGE,ip=$IPCFG"
	[ "$IPCFG" = dhcp ] || net0="$net0,gw=$GATEWAY"
	[ -z "$VLAN" ] || net0="$net0,tag=$VLAN"
	local args=(--hostname "$CT_NAME" --cores "$CPU" --memory "$RAM" --swap "$SWAP"
		--rootfs "$STORAGE:$DISK" --net0 "$net0" --unprivileged 1 --features nesting=1
		--onboot 1 --timezone host --tags regie
		--description "Régie (RMM) — installé par regie-lxc.sh le $(date +%Y-%m-%d)")
	[ -z "$DNS" ] || args+=(--nameserver "$DNS")
	pct create "$CTID" "$TEMPLATE" "${args[@]}" >/dev/null
	CREATED="$CTID"
	pct start "$CTID"
	info "Démarré. Attente du réseau…"
	CT_IP=""
	local i
	for i in $(seq 1 60); do
		CT_IP="$(pct exec "$CTID" -- ip -4 -o addr show dev eth0 scope global 2>/dev/null | awk '{sub(/\/.*/, "", $4); print $4; exit}')" || true
		[ -n "$CT_IP" ] && break
		sleep 1
	done
	[ -n "$CT_IP" ] || die "le conteneur n'a pas obtenu d'adresse IPv4 en 60 s (pont $BRIDGE, DHCP, VLAN ?)."
	for i in $(seq 1 30); do
		in_ct getent hosts deb.debian.org >/dev/null 2>&1 && break
		[ "$i" -lt 30 ] || die "le conteneur ($CT_IP) ne résout pas deb.debian.org : DNS ou accès Internet."
		sleep 1
	done
	info "Adresse : $CT_IP"
}

install_regie() {
	say "Mise à jour de Debian 13 dans le conteneur"
	in_ct bash -c 'export DEBIAN_FRONTEND=noninteractive
		apt-get update -q >/dev/null &&
		apt-get -y -q -o Dpkg::Options::=--force-confold dist-upgrade >/dev/null &&
		apt-get install -y -q curl ca-certificates >/dev/null' \
		|| die "mise à jour des paquets du conteneur impossible."
	local pkg="regie-$VERSION-linux-amd64"
	pct push "$CTID" "$REL_DIR/$pkg.tar.gz" "/root/$pkg.tar.gz"
	local opts=(--hostname "${CONSOLE_NAME:-$CT_IP}")
	[ "$WITH_RUSTDESK" = 1 ] || opts+=(--no-rustdesk)
	# La sortie de install.sh contient le mot de passe du premier administrateur :
	# affichée une seule fois à l'écran, jamais écrite dans un fichier.
	in_ct bash -c 'set -e; cd /root; tar xzf "$1.tar.gz"; rm -f "$1.tar.gz"; cd "$1"; shift; ./install.sh "$@"' \
		_ "$pkg" "${opts[@]}" || die "l'installation de Régie a échoué (voir ci-dessus ; pct enter $CTID puis journalctl -u regie)."
	pct set "$CTID" --description "Régie $VERSION (RMM) — console https://${CONSOLE_NAME:-$CT_IP}
Installé par regie-lxc.sh le $(date +%Y-%m-%d). Mises à jour : console > Administration > Mise à jour de Régie.
Installeur et désinstallation : /root/$pkg/install.sh" >/dev/null || true
}

# ------------------------------------------------------------------ déroulé
main() {
	printf '\n%sRégie%s — installation dans un conteneur LXC Debian 13 sur Proxmox VE\n' "$BOLD" "$RST"
	check_node
	default_storages
	[ -n "$CTID" ] || CTID="$(next_ctid)"
	if [ "$ASSUME_YES" = 0 ]; then
		[ -t 0 ] && command -v whiptail >/dev/null || die "pas de terminal interactif ou whiptail absent : relancer avec --yes (voir --help)."
		interactive
	else
		validate
		if [ "${#ERRORS[@]}" -gt 0 ]; then
			printf '\n%sParamètres refusés :%s\n' "$RED" "$RST" >&2
			printf '  • %s\n' "${ERRORS[@]}" >&2
			exit 1
		fi
		if [ "${#WARNINGS[@]}" -gt 0 ]; then
			printf '  • %s\n' "${WARNINGS[@]}"
			[ "$FORCE" = 1 ] || die "points d'attention ci-dessus : ajouter --force pour continuer quand même."
		fi
	fi
	say "Paramètres (Proxmox VE $PVE_VERSION)"
	summary | sed 's/^/  /'
	fetch_release
	template
	create_ct
	install_regie
	printf '\n%s✔ Régie %s est installé dans le conteneur %s (%s).%s\n' "$GRN" "$VERSION" "$CTID" "$CT_IP" "$RST"
	cat <<EOF

  Console      https://${CONSOLE_NAME:-$CT_IP}  (certificat auto-signé à remplacer : docs/installation.md)
  Conteneur    pct enter $CTID    — journaux : journalctl -u regie -f
  Mises à jour Console > Administration > Mise à jour de Régie (aucun jeton requis)
EOF
	if [ "$IPCFG" = dhcp ] && [ -z "$CONSOLE_NAME" ]; then
		warn "adresse obtenue par DHCP : réservez $CT_IP dans le DHCP du routeur, les agents s'y connectent."
	fi
	CREATED=""
}

main
