# Validation terrain (1.5)

Liste de contrôle à dérouler sur le vrai parc après la mise à jour en 1.5 : Proxmox (LXC Debian 13), Active Directory, RustDesk sur deux postes, switch SNMP, postes Windows 11, SMTP. Chaque ligne donne le résultat attendu ; cocher quand il est vu.

La colonne **Ici** dit ce qui a déjà été vérifié sur le PC de développement (Windows 11, serveur de test, agents simulés) :

- **oui** : vu en vrai ;
- **simulé** : logique testée (tests Go, e2e contre de faux services) sans le vrai équipement ;
- **non** : jamais vu en réel.

Les tests rapides passent par **Administration > Diagnostic**.

## 1. Socle et connexions

| ✓ | Contrôle | Attendu | Ici |
|---|---|---|---|
| ☐ | Mise à jour 1.4.1 → 1.5.0 depuis **Administration > Mise à jour de Régie** | Migrations 2800 à 3200 appliquées, service relancé, console en 1.5.0 | non |
| ☐ | Mise à jour des agents (**Parc > Installer l'agent > Mettre à jour les agents**) | Agents en 1.5.0, modules `power`, `oemupdate`, `indicator` présents | non |
| ☐ | Diagnostic > E-mail : envoi à une vraie adresse | « réussi », message reçu (vérifier les indésirables) | simulé |
| ☐ | Diagnostic > LDAP : connexion, puis un compte AD avec son mot de passe | Liaison OK ; DN, groupes `memberOf` et rôle Régie attendu | non |
| ☐ | Diagnostic > RustDesk : ports depuis le serveur | 21115, 21116, 21117 ouverts ; clé publique présente ; 21116/UDP ouvert sur le pare-feu | simulé |
| ☐ | Diagnostic > SNMP sur le switch avec l'identifiant enregistré | sysName, sysDescr et nombre d'interfaces du switch | simulé |
| ☐ | Diagnostic > Poste Windows sur un PC du parc | Job réussi : version de winget (compte SYSTEM), utilisateur connecté, version RustDesk, état BitLocker | non |

## 2. Support

| ✓ | Contrôle | Attendu | Ici |
|---|---|---|---|
| ☐ | Créer un article public, le chercher depuis le portail d'un utilisateur | Article trouvé (accents ignorés), vote « utile » compté | oui |
| ☐ | Saisir un ticket au portail dont le titre ressemble à un article | Suggestions pendant la saisie | oui |
| ☐ | Erreur connue rattachée à deux incidents | Incidents listés et comptés sur l'erreur connue | oui |
| ☐ | Annonce de panne liée au CI d'un service | Bandeau au portail et dans la console ; annonce sur la fiche CI et sur un ticket de ce CI | oui |
| ☐ | Rapport « Parc » planifié chaque jour vers une vraie boîte | PDF reçu en pièce jointe, accents corrects, tableaux sur plusieurs pages | simulé |
| ☐ | Tickets > Tableau : glisser un ticket vers « En cours », puis vers « Résolus » | Statut changé ; la résolution est demandée avant « Résolus » | oui |

## 3. Sécurité

| ✓ | Contrôle | Attendu | Ici |
|---|---|---|---|
| ☐ | Synchronisation MSRC (24 mois) | Documents lus ; un PC à qui manque un KB affiche les CVE de ce KB | simulé (document MSRC réel en fichier) |
| ☐ | NVD : CVE d'un logiciel tiers ancien (ex. 7-Zip, VLC) | CVE marquées « probables », version installée comparée | simulé |
| ☐ | KEV / EPSS | Badges KEV, EPSS affiché, KEV en tête de liste | simulé |
| ☐ | Correctifs : « Déployer » un KB ou une mise à jour winget | Job d'installation sur les seules machines concernées ; CVE fermées au scan suivant | simulé |
| ☐ | Exception à échéance sur une CVE | Masquée jusqu’à l’échéance puis réaffichée | partiel : masquage vu, réaffichage à l’échéance non attendu |
| ☐ | BitLocker : clé d'un PC déjà chiffré | Clé de récupération séquestrée dans les 24 h (rapport quotidien) ; consultation auditée | non (exige SYSTEM et TPM) |
| ☐ | BitLocker : activation à distance sur un PC de test | Contrôle préalable (TPM prêt), chiffrement lancé, nouvelle clé séquestrée | non |
| ☐ | FileVault sur un Mac (si présent) | Activation différée à la fermeture de session, clé remontée ensuite | non |

## 4. Supervision

| ✓ | Contrôle | Attendu | Ici |
|---|---|---|---|
| ☐ | Sonde ping vers le routeur, depuis le serveur LXC | Latence relevée (socket ICMP si `ping_group_range` le permet, sinon commande `ping`) | non (privilèges ICMP sous Linux) |
| ☐ | Sondes TCP, HTTP (mot-clé), TLS (jours restants) | Valeurs cohérentes, courbe sur 30 jours | oui |
| ☐ | Sonde de débit SNMP sur le port uplink du switch | Débit en % de la vitesse du port, compteurs 64 bits | simulé |
| ☐ | Dépendance : PC dépendant d'une sonde « switch » en échec | Alerte du PC masquée, sans notification ni ticket | oui |
| ☐ | Maintenance d'un groupe pendant 1 h | Aucune alerte levée pendant la période | oui |
| ☐ | Remédiation : règle « service arrêté » + script de redémarrage | Script lancé une fois, note dans l'incident ; plafond respecté | simulé |

## 5. Ouverture

| ✓ | Contrôle | Attendu | Ici |
|---|---|---|---|
| ☐ | Jeton API en lecture seule, `curl -H "Authorization: Bearer rg_…" …/api/machines` | Liste des machines ; une écriture renvoie 403 | oui |
| ☐ | Webhook vers un service réel (ex. n8n, Home Assistant) | Livraison signée reçue ; « Tester » fonctionne | simulé |
| ☐ | Assistant IA avec Ollama sur le réseau local | Résumé d'un ticket en français ; destination « traité par Ollama sur … » | simulé (faux service compatible OpenAI) |
| ☐ | Assistant IA avec Anthropic (si une clé est souhaitée) | Résumé, catégorie, brouillon ; rien n'est envoyé au demandeur sans clic | simulé |

## 6. winget utilisateur et prise de main

| ✓ | Contrôle | Attendu | Ici |
|---|---|---|---|
| ☐ | PC avec une application installée « pour l'utilisateur » (ex. Spotify, Zoom par utilisateur), utilisateur connecté | Mise à jour listée « — profil utilisateur » (`winget-user:`) ; installation dans sa session | non (console invisible `conhost --headless`, encodage de la sortie winget) |
| ☐ | Même PC, utilisateur déconnecté | Mise à jour en attente « aucun utilisateur connecté » | non |
| ☐ | Prise de main RustDesk sur deux postes | Connexion sans fenêtre d'accord ; fenêtre de gestion RustDesk masquée (`allow-hide-cm`) | non |
| ☐ | Pendant la connexion | Logo Régie « Prise de main en cours » en bas à droite, au-dessus des fenêtres, non cliquable ; disparaît dans les 3 s après la fin | partiel : fenêtre vue sur ce PC, détection de `rustdesk.exe --cm` non vue |
| ☐ | Information du personnel | Règlement de travail ou charte mis à jour (CCT n° 81, RGPD) | — |

## 7. Confort

| ✓ | Contrôle | Attendu | Ici |
|---|---|---|---|
| ☐ | Wake-on-LAN d'un PC éteint (WoL activé dans le BIOS) | PC démarré ; relais par un agent du même sous-réseau indiqué | non (paquet émis, réveil non vu) |
| ☐ | Redémarrage d'un groupe avec délai de 5 min et message | Avertissement Windows affiché, redémarrage à l'heure | simulé |
| ☐ | Pilotes et BIOS sur un Dell, un HP ou un Lenovo | Outil installé par winget ; « Analyser » liste les mises à jour ; « Installer » sans redémarrage forcé | non |
| ☐ | Tableau de bord : ajouter « Mes tickets » et « Sondes en échec », réduire le plan de feu | Disposition conservée sur un autre poste du même compte | oui |
