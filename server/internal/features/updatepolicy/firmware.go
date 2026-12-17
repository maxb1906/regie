package updatepolicy

import (
	"context"
	"fmt"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/go-chi/chi/v5"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/features/monitoring"
)

// CompareVersions compare deux versions « naturellement » (1.10 > 1.9,
// A12 > A9, 15.0(2)SE11 > 15.0(2)SE9). Renvoie -1, 0 ou 1.
func CompareVersions(a, b string) int {
	split := func(s string) []string {
		var out []string
		var cur strings.Builder
		digit := false
		flush := func() {
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
		}
		for _, r := range strings.ToLower(strings.TrimSpace(s)) {
			switch {
			case unicode.IsDigit(r):
				if !digit {
					flush()
				}
				digit = true
				cur.WriteRune(r)
			case unicode.IsLetter(r):
				if digit {
					flush()
				}
				digit = false
				cur.WriteRune(r)
			default:
				flush()
				digit = false
			}
		}
		flush()
		return out
	}
	x, y := split(a), split(b)
	for i := 0; i < len(x) || i < len(y); i++ {
		// Segment en trop : un suffixe alphabétique marque une préversion (1.0b < 1.0).
		if i >= len(x) {
			if _, err := strconv.Atoi(y[i]); err != nil {
				return 1
			}
			return -1
		}
		if i >= len(y) {
			if _, err := strconv.Atoi(x[i]); err != nil {
				return -1
			}
			return 1
		}
		nx, ex := strconv.Atoi(x[i])
		ny, ey := strconv.Atoi(y[i])
		switch {
		case ex == nil && ey == nil:
			if nx != ny {
				if nx < ny {
					return -1
				}
				return 1
			}
		case ex == nil:
			return 1 // nombre > lettre (1.0 > 1.0b)
		case ey == nil:
			return -1
		default:
			if c := strings.Compare(x[i], y[i]); c != 0 {
				return c
			}
		}
	}
	return 0
}

// MatchPattern : motif insensible à la casse avec « * ».
func MatchPattern(pattern, s string) bool {
	pattern = strings.ToLower(strings.TrimSpace(pattern))
	if pattern == "" || pattern == "*" {
		return true
	}
	ok, err := path.Match(strings.NewReplacer("?", "\\?", "[", "\\[").Replace(pattern), strings.ToLower(strings.TrimSpace(s)))
	return err == nil && ok
}

type target struct {
	ID, Manufacturer, Model, Kind, Version, Notes string
}

func (f *feature) targets(ctx context.Context) ([]target, error) {
	rows, err := f.d.DB.Query(ctx, `SELECT id::text, manufacturer, model, kind, target_version, notes FROM firmware_targets ORDER BY manufacturer, model`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []target{}
	for rows.Next() {
		var t target
		if rows.Scan(&t.ID, &t.Manufacturer, &t.Model, &t.Kind, &t.Version, &t.Notes) == nil {
			out = append(out, t)
		}
	}
	return out, rows.Err()
}

func (f *feature) listFirmware(w http.ResponseWriter, r *http.Request) {
	l, err := f.targets(r.Context())
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	out := []map[string]any{}
	for _, t := range l {
		out = append(out, map[string]any{"id": t.ID, "manufacturer": t.Manufacturer, "model": t.Model, "kind": t.Kind, "target_version": t.Version, "notes": t.Notes})
	}
	core.OK(w, out)
}

func (f *feature) saveFirmware(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Manufacturer  string `json:"manufacturer"`
		Model         string `json:"model"`
		Kind          string `json:"kind"`
		TargetVersion string `json:"target_version"`
		Notes         string `json:"notes"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if strings.TrimSpace(in.Model) == "" || strings.TrimSpace(in.TargetVersion) == "" {
		core.Fail(w, r, core.ErrBadRequest("Modèle et version cible obligatoires"))
		return
	}
	if in.Kind != "bios" {
		in.Kind = "firmware"
	}
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	var err error
	if id == "" {
		err = f.d.DB.QueryRow(ctx, `INSERT INTO firmware_targets(manufacturer, model, kind, target_version, notes) VALUES ($1,$2,$3,$4,$5) RETURNING id::text`,
			strings.TrimSpace(in.Manufacturer), strings.TrimSpace(in.Model), in.Kind, strings.TrimSpace(in.TargetVersion), in.Notes).Scan(&id)
	} else {
		_, err = f.d.DB.Exec(ctx, `UPDATE firmware_targets SET manufacturer=$2, model=$3, kind=$4, target_version=$5, notes=$6 WHERE id::text=$1`,
			id, strings.TrimSpace(in.Manufacturer), strings.TrimSpace(in.Model), in.Kind, strings.TrimSpace(in.TargetVersion), in.Notes)
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(ctx, "updatepolicy.firmware_save", in.Manufacturer+" "+in.Model, "", map[string]any{"kind": in.Kind, "target": in.TargetVersion})
	core.OK(w, map[string]any{"id": id})
}

func (f *feature) deleteFirmware(w http.ResponseWriter, r *http.Request) {
	if _, err := f.d.DB.Exec(r.Context(), `DELETE FROM firmware_targets WHERE id::text=$1`, chi.URLParam(r, "id")); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "updatepolicy.firmware_delete", chi.URLParam(r, "id"), "", nil)
	core.OK(w, map[string]any{"ok": true})
}

// FirmwareRow : conformité d'un CI vis-à-vis d'une version cible.
type FirmwareRow struct {
	CIID         string `json:"ci_id"`
	CIName       string `json:"ci_name"`
	ClassID      string `json:"class_id"`
	Manufacturer string `json:"manufacturer"`
	Model        string `json:"model"`
	Kind         string `json:"kind"`
	Current      string `json:"current"`
	Target       string `json:"target"`
	TargetID     string `json:"target_id"`
	State        string `json:"state"` // ok | outdated | unknown
}

func (f *feature) firmwareRows(ctx context.Context) ([]FirmwareRow, error) {
	tg, err := f.targets(ctx)
	if err != nil || len(tg) == 0 {
		return []FirmwareRow{}, err
	}
	rows, err := f.d.DB.Query(ctx, `SELECT id::text, name, class_id, manufacturer, model, coalesce(attrs->>'firmware',''), coalesce(attrs->>'bios','')
		FROM cis WHERE class_id IN ('workstation','server','network','peripheral') AND status <> 'retired' AND model <> '' ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FirmwareRow{}
	for rows.Next() {
		var id, name, class, man, model, fw, bios string
		if rows.Scan(&id, &name, &class, &man, &model, &fw, &bios) != nil {
			continue
		}
		for _, t := range tg {
			if !MatchPattern(t.Manufacturer, man) || !MatchPattern(t.Model, model) {
				continue
			}
			cur := fw
			if t.Kind == "bios" {
				cur = bios
				// « Dell Inc. 1.21.0 » : garder la dernière partie numérique.
				if fs := strings.Fields(cur); len(fs) > 1 {
					cur = fs[len(fs)-1]
				}
			}
			row := FirmwareRow{CIID: id, CIName: name, ClassID: class, Manufacturer: man, Model: model, Kind: t.Kind, Current: cur, Target: t.Version, TargetID: t.ID, State: "unknown"}
			if cur != "" {
				if CompareVersions(cur, t.Version) < 0 {
					row.State = "outdated"
				} else {
					row.State = "ok"
				}
			}
			out = append(out, row)
			break
		}
	}
	return out, rows.Err()
}

func (f *feature) firmwareCompliance(w http.ResponseWriter, r *http.Request) {
	l, err := f.firmwareRows(r.Context())
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, l)
}

// checkFirmware notifie une fois chaque CI resté sous la version cible.
func (f *feature) checkFirmware(ctx context.Context) {
	st := f.settings(ctx)
	l, err := f.firmwareRows(ctx)
	if err != nil {
		return
	}
	var lines []string
	for _, x := range l {
		if x.State != "outdated" {
			continue
		}
		tag, err := f.d.DB.Exec(ctx, `INSERT INTO firmware_notices(ci_id, target_id, version) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, x.CIID, x.TargetID, x.Current)
		if err == nil && tag.RowsAffected() > 0 {
			lines = append(lines, fmt.Sprintf("- %s (%s %s) : %s %s, cible %s", x.CIName, x.Manufacturer, x.Model, x.Kind, x.Current, x.Target))
		}
	}
	if len(lines) == 0 || len(st.FirmwareChannelIDs) == 0 {
		return
	}
	if n, ok := f.d.Service("notifier").(*monitoring.Notifier); ok {
		n.SendToChannels(ctx, st.FirmwareChannelIDs, monitoring.Notification{Title: fmt.Sprintf("Firmware à mettre à jour (%d équipement(s))", len(lines)),
			Message: strings.Join(lines, "\n"), Severity: "warning", State: "open", URL: strings.TrimRight(f.d.Cfg.PublicURL, "/") + "/updates/firmware", Time: time.Now()})
	}
}
