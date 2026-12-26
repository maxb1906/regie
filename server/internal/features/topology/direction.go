package topology

// Sens des liens réseau (1.7) : chaque lien a un amont, l'appareil qui fournit
// le réseau. topo_links range ses extrémités par identifiant : leur ordre ne dit
// rien du sens.

// linkRelationSQL : relation « branché sur » sûre entre les deux CI d'un lien.
// 1 : b est en amont. -1 : a. 0 : aucune, ou des relations qui se contredisent.
const linkRelationSQL = `coalesce((SELECT CASE WHEN bool_and(r.source_id=l.a_ci) THEN 1 WHEN bool_and(r.source_id=l.b_ci) THEN -1 ELSE 0 END
	FROM ci_relations r WHERE r.type='connected_to' AND NOT r.verify_dir
	AND ((r.source_id=l.a_ci AND r.target_id=l.b_ci) OR (r.source_id=l.b_ci AND r.target_id=l.a_ci))), 0)`

// linkUpstream donne l'extrémité amont d'un lien (source = a, target = b) : le
// choix de l'opérateur, puis la relation de la CMDB, puis le type des appareils.
// relation et rank valent 1 si b est en amont, -1 si a l'est, 0 sans avis.
// Sans aucun avis, le sens est à vérifier.
func linkUpstream(upSide string, relation, rank int) (upstream string, verify bool) {
	switch {
	case upSide == "a":
		return "source", false
	case upSide == "b":
		return "target", false
	}
	for _, dir := range []int{relation, rank} {
		if dir < 0 {
			return "source", false
		}
		if dir > 0 {
			return "target", false
		}
	}
	return "target", true
}
