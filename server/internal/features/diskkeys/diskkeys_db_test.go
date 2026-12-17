package diskkeys

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/maxb1906/regie/proto"
	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/migrations"
)

// Test avec une vraie base, dans un schéma jetable :
//
//	REGIE_TEST_PG=postgres://regie:regie@localhost:5432/regie go test ./internal/features/diskkeys/
func testDeps(t *testing.T) *deps.Deps {
	url := os.Getenv("REGIE_TEST_PG")
	if url == "" {
		t.Skip("REGIE_TEST_PG non défini")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `DROP SCHEMA IF EXISTS regie_dktest CASCADE; CREATE SCHEMA regie_dktest`); err != nil {
		t.Fatal(err)
	}
	admin.Close()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = "regie_dktest"
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := core.Migrate(ctx, db, migrations.Files, log); err != nil {
		t.Fatal(err)
	}
	sec, err := core.NewSecrets(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	return &deps.Deps{DB: db, Secrets: sec, Log: log}
}

func TestReportEscrowAndRetire(t *testing.T) {
	d := testDeps(t)
	ctx := context.Background()
	const m = "33333333-3333-3333-3333-333333333333"
	if _, err := d.DB.Exec(ctx, `INSERT INTO machines(id, hostname, os) VALUES ($1, 'pc-chiffre', 'windows')`, m); err != nil {
		t.Fatal(err)
	}
	f := &feature{d: d}
	const pwA = "111111-222222-333333-444444-555555-666666-777777-888888"
	const pwB = "999999-888888-777777-666666-555555-444444-333333-222222"
	send := func(rep proto.DiskKeysReport) {
		b, _ := json.Marshal(rep)
		f.onReport(ctx, m, b)
	}
	vol := func(pw, id string) proto.DiskKeysReport {
		return proto.DiskKeysReport{OS: "windows", Supported: true, Volumes: []proto.DiskVolume{{Mount: "C:", Kind: "OperatingSystem", Status: "FullyEncrypted",
			Method: "XtsAes256", Protection: "On", Percent: 100, Keys: []proto.RecoveryKey{{ID: id, Password: pw}}}}}
	}
	send(vol(pwA, "KEY-A"))
	var enc []byte
	if err := d.DB.QueryRow(ctx, `SELECT password_enc FROM disk_keys WHERE machine_id=$1 AND key_id='KEY-A' AND retired_at IS NULL`, m).Scan(&enc); err != nil {
		t.Fatal("clé A non enregistrée : ", err)
	}
	if bytes.Contains(enc, []byte("111111")) {
		t.Fatal("clé stockée en clair")
	}
	if pw, err := d.Secrets.Open(enc); err != nil || string(pw) != pwA {
		t.Fatal("déchiffrement : ", err)
	}
	// Nouvelle clé : l'ancienne est marquée remplacée mais conservée.
	send(vol(pwB, "KEY-B"))
	var active, retired int
	_ = d.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE retired_at IS NULL), count(*) FILTER (WHERE retired_at IS NOT NULL) FROM disk_keys WHERE machine_id=$1`, m).Scan(&active, &retired)
	if active != 1 || retired != 1 {
		t.Fatalf("après remplacement : %d en vigueur, %d remplacée(s)", active, retired)
	}
	// La clé A réapparaît (protecteur toujours présent) : de nouveau en vigueur.
	rep := vol(pwB, "KEY-B")
	rep.Volumes[0].Keys = append(rep.Volumes[0].Keys, proto.RecoveryKey{ID: "KEY-A", Password: pwA})
	send(rep)
	_ = d.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE retired_at IS NULL) FROM disk_keys WHERE machine_id=$1`, m).Scan(&active)
	if active != 2 {
		t.Fatalf("clé A non réactivée : %d en vigueur", active)
	}
	// Collecte en échec : rien n'est retiré, l'erreur est gardée.
	send(proto.DiskKeysReport{OS: "windows", Supported: true, Error: "Accès refusé"})
	var errText string
	_ = d.DB.QueryRow(ctx, `SELECT error FROM disk_state WHERE machine_id=$1`, m).Scan(&errText)
	_ = d.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE retired_at IS NULL) FROM disk_keys WHERE machine_id=$1`, m).Scan(&active)
	if errText != "Accès refusé" || active != 2 {
		t.Fatalf("échec de collecte : erreur %q, %d clé(s) en vigueur", errText, active)
	}
	var vols int
	_ = d.DB.QueryRow(ctx, `SELECT count(*) FROM disk_volumes WHERE machine_id=$1 AND status='FullyEncrypted'`, m).Scan(&vols)
	if vols != 1 {
		t.Fatal("état du volume perdu après un échec de collecte")
	}
}
