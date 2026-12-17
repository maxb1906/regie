# ADR 0001 — Transport agent ↔ serveur : JSON sur WebSocket, TLS mutuel

## Contexte

Les agents sont derrière des NAT et des pare-feu d'entreprise ; le serveur ne peut pas les joindre. Il faut un canal sortant, permanent, bidirectionnel, qui porte à la fois des messages courts (jobs, rapports) et des flux interactifs (terminal, fichiers).

## Décision

- L'agent ouvre une connexion **WebSocket** (`/agent/ws`) vers la passerelle, en **HTTPS avec certificat client** (mTLS). Un seul canal par agent.
- Messages **JSON** dans une enveloppe commune `{id, type, machine_id, payload, ts}` (`proto/envelope.go`). Les flux (`stream.open/data/close`) sont multiplexés sur la même connexion.
- La passerelle écoute sur son propre port (8443), avec un certificat émis par l'AC interne. Elle n'est pas placée derrière le reverse proxy de la console.
- Le protocole est versionné (`proto.Version`) ; une fonctionnalité ajoute ses types dans `proto/<feature>.go`, sans modifier les existants de façon incompatible.

## Conséquences

- Traverse les proxys HTTP et les NAT ; reconnexion exponentielle avec gigue côté agent.
- JSON est lisible et débogable ; le surcoût est négligeable au regard des volumes (inventaire compressé par la négociation `permessage-deflate`).
- Testé avec 500 agents simulés sur un même serveur (`tools/agentsim`).
- Alternatives écartées : gRPC (proxy HTTP/2 moins universel, génération de code), MQTT (broker supplémentaire à exploiter).
