// Package migrations embarque les fichiers SQL. Plages réservées par lot :
// L0 0000-0099, L1 0100-0199, L3 0300-0399, L6 0600-0699, L7 0700-0799,
// L8 0800-0899, L9 0900-0999, L10 1000-1099, L11 1100-1199, L12 1200-1299,
// L13 1300-1399, L14 1400-1499, L15 1500-1599.
// v1.1 : L17 1700-1799, L18 1800-1899, L19 1900-1999, L20 2000-2099,
// L21 2100-2199, L22 2200-2299, L23 2300-2399, L24 2400-2499, L25 2500-2599.
package migrations

import "embed"

//go:embed *.sql
var Files embed.FS
