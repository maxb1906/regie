# ADR 0002 — Identité des agents : AC interne, enrôlement par jeton

## Décision

- Le serveur crée au premier démarrage une **autorité de certification** (ECDSA P-256, 20 ans). Sa clé privée est stockée en base, chiffrée par `master.key` (AES-GCM).
- L'agent s'enrôle avec un **jeton** (durée, nombre d'usages, groupe d'arrivée ; seule l'empreinte SHA-256 est stockée). Il génère sa clé localement et envoie une CSR : la clé privée ne quitte jamais la machine.
- La commande d'installation transmet l'**empreinte de l'AC** : l'agent la vérifie au premier contact (épinglage), puis n'accepte que le certificat serveur signé par cette AC.
- Certificat client : 1 an, renouvelé automatiquement 30 jours avant l'échéance. La révocation est vérifiée à chaque connexion.
- Les mises à jour de l'agent sont signées (ed25519) ; la clé publique est remise à l'enrôlement.

## Conséquences

- Aucune dépendance à une PKI externe ; perdre `master.key` revient à réenrôler tout le parc (voir `docs/exploitation.md`, sauvegarde).
- Un identifiant matériel (`machine_key` : UUID SMBIOS, machine-id) évite les doublons lors d'une réinstallation.
