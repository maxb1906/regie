# Installer Régie

## Ce qu'il faut

| Élément | Minimum conseillé (≈ 500 machines) |
|---|---|
| Serveur | Debian 12/13, Ubuntu 22.04/24.04, RHEL/Rocky/Alma 9 ; amd64 ou arm64 |
| Ressources | 2 vCPU, 4 Go de RAM, 40 Go de disque (+ taille des paquets du catalogue) |
| Nom DNS | un nom résolu par les postes (ex. `regie.exemple.lan`) ; une IP fonctionne aussi |
| Réseau entrant | 443/tcp (console), 8443/tcp (agents), 21115-21119/tcp + 21116/udp (prise en main RustDesk) |
| Réseau sortant | accès à github.com pendant l'installation si RustDesk est installé |

PostgreSQL, nginx et RustDesk server sont installés par le script. Rien d'autre n'est requis.

## Sur Proxmox VE : une commande

Dans le shell d'un nœud Proxmox VE 8.4 ou plus récent (root, **Datacenter > nœud > Shell**) :

```sh
bash -c "$(curl -fsSL https://raw.githubusercontent.com/maxb1906/regie/main/installer/proxmox/regie-lxc.sh)"
```

Le script crée un conteneur LXC **Debian 13** non privilégié (imbrication activée, démarrage automatique) puis y installe Régie :

1. vérifie le nœud : root, Proxmox VE 8.4+, amd64 ;
2. propose **les paramètres par défaut** — 2 vCPU, 4 Go de RAM (+ 512 Mo de swap), 40 Go de disque sur `local-lvm`, pont `vmbr0` en DHCP, prochain numéro libre du cluster — ou **les paramètres avancés** : numéro, nom, ressources, stockage, IP fixe et passerelle, DNS, VLAN, nom DNS de la console, RustDesk ;
3. contrôle les ressources : **refus** sous le minimum (1 vCPU, 2 Go de RAM, 20 Go de disque), au-delà des processeurs ou de la RAM du nœud, de l'espace libre du stockage ; **avertissement** (confirmation demandée) sous les valeurs conseillées ou si la RAM demandée dépasse celle disponible en ce moment ;
4. télécharge la dernière version publiée et vérifie la **signature de l'éditeur** et l'empreinte de l'archive avant de créer quoi que ce soit ;
5. télécharge le modèle `debian-13-standard` le plus récent s'il manque, crée et démarre le conteneur, met Debian à jour ;
6. lance `install.sh` dans le conteneur avec l'adresse IP du conteneur (ou le nom DNS choisi) : le **mot de passe administrateur s'affiche une seule fois** à l'écran.

Une **IP fixe** (ou une réservation DHCP sur le routeur) est conseillée : les agents se connectent à cette adresse. Sans menu, par exemple pour une IP fixe :

```sh
bash -c "$(curl -fsSL https://raw.githubusercontent.com/maxb1906/regie/main/installer/proxmox/regie-lxc.sh)" _ --yes \
  --ip 192.168.1.30/24 --gateway 192.168.1.1 --dns 192.168.1.2
```

Toutes les options : `… _ --help`. Sans accès à GitHub depuis le nœud : `--from DOSSIER` avec l'archive, `SHA256SUMS-<version>` et sa signature `.sig`. En cas d'échec après la création, le conteneur est conservé pour diagnostic (`pct enter <id>`, `journalctl -u regie`) ; le supprimer avec `pct stop <id>; pct destroy <id> --purge`.

Les mises à jour se font ensuite depuis la console (voir plus bas), sans jeton.

## Sur un serveur Linux existant

### Installation

Copier l'archive `regie-<version>-linux-<arch>.tar.gz` sur le serveur, puis :

```sh
tar xzf regie-<version>-linux-amd64.tar.gz
cd regie-<version>-linux-amd64
sudo ./install.sh --hostname regie.exemple.lan
```

Le script :

1. installe PostgreSQL, nginx, openssl ;
2. crée l'utilisateur système `regie`, les dossiers `/opt/regie`, `/etc/regie`, `/var/lib/regie` ;
3. crée la base `regie` avec un mot de passe aléatoire (écrit uniquement dans `/etc/regie/regie.yaml`, lisible par root et `regie`) ;
4. génère un certificat auto-signé pour la console (ou installe celui passé avec `--cert`/`--key`) et configure nginx en HTTPS ;
5. installe hbbs/hbbr (RustDesk) en services systemd, sauf avec `--no-rustdesk` ;
6. installe et démarre le service `regie`, qui applique les migrations et crée l'autorité de certification interne des agents ;
7. crée le premier administrateur et **affiche son mot de passe une seule fois** : le ranger immédiatement dans le gestionnaire de mots de passe ;
8. ouvre les ports dans ufw ou firewalld s'ils sont actifs (`--no-firewall` pour s'abstenir).

Options : `./install.sh --help`.

### Certificat de la console

Le certificat auto-signé déclenche un avertissement dans le navigateur. Pour un certificat d'une AC interne ou Let's Encrypt :

```sh
sudo install -m 0644 fullchain.pem /etc/regie/tls/console.crt
sudo install -m 0600 privkey.pem   /etc/regie/tls/console.key
sudo systemctl reload nginx
```

La passerelle agents (port 8443) n'utilise **pas** ce certificat : elle présente un certificat de l'AC interne de Régie, que les agents vérifient par épinglage de l'empreinte. Elle ne doit pas être placée derrière nginx ni derrière un proxy TLS : l'authentification des agents repose sur le TLS mutuel de bout en bout.

## Première connexion

1. Ouvrir `https://<nom>` et se connecter avec le compte administrateur.
2. Configurer la double authentification (proposée d'office ; obligatoire si l'option est activée dans Réglages).
3. **Réglages** : nom de l'organisation, message de l'écran de connexion, MFA obligatoire.
4. **Sites et groupes** : créer l'arborescence (ex. un site par bâtiment, des groupes par service).
5. **Utilisateurs** : créer les comptes des techniciens, limités à leurs groupes si besoin. Ou **Utilisateurs > Annuaire** pour la connexion Active Directory (LDAPS).
6. **Alertes > Envoi des e-mails** et **Canaux** : SMTP, Teams, ntfy, Home Assistant ou webhook.

## Déployer l'agent

**Installer l'agent > Nouveau jeton** : choisir le groupe d'arrivée, le nombre d'utilisations et la durée de validité. La console affiche une commande par système, à lancer :

- Windows : PowerShell **administrateur** ;
- Linux, macOS : `sudo` dans un terminal.

La commande télécharge l'agent depuis la passerelle, l'enrôle (le jeton est échangé contre un certificat client propre à la machine) et l'installe en service (nommé `regie-agent` : service Windows « Régie - agent de gestion », unité systemd ou démon launchd). Le jeton n'est plus utile ensuite.

Pour un déploiement en masse :

- **GPO / script de démarrage** : un même jeton peut servir à tout un site (régler le nombre d’utilisations) ; tester d’abord la commande sur un poste déjà équipé ;
- **Découverte réseau** : scanner une plage puis « Installer l'agent » via WinRM (Windows) ou SSH (Linux, macOS) avec des identifiants enregistrés.

Une machine réinstallée est reconnue par son identifiant matériel et retrouve sa fiche.

### macOS

La prise en main RustDesk demande d'autoriser « Enregistrement de l'écran » et « Accessibilité » pour RustDesk dans Réglages Système > Confidentialité et sécurité. Ces autorisations ne peuvent être accordées qu'à la main ou par un profil MDM (PPPC).

## Mettre à jour

```sh
tar xzf regie-<nouvelle-version>-linux-amd64.tar.gz
cd regie-<nouvelle-version>-linux-amd64
sudo ./install.sh --upgrade
```

Une sauvegarde de la base est faite dans `/var/lib/regie/backups/` avant la migration. Les agents reçoivent la nouvelle version (binaire signé par le serveur) à leur reconnexion ; **Installer l'agent > Pousser la mise à jour** l'impose aux machines en ligne.

### Depuis la console (1.2 et suivantes)

À partir de la 1.2, **Administration > Mise à jour de Régie** détecte les nouvelles versions publiées sur le dépôt GitHub et les installe en un clic (même procédure que ci-dessus : sauvegarde, migration, redémarrage ; retour à l'ancienne version en cas d'échec).

1. Une installation 1.1 passe **une fois** à la 1.2 à la main (commandes ci-dessus) : c'est ce qui installe le service `regie-update`.
2. Le dépôt `maxb1906/regie` est public depuis la 1.3 : **aucun jeton n'est nécessaire**. Un jeton enregistré en 1.2 peut être supprimé (**Mise à jour de Régie > Supprimer le jeton**) ; il ne sert plus que pour un dépôt privé (fork) : jeton à granularité fine, **Contents : Read-only** sur ce seul dépôt.
3. **Vérifier maintenant**, puis **Mettre à jour vers X.Y.Z** (le numéro de version est demandé en confirmation).

Sécurité : le serveur (sans privilège) télécharge l'archive et vérifie la signature de l'éditeur (clé publique compilée dans Régie) ; il dépose une demande que le service root `regie-update` revérifie entièrement (signature, empreinte, version strictement plus récente, architecture) avant d'installer. Une archive non signée par l'éditeur, modifiée, ou plus ancienne est refusée. Le déroulé est conservé dans `/var/lib/regie/updates/<version>/install.log`.

## Désinstaller

```sh
sudo ./install.sh --uninstall           # services et binaires ; garde la configuration, les données et la base
sudo ./install.sh --uninstall --purge   # supprime aussi la base, /etc/regie, /var/lib/regie et le compte regie
```

Sur un poste : `regie-agent uninstall` (ajouter `--purge` pour effacer son identité), ou **Révoquer** puis **Supprimer** depuis la fiche machine.
