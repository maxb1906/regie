package discovery

import "github.com/gosnmp/gosnmp"

// NewSNMPClient prépare un client SNMP (v2c ou v3) : réutilisé par la collecte
// de topologie (L22). L'appelant fait Connect puis ferme Conn.
func NewSNMPClient(ip string, c SNMPCred) *gosnmp.GoSNMP { return newSNMP(ip, c) }

// PDUString rend la valeur texte d'une variable SNMP.
func PDUString(p gosnmp.SnmpPDU) string { return pduString(p) }
