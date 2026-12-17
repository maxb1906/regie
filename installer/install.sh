#!/usr/bin/env bash
# Installation de Régie sur un serveur Linux (Debian 12+/Ubuntu 22.04+ ou RHEL/Rocky/Alma 9+).
#
#   sudo ./install.sh --hostname regie.exemple.lan            installation complète
#   sudo ./install.sh --upgrade                               mise à jour (config et données conservées)
#   sudo ./install.sh --uninstall [--purge]                   désinstallation (--purge : base, données, config)
#
# Lancer depuis le dossier de l'archive de publication (bin/, agents/, install.sh).
# Installe : PostgreSQL, nginx (TLS devant la console), le service regie, et
# optionnellement le serveur RustDesk (hbbs/hbbr) pour la prise en main.
set -euo pipefail

SRC="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PREFIX=/opt/regie
ETC=/etc/regie
DATA=/var/lib/regie
RD_DIR=/opt/rustdesk
RD_DATA=/var/lib/rustdesk-server
SVC_USER=regie

MODE=install
HOST=""
AGENT_PORT=8443
CERT=""
KEY=""
ADMIN=admin
WITH_RUSTDESK=1
WITH_FIREWALL=1
PURGE=0

say()  { printf '\n\033[1;33m▸\033[0m %s\n' "$*"; }
info() { printf '  %s\n' "$*"; }
die()  { printf '\n\033[1;31mErreur :\033[0m %s\n' "$*" >&2; exit 1; }

usage() {
	sed -n '2,10p' "$0" | sed 's/^# \{0,1\}//'
	cat <<'EOF'

Options d'installation :
  --hostname NOM         nom DNS (ou IP) de la console et de la passerelle agents
                         (défaut : nom complet de la machine)
  --agent-port PORT      port de la passerelle agents, mTLS direct (défaut 8443)
  --cert FICHIER         certificat TLS de la console (PEM, chaîne complète)
  --key FICHIER          clé du certificat ; sans --cert/--key un certificat
                         auto-signé est généré (à remplacer ensuite)
  --admin NOM            identifiant du premier administrateur (défaut admin)
  --no-rustdesk          ne pas installer le serveur RustDesk (hbbs/hbbr)
  --no-firewall          ne pas ouvrir les ports dans ufw/firewalld
EOF
	exit 0
}

while [ $# -gt 0 ]; do
	case "$1" in
		--hostname) HOST="${2:?}"; shift 2 ;;
		--agent-port) AGENT_PORT="${2:?}"; shift 2 ;;
		--cert) CERT="${2:?}"; shift 2 ;;
		--key) KEY="${2:?}"; shift 2 ;;
		--admin) ADMIN="${2:?}"; shift 2 ;;
		--no-rustdesk) WITH_RUSTDESK=0; shift ;;
		--no-firewall) WITH_FIREWALL=0; shift ;;
		--upgrade) MODE=upgrade; shift ;;
		--uninstall) MODE=uninstall; shift ;;
		--purge) PURGE=1; shift ;;
		-h|--help) usage ;;
		*) die "option inconnue : $1 (voir --help)" ;;
	esac
done

[ "$(id -u)" -eq 0 ] || die "à lancer en root (sudo)."
[ -r /etc/os-release ] || die "/etc/os-release introuvable : distribution non prise en charge."
. /etc/os-release
case " ${ID:-} ${ID_LIKE:-} " in
	*" debian "*|*" ubuntu "*) PKG=apt ;;
	*" rhel "*|*" fedora "*|*" centos "*|*" rocky "*|*" almalinux "*) PKG=dnf ;;
	*) die "distribution non prise en charge : ${PRETTY_NAME:-inconnue} (Debian/Ubuntu ou RHEL et dérivées)." ;;
esac
case "$(uname -m)" in
	x86_64) ARCH=amd64 ;;
	aarch64|arm64) ARCH=arm64 ;;
	*) die "architecture non prise en charge : $(uname -m)" ;;
esac

nginx_conf() {
	if [ "$PKG" = apt ]; then echo /etc/nginx/sites-available/regie; else echo /etc/nginx/conf.d/regie.conf; fi
}

psql_admin() { (cd / && runuser -u postgres -- psql -v ON_ERROR_STOP=1 -qtA "$@"); }

wait_healthy() {
	for _ in $(seq 1 30); do
		if curl -fsS http://127.0.0.1:8080/api/version >/dev/null 2>&1; then return 0; fi
		sleep 1
	done
	journalctl -u regie -n 30 --no-pager || true
	die "le service regie ne répond pas (voir journalctl -u regie)."
}

# ---------------------------------------------------------------- désinstallation
if [ "$MODE" = uninstall ]; then
	say "Arrêt et suppression des services"
	systemctl disable --now regie-update.path 2>/dev/null || true
	rm -f /etc/systemd/system/regie-update.path /etc/systemd/system/regie-update.service
	for s in regie hbbs hbbr; do
		systemctl disable --now "$s" 2>/dev/null || true
		rm -f "/etc/systemd/system/$s.service"
	done
	systemctl daemon-reload
	rm -f "$(nginx_conf)" /etc/nginx/sites-enabled/regie
	systemctl reload nginx 2>/dev/null || true
	rm -rf "$PREFIX" "$RD_DIR"
	if [ "$PURGE" -eq 1 ]; then
		say "Suppression de la base, des données et de la configuration"
		psql_admin -c "DROP DATABASE IF EXISTS regie" || true
		psql_admin -c "DROP ROLE IF EXISTS regie" || true
		rm -rf "$ETC" "$DATA" "$RD_DATA"
		userdel "$SVC_USER" 2>/dev/null || true
		info "PostgreSQL et nginx restent installés (paquets système)."
	else
		info "Configuration ($ETC), données ($DATA) et base conservées. --purge pour tout supprimer."
	fi
	say "Régie est désinstallé."
	exit 0
fi

chmod 0755 "$SRC/bin/regie-server" 2>/dev/null || true
[ -x "$SRC/bin/regie-server" ] || die "binaire $SRC/bin/regie-server absent : lancer le script depuis l'archive de publication."
"$SRC/bin/regie-server" version >/dev/null 2>&1 || die "bin/regie-server ne s'exécute pas sur cette machine (architecture $ARCH attendue)."
VERSION="$("$SRC/bin/regie-server" version)"

install_binaries() {
	install -d -m 0755 "$PREFIX/bin"
	install -m 0755 "$SRC/bin/regie-server" "$PREFIX/bin/regie-server.new"
	mv -f "$PREFIX/bin/regie-server.new" "$PREFIX/bin/regie-server"
	install -d -o "$SVC_USER" -g "$SVC_USER" -m 0750 "$DATA/agents"
	if [ -d "$SRC/agents" ]; then
		# Binaires d'agent publiés : servis aux postes pour l'installation et la mise à jour signée.
		find "$DATA/agents" -maxdepth 1 -type f -name 'regie-agent-*' -delete
		install -o "$SVC_USER" -g "$SVC_USER" -m 0644 "$SRC"/agents/* "$DATA/agents/"
	fi
}

# Service root de mise à jour (1.2) : la console dépose data_dir/updates/request.json
# après avoir vérifié la signature de l'éditeur ; ce service revérifie tout puis
# lance install.sh --upgrade depuis l'archive. Le service regie reste sans privilège.
install_update_service() {
	install -d -o "$SVC_USER" -g "$SVC_USER" -m 0750 "$DATA/updates"
	cat > /etc/systemd/system/regie-update.service <<EOF
[Unit]
Description=Régie — mise à jour demandée depuis la console
After=network-online.target

[Service]
Type=oneshot
ExecStart=$PREFIX/bin/regie-server -config $ETC/regie.yaml apply-update
TimeoutStartSec=45min
EOF
	cat > /etc/systemd/system/regie-update.path <<EOF
[Unit]
Description=Régie — surveillance des demandes de mise à jour

[Path]
PathExists=$DATA/updates/request.json
Unit=regie-update.service

[Install]
WantedBy=multi-user.target
EOF
	systemctl daemon-reload
	systemctl enable regie-update.path >/dev/null 2>&1 || true
	systemctl start regie-update.path 2>/dev/null || true
}

# ---------------------------------------------------------------- mise à jour
if [ "$MODE" = upgrade ]; then
	[ -f "$ETC/regie.yaml" ] || die "aucune installation trouvée ($ETC/regie.yaml absent)."
	say "Mise à jour vers Régie $VERSION"
	info "Sauvegarde de la base avant migration…"
	install -d -m 0700 "$DATA/backups"
	BK="$DATA/backups/regie-avant-$VERSION-$(date +%Y%m%d-%H%M%S).sql.gz"
	(cd / && runuser -u postgres -- pg_dump regie) | gzip > "$BK"
	info "Sauvegarde : $BK"
	systemctl stop regie
	install_binaries
	install_update_service
	systemctl start regie
	wait_healthy
	say "Régie $VERSION est en service. Les agents se mettent à jour d'eux-mêmes à leur prochaine connexion."
	exit 0
fi

# ---------------------------------------------------------------- installation
[ -n "$HOST" ] || HOST="$(hostname -f 2>/dev/null || hostname)"
IP="$(ip -4 route get 1.1.1.1 2>/dev/null | awk '{for(i=1;i<=NF;i++) if($i=="src"){print $(i+1); exit}}')"
[ -n "$IP" ] || IP="$(hostname -I 2>/dev/null | awk '{print $1}')"
if [ -n "$CERT$KEY" ]; then
	[ -r "$CERT" ] && [ -r "$KEY" ] || die "--cert et --key doivent désigner deux fichiers lisibles."
fi
say "Installation de Régie $VERSION"
info "Console : https://$HOST    Passerelle agents : https://$HOST:$AGENT_PORT    ($PRETTY_NAME, $ARCH)"

say "Paquets système"
if [ "$PKG" = apt ]; then
	export DEBIAN_FRONTEND=noninteractive
	apt-get update -q
	apt-get install -y -q postgresql nginx openssl curl ca-certificates unzip iputils-ping >/dev/null
else
	dnf install -y -q postgresql-server postgresql nginx openssl curl ca-certificates unzip iputils policycoreutils-python-utils >/dev/null
	if [ ! -f /var/lib/pgsql/data/PG_VERSION ]; then
		postgresql-setup --initdb >/dev/null
	fi
	# Connexion locale par mot de passe (le défaut RHEL est « ident »).
	HBA=/var/lib/pgsql/data/pg_hba.conf
	sed -i -E 's/^(host\s+all\s+all\s+(127\.0\.0\.1\/32|::1\/128)\s+)ident/\1scram-sha-256/' "$HBA"
	grep -q "^password_encryption" /var/lib/pgsql/data/postgresql.conf || echo "password_encryption = scram-sha-256" >> /var/lib/pgsql/data/postgresql.conf
	# nginx doit pouvoir joindre 127.0.0.1:8080 (SELinux).
	command -v setsebool >/dev/null && setsebool -P httpd_can_network_connect 1 || true
fi
systemctl enable --now postgresql >/dev/null
systemctl restart postgresql

say "Compte de service et dossiers"
id "$SVC_USER" >/dev/null 2>&1 || useradd --system --home-dir "$DATA" --shell /usr/sbin/nologin "$SVC_USER"
install -d -o root -g "$SVC_USER" -m 0750 "$ETC" "$ETC/tls"
install -d -o "$SVC_USER" -g "$SVC_USER" -m 0750 "$DATA"
install_binaries

say "Base de données"
if [ "$(psql_admin -c "SELECT 1 FROM pg_roles WHERE rolname='regie'")" != 1 ]; then
	DBPASS="$(openssl rand -hex 24)"
	psql_admin -c "CREATE ROLE regie LOGIN PASSWORD '$DBPASS'"
	NEW_DB_PASS=1
else
	NEW_DB_PASS=0
	info "Rôle PostgreSQL « regie » déjà présent : conservé."
fi
if [ "$(psql_admin -c "SELECT 1 FROM pg_database WHERE datname='regie'")" != 1 ]; then
	psql_admin -c "CREATE DATABASE regie OWNER regie ENCODING 'UTF8' TEMPLATE template0"
fi
psql_admin -d regie -c "CREATE EXTENSION IF NOT EXISTS pgcrypto"

say "Configuration"
if [ ! -f "$ETC/regie.yaml" ]; then
	[ "$NEW_DB_PASS" = 1 ] || die "$ETC/regie.yaml absent mais le rôle PostgreSQL existe déjà : restaurer le fichier, ou désinstaller avec --purge."
	RD_KEY_LINE="# rustdesk_key_file: $RD_DATA/id_ed25519.pub"
	RD_HOST_LINE="# rustdesk_host: $HOST"
	if [ "$WITH_RUSTDESK" = 1 ]; then RD_KEY_LINE="${RD_KEY_LINE#\# }"; RD_HOST_LINE="${RD_HOST_LINE#\# }"; fi
	umask 027
	cat > "$ETC/regie.yaml" <<EOF
# Régie — configuration du serveur. Redémarrer après modification : systemctl restart regie
listen: 127.0.0.1:8080                  # console, derrière nginx (TLS)
agent_listen: 0.0.0.0:$AGENT_PORT                # passerelle agents, mTLS direct (ne pas mettre derrière nginx)
public_url: https://$HOST
agent_url: https://$HOST:$AGENT_PORT
agent_tls_hosts: [$HOST${IP:+, $IP}]
database_url: postgres://regie:${DBPASS}@127.0.0.1:5432/regie?sslmode=disable
data_dir: $DATA                    # contient master.key : à sauvegarder avec la base
trust_proxy: true
session_hours: 12
metrics_retention_days: 30
events_retention_days: 30
jobs_retention_days: 180
$RD_KEY_LINE
$RD_HOST_LINE
log_level: info
EOF
	umask 022
	chown root:"$SVC_USER" "$ETC/regie.yaml"
	chmod 0640 "$ETC/regie.yaml"
	unset DBPASS
else
	info "$ETC/regie.yaml existe : conservé tel quel."
fi

say "Certificat de la console"
if [ -n "$CERT" ]; then
	install -o root -g root -m 0644 "$CERT" "$ETC/tls/console.crt"
	install -o root -g root -m 0600 "$KEY" "$ETC/tls/console.key"
elif [ ! -f "$ETC/tls/console.crt" ]; then
	SAN="DNS:$HOST"
	if [ -n "$IP" ]; then SAN="$SAN,IP:$IP"; fi
	openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 825 \
		-subj "/CN=$HOST" -addext "subjectAltName=$SAN" \
		-keyout "$ETC/tls/console.key" -out "$ETC/tls/console.crt" 2>/dev/null
	chmod 0600 "$ETC/tls/console.key"
	info "Certificat auto-signé généré ($ETC/tls/console.crt). Remplacez-le par un certificat de votre AC"
	info "ou Let's Encrypt puis : systemctl reload nginx"
fi

say "nginx"
CONF="$(nginx_conf)"
cat > "$CONF" <<EOF
# Régie — console web. La passerelle agents (port $AGENT_PORT) n'est PAS relayée : mTLS direct.
map \$http_upgrade \$regie_connection_upgrade {
    default upgrade;
    ''      close;
}
server {
    listen 80;
    listen [::]:80;
    server_name $HOST;
    return 301 https://\$host\$request_uri;
}
server {
    listen 443 ssl;
    listen [::]:443 ssl;
    server_name $HOST;
    ssl_certificate     $ETC/tls/console.crt;
    ssl_certificate_key $ETC/tls/console.key;
    ssl_protocols TLSv1.2 TLSv1.3;
    ssl_session_cache shared:regie:10m;
    add_header Strict-Transport-Security "max-age=31536000" always;
    client_max_body_size 4g;              # paquets logiciels du catalogue

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Host \$host;
        proxy_set_header X-Forwarded-For \$remote_addr;
        proxy_set_header X-Forwarded-Proto https;
        proxy_set_header Upgrade \$http_upgrade;              # terminal (WebSocket)
        proxy_set_header Connection \$regie_connection_upgrade;
        proxy_buffering off;                                  # suivi des jobs en direct (SSE)
        proxy_request_buffering off;                          # envois de fichiers volumineux
        proxy_read_timeout 1h;
        proxy_send_timeout 1h;
    }
}
EOF
if [ "$PKG" = apt ]; then ln -sf "$CONF" /etc/nginx/sites-enabled/regie; fi
nginx -t 2>&1 | sed 's/^/  /'
systemctl enable nginx >/dev/null
systemctl restart nginx

if [ "$WITH_RUSTDESK" = 1 ]; then
	say "Serveur RustDesk (prise en main)"
	if [ ! -x "$RD_DIR/hbbs" ]; then
		RD_ZIP="rustdesk-server-linux-$ARCH.zip"
		if [ "$ARCH" = arm64 ]; then RD_ZIP="rustdesk-server-linux-arm64v8.zip"; fi
		TMP="$(mktemp -d)"
		if curl -fsSL -o "$TMP/rd.zip" "https://github.com/rustdesk/rustdesk-server/releases/latest/download/$RD_ZIP"; then
			unzip -q "$TMP/rd.zip" -d "$TMP"
			install -d -m 0755 "$RD_DIR"
			install -m 0755 "$(find "$TMP" -type f -name hbbs | head -1)" "$RD_DIR/hbbs"
			install -m 0755 "$(find "$TMP" -type f -name hbbr | head -1)" "$RD_DIR/hbbr"
		else
			info "Téléchargement impossible (pas d'accès à github.com ?). Relancez plus tard ou installez hbbs/hbbr"
			info "dans $RD_DIR à la main ; la prise en main restera indisponible d'ici là."
		fi
		rm -rf "$TMP"
	fi
	if [ -x "$RD_DIR/hbbs" ]; then
		install -d -m 0755 "$RD_DATA"
		cat > /etc/systemd/system/hbbs.service <<EOF
[Unit]
Description=RustDesk — serveur de rendez-vous (hbbs) pour Régie
After=network-online.target
Wants=network-online.target

[Service]
WorkingDirectory=$RD_DATA
ExecStart=$RD_DIR/hbbs -r $HOST:21117
Restart=on-failure
RestartSec=5

[Install]
WantedBy=multi-user.target
EOF
		cat > /etc/systemd/system/hbbr.service <<EOF
[Unit]
Description=RustDesk — relais (hbbr) pour Régie
After=network-online.target
Wants=network-online.target

[Service]
WorkingDirectory=$RD_DATA
ExecStart=$RD_DIR/hbbr
Restart=on-failure
RestartSec=5

[Install]
WantedBy=multi-user.target
EOF
		systemctl daemon-reload
		systemctl enable --now hbbs hbbr >/dev/null
		for _ in $(seq 1 10); do [ -f "$RD_DATA/id_ed25519.pub" ] && break; sleep 1; done
		chmod 0644 "$RD_DATA/id_ed25519.pub" 2>/dev/null || true
		info "hbbs/hbbr actifs ; clé publique : $RD_DATA/id_ed25519.pub (lue par Régie)."
	fi
fi

say "Service regie"
cat > /etc/systemd/system/regie.service <<EOF
[Unit]
Description=Régie — console d'administration du parc
After=network-online.target postgresql.service
Wants=network-online.target
Requires=postgresql.service

[Service]
User=$SVC_USER
Group=$SVC_USER
ExecStart=$PREFIX/bin/regie-server -config $ETC/regie.yaml serve
Restart=on-failure
RestartSec=5
LimitNOFILE=65536
# Découverte réseau : ping sans privilèges root.
AmbientCapabilities=CAP_NET_RAW
CapabilityBoundingSet=CAP_NET_RAW
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectControlGroups=yes
RestrictSUIDSGID=yes
LockPersonality=yes
ReadWritePaths=$DATA
ReadOnlyPaths=$ETC $RD_DATA

[Install]
WantedBy=multi-user.target
EOF
[ -d "$RD_DATA" ] || sed -i "s# $RD_DATA##" /etc/systemd/system/regie.service
systemctl daemon-reload
systemctl enable regie >/dev/null
systemctl restart regie
wait_healthy
install_update_service

ADMIN_MSG=""
if [ "$(psql_admin -d regie -c "SELECT count(*) FROM users")" = 0 ]; then
	say "Premier administrateur"
	ADMIN_MSG="$(cd / && runuser -u "$SVC_USER" -- "$PREFIX/bin/regie-server" -config "$ETC/regie.yaml" create-admin --username "$ADMIN")"
fi

if [ "$WITH_FIREWALL" = 1 ]; then
	PORTS_TCP="80 443 $AGENT_PORT"
	if [ "$WITH_RUSTDESK" = 1 ]; then PORTS_TCP="$PORTS_TCP 21115 21116 21117 21118 21119"; fi
	if command -v ufw >/dev/null && ufw status 2>/dev/null | grep -q "Status: active"; then
		say "Pare-feu (ufw)"
		for p in $PORTS_TCP; do ufw allow "$p/tcp" >/dev/null; done
		if [ "$WITH_RUSTDESK" = 1 ]; then ufw allow 21116/udp >/dev/null; fi
	elif command -v firewall-cmd >/dev/null && firewall-cmd --state >/dev/null 2>&1; then
		say "Pare-feu (firewalld)"
		for p in $PORTS_TCP; do firewall-cmd -q --permanent --add-port="$p/tcp"; done
		if [ "$WITH_RUSTDESK" = 1 ]; then firewall-cmd -q --permanent --add-port=21116/udp; fi
		firewall-cmd -q --reload
	fi
fi

RD_PORTS=""
if [ "$WITH_RUSTDESK" = 1 ]; then RD_PORTS=", 21115-21119 pour la prise en main"; fi
say "Régie $VERSION est installé."
cat <<EOF

  Console        https://$HOST
  Agents         https://$HOST:$AGENT_PORT (port à ouvrir depuis les postes : $AGENT_PORT$RD_PORTS)
  Configuration  $ETC/regie.yaml
  Données        $DATA  (master.key + base PostgreSQL « regie » : à sauvegarder ensemble)
  Journaux       journalctl -u regie -f

EOF
if [ -n "$ADMIN_MSG" ]; then
	echo "$ADMIN_MSG" | sed 's/^/  /'
	echo
	echo "  Notez ce mot de passe dans votre gestionnaire de mots de passe : il ne sera plus affiché."
	echo "  La double authentification sera proposée à la première connexion."
fi
cat <<EOF

  Étape suivante : Console > Installer l'agent > créer un jeton, puis lancer la commande
  affichée sur chaque poste (PowerShell administrateur sous Windows, sudo sous Linux/macOS).
EOF
