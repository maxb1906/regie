package selfupdate

// PublisherKey : clé publique ed25519 (base64) de l'éditeur de Régie. Seules les
// versions dont SHA256SUMS-<version> est signé par la clé privée correspondante
// (tools/releasekey, conservée hors du dépôt) peuvent être installées depuis la
// console. Changer de clé impose une mise à jour manuelle (install.sh --upgrade).
const PublisherKey = "QF/5t7a7B/zBTeWm11Q9Gf+Uoi7AprP6DVKvHnbYf8U="
