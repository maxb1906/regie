// Package config : configuration à distance et politiques d'état désiré.
//
// Chaque type de réglage est un « provider » : Check (conforme ? état actuel)
// et Apply (corriger). Actions : get / test / set (items ponctuels) et
// apply_policies (récupère les politiques et les réconcilie). Tâche de fond :
// réconciliation toutes les PolicyMinutes. Rapport de conformité au serveur.
package config

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/maxb1906/regie/agent/internal/modules"
	"github.com/maxb1906/regie/proto"
)

func init() {
	modules.Register(proto.ModuleConfig, handle)
	modules.RegisterTask("config.policies", task)
}

// Provider : un type de réglage.
type Provider interface {
	// Check indique si l'état voulu est atteint et renvoie l'état actuel
	// (jamais de secret).
	Check(ctx context.Context, params json.RawMessage) (bool, any, error)
	// Apply corrige l'état.
	Apply(ctx context.Context, params json.RawMessage) error
}

// alwaysApply : providers dont Apply n'est pas vérifiable par Check (mot de passe).
var alwaysApply = map[string]bool{proto.ProviderAdminPassword: true}

var providers = map[string]Provider{
	proto.ProviderFile: fileProvider{},
}

func register(name string, p Provider) { providers[name] = p }

func handle(j *modules.Job, action string, payload json.RawMessage) (modules.Result, error) {
	switch action {
	case proto.ConfigApply:
		n, failed, err := reconcile(j, j.Env, j.Progressf)
		if err != nil {
			return modules.Result{}, err
		}
		return modules.Result{Output: fmt.Sprintf("%d politique(s) réconciliée(s), %d élément(s) non conforme(s)", n, failed), Failed: failed > 0}, nil
	case proto.ConfigGet, proto.ConfigTest, proto.ConfigSet:
		var req proto.ConfigRequest
		if err := json.Unmarshal(payload, &req); err != nil {
			return modules.Result{}, err
		}
		results := make([]proto.ConfigItemResult, 0, len(req.Items))
		bad := 0
		for _, it := range req.Items {
			r := runItem(j, it, action == proto.ConfigSet)
			if r.Error != "" || (action != proto.ConfigGet && !r.Compliant) {
				bad++
			}
			status := "conforme"
			switch {
			case r.Error != "":
				status = "erreur : " + r.Error
			case r.Changed:
				status = "corrigé"
			case !r.Compliant:
				status = "non conforme"
			}
			j.Progressf("[%s] %s", it.Provider, status)
			results = append(results, r)
		}
		return modules.Result{Data: results, Failed: bad > 0 && action != proto.ConfigGet,
			Output: fmt.Sprintf("%d élément(s), %d en écart ou en erreur", len(results), bad)}, nil
	}
	return modules.Result{}, fmt.Errorf("action inconnue %q", action)
}

// runItem vérifie (et corrige si fix) un élément.
func runItem(ctx context.Context, it proto.ConfigItem, fix bool) proto.ConfigItemResult {
	r := proto.ConfigItemResult{ID: it.ID, Provider: it.Provider}
	p, ok := providers[it.Provider]
	if !ok {
		r.Error = "type de réglage non pris en charge sur " + runtime.GOOS
		return r
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	compliant, cur, err := p.Check(ctx, it.Params)
	if err != nil && !(fix && alwaysApply[it.Provider]) {
		r.Error = err.Error()
		return r
	}
	if !compliant && fix {
		if err := p.Apply(ctx, it.Params); err != nil {
			r.Error = err.Error()
			r.Current = mustJSON(cur)
			return r
		}
		r.Changed = true
		if alwaysApply[it.Provider] {
			compliant, cur = true, map[string]any{"applied": true}
		} else {
			compliant, cur, err = p.Check(ctx, it.Params)
			if err != nil {
				r.Error = err.Error()
			}
		}
	}
	r.Compliant = compliant
	r.Current = mustJSON(cur)
	return r
}

func mustJSON(v any) json.RawMessage {
	if v == nil {
		return nil
	}
	b, _ := json.Marshal(v)
	return b
}

// ---------- Politiques ----------

var reconcileMu sync.Mutex

func fetchBundle(ctx context.Context, env modules.Env) (proto.PolicyBundle, error) {
	var b proto.PolicyBundle
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, env.GatewayURL()+"/agent/x/policies", nil)
	if err != nil {
		return b, err
	}
	resp, err := env.HTTP().Do(req)
	if err != nil {
		return b, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return b, fmt.Errorf("politiques : HTTP %d", resp.StatusCode)
	}
	err = json.NewDecoder(resp.Body).Decode(&b)
	return b, err
}

func reconcile(ctx context.Context, env modules.Env, logf func(string, ...any)) (int, int, error) {
	reconcileMu.Lock()
	defer reconcileMu.Unlock()
	b, err := fetchBundle(ctx, env)
	if err != nil {
		return 0, 0, err
	}
	rep := proto.PolicyCompliance{Revision: b.Revision, Results: []proto.PolicyComplianceResult{}}
	failed := 0
	for _, pol := range b.Policies {
		res := proto.PolicyComplianceResult{PolicyID: pol.PolicyID, Items: []proto.ConfigItemResult{}}
		for _, it := range pol.Items {
			r := runItem(ctx, it, pol.Enforce)
			if !r.Compliant || r.Error != "" {
				failed++
			}
			if logf != nil {
				state := "conforme"
				if r.Changed {
					state = "corrigé"
				}
				if !r.Compliant {
					state = "non conforme"
				}
				if r.Error != "" {
					state = "erreur : " + r.Error
				}
				logf("%s / %s : %s", pol.Name, it.Provider, state)
			}
			res.Items = append(res.Items, r)
		}
		rep.Results = append(rep.Results, res)
	}
	if len(b.Policies) > 0 {
		if err := env.Report(proto.ReportPolicyCompliance, rep); err != nil {
			return len(b.Policies), failed, err
		}
	}
	return len(b.Policies), failed, nil
}

func task(ctx context.Context, env modules.Env) {
	timer := time.NewTimer(90 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		_, _, _ = reconcile(ctx, env, nil)
		every := time.Duration(env.Ack().PolicyMinutes) * time.Minute
		if every < 5*time.Minute {
			every = 30 * time.Minute
		}
		timer.Reset(every)
	}
}

// ---------- Provider « file » (tous systèmes) ----------

type fileProvider struct{}

func (fileProvider) parse(raw json.RawMessage) (proto.FileParams, error) {
	var p proto.FileParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return p, err
	}
	if p.Path == "" || !filepath.IsAbs(p.Path) {
		return p, errors.New("chemin absolu requis")
	}
	if p.Ensure == "" {
		p.Ensure = "present"
	}
	return p, nil
}

func (f fileProvider) Check(_ context.Context, raw json.RawMessage) (bool, any, error) {
	p, err := f.parse(raw)
	if err != nil {
		return false, nil, err
	}
	b, err := os.ReadFile(p.Path)
	exists := err == nil
	cur := map[string]any{"exists": exists}
	if exists {
		sum := sha256.Sum256(b)
		cur["size"], cur["sha256"] = len(b), hex.EncodeToString(sum[:])
	}
	if p.Ensure == "absent" {
		return !exists, cur, nil
	}
	ok := exists && string(b) == p.Content
	if ok && p.Mode != "" && runtime.GOOS != "windows" {
		if fi, err := os.Stat(p.Path); err == nil {
			m, _ := strconv.ParseUint(p.Mode, 8, 32)
			ok = fi.Mode().Perm() == os.FileMode(m).Perm()
			cur["mode"] = fmt.Sprintf("%04o", fi.Mode().Perm())
		}
	}
	return ok, cur, nil
}

func (f fileProvider) Apply(_ context.Context, raw json.RawMessage) error {
	p, err := f.parse(raw)
	if err != nil {
		return err
	}
	if p.Ensure == "absent" {
		if err := os.Remove(p.Path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p.Path), 0o755); err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if p.Mode != "" {
		if m, err := strconv.ParseUint(p.Mode, 8, 32); err == nil {
			mode = os.FileMode(m)
		}
	}
	tmp := p.Path + ".regie-tmp"
	if err := os.WriteFile(tmp, []byte(p.Content), mode); err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(tmp, mode)
	}
	return os.Rename(tmp, p.Path)
}

// ---------- utilitaires ----------

func ensureOf(s string) string {
	if strings.EqualFold(s, "absent") {
		return "absent"
	}
	return "present"
}
