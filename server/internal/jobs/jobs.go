// Package jobs : file de jobs persistée et orchestrée. Un job vise des machines,
// des groupes ou des sites ; il est résolu en une cible (job_target) par machine.
// Les machines hors ligne sont mises en attente et servies à leur reconnexion.
//
// API Go utilisée par tous les lots fonctionnels :
//
//	jobs.Dispatch(ctx, jobs.Spec{Module: "exec", Action: "run", Payload: ..., Targets: ...})
//	jobs.Call(ctx, machineID, module, action, payload, timeout)   // RPC synchrone, non persisté
//	jobs.OnResult(module, func(ctx, jobs.Result))                  // post-traitement
package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/maxb1906/regie/proto"
	"github.com/maxb1906/regie/server/internal/agentgw"
	"github.com/maxb1906/regie/server/internal/audit"
	"github.com/maxb1906/regie/server/internal/core"
)

const maxOutput = 1 << 20 // 1 Mio de sortie conservée par cible

// Spec décrit un job à lancer.
type Spec struct {
	Module      string
	Action      string
	Description string
	Payload     any
	// Secret, s'il est fourni, produit pour chaque machine un objet JSON fusionné
	// dans le payload au moment de l'envoi. Il est stocké chiffré et jamais exposé.
	Secret         func(machineID string) (map[string]any, error)
	Targets        core.Targets
	TimeoutSeconds int
	// ExpiresIn : durée d'attente des machines hors ligne (défaut 7 jours).
	ExpiresIn time.Duration
	Source    string
}

// Result : résultat d'une cible, passé aux rappels OnResult.
type Result struct {
	JobID     string
	TargetID  string
	MachineID string
	Module    string
	Action    string
	Source    string
	Payload   json.RawMessage
	proto.JobResult
}

// Event : événement diffusé aux abonnés (suivi en direct).
type Event struct {
	Type      string `json:"type"` // progress | result | status
	TargetID  string `json:"target_id"`
	MachineID string `json:"machine_id"`
	Output    string `json:"output,omitempty"`
	Status    string `json:"status,omitempty"`
	ExitCode  *int   `json:"exit_code,omitempty"`
	Error     string `json:"error,omitempty"`
}

// Service : orchestrateur.
type Service struct {
	db    *pgxpool.Pool
	hub   *agentgw.Hub
	audit *audit.Log
	sec   *core.Secrets
	log   *slog.Logger

	hmu     sync.RWMutex
	results map[string][]func(context.Context, Result)

	rpcMu sync.Mutex
	rpc   map[string]chan proto.JobResult

	subMu sync.Mutex
	subs  map[string]map[chan Event]struct{}
}

// New crée le service et branche les gestionnaires du hub.
func New(db *pgxpool.Pool, hub *agentgw.Hub, a *audit.Log, sec *core.Secrets, log *slog.Logger) *Service {
	s := &Service{db: db, hub: hub, audit: a, sec: sec, log: log,
		results: map[string][]func(context.Context, Result){},
		rpc:     map[string]chan proto.JobResult{},
		subs:    map[string]map[chan Event]struct{}{},
	}
	hub.HandleType(proto.TypeJobProgress, s.handleProgress)
	hub.HandleType(proto.TypeJobResult, s.handleResult)
	hub.OnConnect(func(ctx context.Context, machineID string, _ proto.Hello) {
		s.Requeue(ctx, machineID)
		s.flushPending(ctx, machineID)
	})
	return s
}

// OnResult enregistre un rappel exécuté à chaque résultat d'une cible du module.
func (s *Service) OnResult(module string, fn func(context.Context, Result)) {
	s.hmu.Lock()
	defer s.hmu.Unlock()
	s.results[module] = append(s.results[module], fn)
}

// Dispatch crée le job, résout les cibles et envoie aux machines en ligne.
// Le contrôle RBAC des cibles est de la responsabilité de l'appelant
// (rbac.CheckTargets) ; Dispatch trace l'action dans l'audit.
func (s *Service) Dispatch(ctx context.Context, spec Spec) (string, error) {
	if spec.Module == "" || spec.Action == "" {
		return "", fmt.Errorf("module et action obligatoires")
	}
	if spec.Targets.Empty() {
		return "", core.ErrBadRequest("Aucune cible sélectionnée")
	}
	machines, err := core.ResolveTargets(ctx, s.db, spec.Targets)
	if err != nil {
		return "", err
	}
	if len(machines) == 0 {
		return "", core.ErrBadRequest("Le ciblage ne correspond à aucune machine")
	}
	if spec.TimeoutSeconds <= 0 {
		spec.TimeoutSeconds = 600
	}
	if spec.ExpiresIn <= 0 {
		spec.ExpiresIn = 7 * 24 * time.Hour
	}
	payload, err := json.Marshal(spec.Payload)
	if err != nil {
		return "", err
	}
	if spec.Payload == nil {
		payload = []byte("{}")
	}
	targetsJSON, _ := json.Marshal(spec.Targets)
	actor := core.ActorFrom(ctx)
	var createdBy any
	if actor.UserID != "" {
		createdBy = actor.UserID
	}
	var jobID string
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO jobs(module, action, description, payload, target_spec, timeout_seconds, expires_at, created_by, created_by_name, source, status)
			VALUES ($1,$2,$3,$4,$5,$6, now() + $7::interval, $8,$9,$10,'running') RETURNING id::text`,
			spec.Module, spec.Action, spec.Description, payload, targetsJSON, spec.TimeoutSeconds,
			fmt.Sprintf("%d seconds", int(spec.ExpiresIn.Seconds())), createdBy, actor.Username, spec.Source).Scan(&jobID); err != nil {
			return err
		}
		for _, m := range machines {
			var secret []byte
			if spec.Secret != nil {
				sv, err := spec.Secret(m)
				if err != nil {
					return err
				}
				if secret, err = s.sec.SealJSON(sv); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `INSERT INTO job_targets(job_id, machine_id, secret) VALUES ($1,$2,$3)`, jobID, m, secret); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if err := s.audit.Record(ctx, "job.dispatch", spec.Module+"/"+spec.Action, singleMachine(machines), map[string]any{
		"job_id": jobID, "description": spec.Description, "targets": spec.Targets, "machines": len(machines), "source": spec.Source,
	}); err != nil {
		return "", err
	}
	go func() {
		for _, m := range machines {
			if s.hub.Online(m) {
				s.flushPending(context.Background(), m)
			}
		}
	}()
	return jobID, nil
}

func singleMachine(ids []string) string {
	if len(ids) == 1 {
		return ids[0]
	}
	return ""
}

// flushPending envoie à une machine ses cibles en attente.
func (s *Service) flushPending(ctx context.Context, machineID string) {
	rows, err := s.db.Query(ctx, `SELECT t.id::text, j.module, j.action, j.payload, j.timeout_seconds, t.secret
		FROM job_targets t JOIN jobs j ON j.id = t.job_id
		WHERE t.machine_id = $1 AND t.status = 'pending' AND (j.expires_at IS NULL OR j.expires_at > now())
		ORDER BY j.created_at`, machineID)
	if err != nil {
		s.log.Error("lecture des jobs en attente", "err", err)
		return
	}
	type pend struct {
		id, module, action string
		payload            []byte
		timeout            int
		secret             []byte
	}
	var list []pend
	for rows.Next() {
		var p pend
		if err := rows.Scan(&p.id, &p.module, &p.action, &p.payload, &p.timeout, &p.secret); err == nil {
			list = append(list, p)
		}
	}
	rows.Close()
	for _, p := range list {
		payload := json.RawMessage(p.payload)
		if p.secret != nil {
			var extra map[string]any
			if err := s.sec.OpenJSON(p.secret, &extra); err != nil {
				s.finishTarget(ctx, p.id, proto.JobResult{JobID: p.id, Status: proto.StatusFailed, Error: "secret illisible"})
				continue
			}
			var base map[string]any
			_ = json.Unmarshal(p.payload, &base)
			if base == nil {
				base = map[string]any{}
			}
			for k, v := range extra {
				base[k] = v
			}
			payload, _ = json.Marshal(base)
		}
		// Réservation atomique : une seule instance envoie la cible.
		tag, err := s.db.Exec(ctx, `UPDATE job_targets SET status='sent', sent_at=now() WHERE id=$1 AND status='pending'`, p.id)
		if err != nil || tag.RowsAffected() == 0 {
			continue
		}
		req := proto.JobRequest{JobID: p.id, Module: p.module, Action: p.action, Payload: payload, TimeoutSeconds: p.timeout}
		if err := s.hub.SendTyped(machineID, proto.TypeJobRequest, req); err != nil {
			_, _ = s.db.Exec(ctx, `UPDATE job_targets SET status='pending', sent_at=NULL WHERE id=$1`, p.id)
			return
		}
		s.publishByTarget(ctx, p.id, Event{Type: "status", TargetID: p.id, MachineID: machineID, Status: proto.StatusSent})
	}
}

func (s *Service) handleProgress(ctx context.Context, machineID string, env proto.Envelope) {
	var p proto.JobProgress
	if env.Decode(&p) != nil || p.JobID == "" {
		return
	}
	if strings.HasPrefix(p.JobID, "rpc:") {
		return
	}
	_, err := s.db.Exec(ctx, `UPDATE job_targets SET status='running', started_at=coalesce(started_at, now()),
		output = CASE WHEN length(output) < $3 THEN output || $2 ELSE output END
		WHERE id=$1 AND machine_id=$4 AND status IN ('sent','running')`, p.JobID, p.Output, maxOutput, machineID)
	if err != nil {
		s.log.Error("progression de job", "err", err)
		return
	}
	s.publishByTarget(ctx, p.JobID, Event{Type: "progress", TargetID: p.JobID, MachineID: machineID, Output: p.Output})
}

func (s *Service) handleResult(ctx context.Context, machineID string, env proto.Envelope) {
	var res proto.JobResult
	if env.Decode(&res) != nil || res.JobID == "" {
		return
	}
	if strings.HasPrefix(res.JobID, "rpc:") {
		s.rpcMu.Lock()
		ch := s.rpc[res.JobID]
		s.rpcMu.Unlock()
		if ch != nil {
			select {
			case ch <- res:
			default:
			}
		}
		return
	}
	// Vérifie que la cible appartient bien à cette machine.
	var owner string
	if err := s.db.QueryRow(ctx, `SELECT machine_id::text FROM job_targets WHERE id=$1`, res.JobID).Scan(&owner); err != nil || owner != machineID {
		return
	}
	s.finishTarget(ctx, res.JobID, res)
}

func (s *Service) finishTarget(ctx context.Context, targetID string, res proto.JobResult) {
	if res.Status == "" {
		res.Status = proto.StatusFailed
	}
	if len(res.Output) > maxOutput {
		res.Output = res.Output[:maxOutput] + "\n… [sortie tronquée]"
	}
	var data any
	if len(res.Data) > 0 {
		data = res.Data
	}
	var r Result
	// Si l'agent a déjà streamé la sortie, on ne la duplique pas.
	err := s.db.QueryRow(ctx, `UPDATE job_targets SET status=$2, exit_code=$3,
			output = CASE WHEN $4 = '' THEN output WHEN output = '' THEN $4 ELSE output END,
			error=$5, data=$6, finished_at=now(), started_at=coalesce(started_at, sent_at, now()), secret=NULL
		WHERE id=$1 AND status IN ('pending','sent','running')
		RETURNING job_id::text, machine_id::text, output`,
		targetID, res.Status, res.ExitCode, res.Output, res.Error, data).Scan(&r.JobID, &r.MachineID, &res.Output)
	if err != nil {
		if !core.IsNoRows(err) {
			s.log.Error("résultat de job", "err", err)
		}
		return
	}
	_ = s.db.QueryRow(ctx, `SELECT module, action, source, payload FROM jobs WHERE id=$1`, r.JobID).Scan(&r.Module, &r.Action, &r.Source, &r.Payload)
	r.TargetID = targetID
	r.JobResult = res
	code := res.ExitCode
	s.publish(r.JobID, Event{Type: "result", TargetID: targetID, MachineID: r.MachineID, Status: res.Status, ExitCode: &code, Error: res.Error})
	s.refreshJobStatus(ctx, r.JobID)

	s.hmu.RLock()
	hooks := s.results[r.Module]
	s.hmu.RUnlock()
	for _, fn := range hooks {
		func() {
			defer func() {
				if p := recover(); p != nil {
					s.log.Error("panique dans OnResult", "module", r.Module, "panic", p)
				}
			}()
			fn(ctx, r)
		}()
	}
}

func (s *Service) refreshJobStatus(ctx context.Context, jobID string) {
	var total, done, ok int
	if err := s.db.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE finished_at IS NOT NULL), count(*) FILTER (WHERE status='success')
		FROM job_targets WHERE job_id=$1`, jobID).Scan(&total, &done, &ok); err != nil {
		return
	}
	if done < total {
		return
	}
	status := "success"
	switch {
	case ok == 0:
		status = "failed"
	case ok < total:
		status = "partial"
	}
	_, _ = s.db.Exec(ctx, `UPDATE jobs SET status=$2, finished_at=now() WHERE id=$1 AND finished_at IS NULL`, jobID, status)
	s.publish(jobID, Event{Type: "status", Status: status})
}

// Call exécute une action de façon synchrone sur une machine en ligne (non persistée).
// Utilisé pour l'explorateur de fichiers, les consultations rapides, etc.
func (s *Service) Call(ctx context.Context, machineID, module, action string, payload any, timeout time.Duration) (proto.JobResult, error) {
	if !s.hub.Online(machineID) {
		return proto.JobResult{}, core.ErrUnavailable("Machine hors ligne")
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return proto.JobResult{}, err
	}
	id := "rpc:" + proto.NewID()
	ch := make(chan proto.JobResult, 1)
	s.rpcMu.Lock()
	s.rpc[id] = ch
	s.rpcMu.Unlock()
	defer func() {
		s.rpcMu.Lock()
		delete(s.rpc, id)
		s.rpcMu.Unlock()
	}()
	req := proto.JobRequest{JobID: id, Module: module, Action: action, Payload: raw, TimeoutSeconds: int(timeout.Seconds())}
	if err := s.hub.SendTyped(machineID, proto.TypeJobRequest, req); err != nil {
		return proto.JobResult{}, core.ErrUnavailable("Machine hors ligne")
	}
	select {
	case res := <-ch:
		if res.Status != proto.StatusSuccess {
			msg := res.Error
			if msg == "" {
				msg = res.Output
			}
			return res, core.ErrBadRequest(msg)
		}
		return res, nil
	case <-time.After(timeout + 5*time.Second):
		_ = s.hub.SendTyped(machineID, proto.TypeJobCancel, proto.JobCancel{JobID: id})
		return proto.JobResult{}, core.ErrUnavailable("L'agent n'a pas répondu à temps")
	case <-ctx.Done():
		_ = s.hub.SendTyped(machineID, proto.TypeJobCancel, proto.JobCancel{JobID: id})
		return proto.JobResult{}, ctx.Err()
	}
}

// Cancel annule les cibles non terminées d'un job.
func (s *Service) Cancel(ctx context.Context, jobID string) (int, error) {
	rows, err := s.db.Query(ctx, `UPDATE job_targets SET status='cancelled', finished_at=now(), error='Annulé par ' || $2, secret=NULL
		WHERE job_id=$1 AND status IN ('pending','sent','running') RETURNING id::text, machine_id::text`, jobID, core.ActorFrom(ctx).Username)
	if err != nil {
		return 0, err
	}
	n := 0
	for rows.Next() {
		var tid, mid string
		if rows.Scan(&tid, &mid) == nil {
			_ = s.hub.SendTyped(mid, proto.TypeJobCancel, proto.JobCancel{JobID: tid})
			s.publish(jobID, Event{Type: "result", TargetID: tid, MachineID: mid, Status: proto.StatusCancelled})
			n++
		}
	}
	rows.Close()
	s.refreshJobStatus(ctx, jobID)
	return n, s.audit.Record(ctx, "job.cancel", jobID, "", map[string]any{"targets": n})
}

// Maintain : expiration des cibles hors ligne et détection des délais dépassés.
func (s *Service) Maintain(ctx context.Context) {
	rows, err := s.db.Query(ctx, `UPDATE job_targets t SET status='failed', finished_at=now(), error='Machine restée hors ligne jusqu''à expiration du job', secret=NULL
		FROM jobs j WHERE j.id = t.job_id AND t.status='pending' AND j.expires_at < now() RETURNING t.job_id::text`)
	if err == nil {
		s.refreshFromRows(ctx, rows)
	}
	rows, err = s.db.Query(ctx, `UPDATE job_targets t SET status='timeout', finished_at=now(), error='Délai d''exécution dépassé', secret=NULL
		FROM jobs j WHERE j.id = t.job_id AND t.status IN ('sent','running')
		AND t.sent_at + make_interval(secs => j.timeout_seconds + 120) < now() RETURNING t.job_id::text`)
	if err == nil {
		s.refreshFromRows(ctx, rows)
	}
}

func (s *Service) refreshFromRows(ctx context.Context, rows pgx.Rows) {
	seen := map[string]bool{}
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			seen[id] = true
		}
	}
	rows.Close()
	for id := range seen {
		s.refreshJobStatus(ctx, id)
	}
}

// Requeue : une machine qui se reconnecte sans avoir rendu un résultat (agent
// redémarré) voit ses cibles « sent » repasser en attente.
func (s *Service) Requeue(ctx context.Context, machineID string) {
	_, _ = s.db.Exec(ctx, `UPDATE job_targets SET status='pending', sent_at=NULL
		WHERE machine_id=$1 AND status='sent' AND sent_at < now() - interval '30 seconds'`, machineID)
}

// Subscribe s'abonne aux événements d'un job.
func (s *Service) Subscribe(jobID string) (chan Event, func()) {
	ch := make(chan Event, 256)
	s.subMu.Lock()
	if s.subs[jobID] == nil {
		s.subs[jobID] = map[chan Event]struct{}{}
	}
	s.subs[jobID][ch] = struct{}{}
	s.subMu.Unlock()
	return ch, func() {
		s.subMu.Lock()
		delete(s.subs[jobID], ch)
		if len(s.subs[jobID]) == 0 {
			delete(s.subs, jobID)
		}
		s.subMu.Unlock()
	}
}

func (s *Service) publish(jobID string, ev Event) {
	s.subMu.Lock()
	defer s.subMu.Unlock()
	for ch := range s.subs[jobID] {
		select {
		case ch <- ev:
		default:
		}
	}
}

func (s *Service) publishByTarget(ctx context.Context, targetID string, ev Event) {
	s.subMu.Lock()
	empty := len(s.subs) == 0
	s.subMu.Unlock()
	if empty {
		return
	}
	var jobID string
	if s.db.QueryRow(ctx, `SELECT job_id::text FROM job_targets WHERE id=$1`, targetID).Scan(&jobID) == nil {
		s.publish(jobID, ev)
	}
}
