// Package shell (lot L8) : terminal interactif dans le navigateur et explorateur
// de fichiers distant. Le terminal passe par un flux stream.* multiplexé sur la
// connexion de l'agent ; chaque session est tracée (audit + transcription).
package shell

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/go-chi/chi/v5"

	"github.com/maxb1906/regie/proto"
	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/internal/rbac"
)

func init() {
	deps.Add(deps.Feature{Name: "shell", Order: 30, Register: register})
}

type feature struct{ d *deps.Deps }

func register(r chi.Router, d *deps.Deps) {
	f := &feature{d: d}
	r.With(rbac.Require("terminal.use")).Get("/api/machines/{id}/terminal", f.terminal)
	r.With(rbac.Require("machines.read")).Get("/api/machines/{id}/terminal-sessions", f.sessions)
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("files.read"))
		r.Get("/api/machines/{id}/files", f.list)
		r.Get("/api/machines/{id}/files/stat", f.stat)
		r.Get("/api/machines/{id}/files/download", f.download)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("files.write"))
		r.Post("/api/machines/{id}/files/mkdir", f.simple(proto.FilesMkdir, "files.mkdir"))
		r.Post("/api/machines/{id}/files/rename", f.simple(proto.FilesRename, "files.rename"))
		r.Post("/api/machines/{id}/files/delete", f.simple(proto.FilesDelete, "files.delete"))
		r.Post("/api/machines/{id}/files/upload", f.upload)
	})
}

func (f *feature) machine(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := chi.URLParam(r, "id")
	if err := rbac.CheckMachine(r.Context(), f.d.DB, rbac.From(r.Context()), id); err != nil {
		core.Fail(w, r, err)
		return "", false
	}
	return id, true
}

// ---------- Terminal ----------

type control struct {
	Type string `json:"type"`
	Cols int    `json:"cols"`
	Rows int    `json:"rows"`
}

func (f *feature) terminal(w http.ResponseWriter, r *http.Request) {
	machineID, ok := f.machine(w, r)
	if !ok {
		return
	}
	if !f.d.Hub.Online(machineID) {
		core.Fail(w, r, core.ErrUnavailable("Machine hors ligne"))
		return
	}
	// Accept vérifie que l'origine est celle de la console (protection CSRF/CSWSH).
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ctx := r.Context()
	cols, _ := strconv.Atoi(r.URL.Query().Get("cols"))
	rows, _ := strconv.Atoi(r.URL.Query().Get("rows"))
	if cols <= 0 {
		cols = 120
	}
	if rows <= 0 {
		rows = 32
	}
	st, err := f.d.Hub.OpenStream(machineID, proto.StreamShell, proto.ShellParams{Cols: cols, Rows: rows, Shell: r.URL.Query().Get("shell")})
	if err != nil {
		ws.Close(websocket.StatusInternalError, "ouverture du terminal impossible")
		return
	}
	defer st.Close()

	p := rbac.From(ctx)
	var sessionID string
	dir := f.d.Cfg.Path("sessions", time.Now().Format("2006-01"))
	_ = os.MkdirAll(dir, 0o750)
	_ = f.d.DB.QueryRow(ctx, `INSERT INTO terminal_sessions(machine_id, user_id, username) VALUES ($1,$2,$3) RETURNING id::text`,
		machineID, p.UserID, p.Username).Scan(&sessionID)
	transcriptPath := filepath.Join(dir, sessionID+".log")
	transcript, _ := os.OpenFile(transcriptPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o640)
	if transcript != nil {
		defer transcript.Close()
		fmt.Fprintf(transcript, "# Régie - session terminal %s\n# utilisateur : %s - machine : %s - début : %s\n", sessionID, p.Username, machineID, time.Now().Format(time.RFC3339))
	}
	_ = f.d.Audit.Record(ctx, "terminal.open", sessionID, machineID, map[string]any{"session_id": sessionID})

	var in, out atomic.Int64
	defer func() {
		ectx := context.WithoutCancel(ctx)
		_, _ = f.d.DB.Exec(ectx, `UPDATE terminal_sessions SET ended_at=now(), bytes_in=$2, bytes_out=$3, transcript=$4 WHERE id=$1`,
			sessionID, in.Load(), out.Load(), transcriptPath)
		_ = f.d.Audit.Record(ectx, "terminal.close", sessionID, machineID, map[string]any{"bytes_in": in.Load(), "bytes_out": out.Load(), "transcript": transcriptPath})
	}()

	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	// Agent → navigateur.
	go func() {
		defer cancel()
		for b := range st.Recv {
			out.Add(int64(len(b)))
			if transcript != nil {
				_, _ = transcript.Write(b)
			}
			if err := ws.Write(cctx, websocket.MessageBinary, b); err != nil {
				return
			}
		}
		_ = ws.Write(cctx, websocket.MessageText, []byte(`{"type":"closed","reason":`+strconv.Quote(st.Reason)+`}`))
		ws.Close(websocket.StatusNormalClosure, "")
	}()
	// Navigateur → agent.
	for {
		typ, b, err := ws.Read(cctx)
		if err != nil {
			return
		}
		if typ == websocket.MessageText {
			var c control
			if json.Unmarshal(b, &c) == nil && c.Type == "resize" && c.Cols > 0 && c.Rows > 0 {
				_ = st.Resize(c.Cols, c.Rows)
			}
			continue
		}
		in.Add(int64(len(b)))
		if err := st.Write(b); err != nil {
			return
		}
	}
}

func (f *feature) sessions(w http.ResponseWriter, r *http.Request) {
	machineID, ok := f.machine(w, r)
	if !ok {
		return
	}
	rows, err := f.d.DB.Query(r.Context(), `SELECT id::text, username, started_at, ended_at, bytes_in, bytes_out FROM terminal_sessions
		WHERE machine_id=$1 ORDER BY started_at DESC LIMIT 100`, machineID)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	type sess struct {
		ID       string     `json:"id"`
		Username string     `json:"username"`
		Started  time.Time  `json:"started_at"`
		Ended    *time.Time `json:"ended_at"`
		In       int64      `json:"bytes_in"`
		Out      int64      `json:"bytes_out"`
	}
	out := []sess{}
	for rows.Next() {
		var s sess
		if err := rows.Scan(&s.ID, &s.Username, &s.Started, &s.Ended, &s.In, &s.Out); err != nil {
			core.Fail(w, r, err)
			return
		}
		out = append(out, s)
	}
	core.OK(w, out)
}

// ---------- Fichiers ----------

func (f *feature) call(r *http.Request, machineID, action string, req proto.FilesRequest, timeout time.Duration) (proto.JobResult, error) {
	return f.d.Jobs.Call(r.Context(), machineID, proto.ModuleFiles, action, req, timeout)
}

func (f *feature) list(w http.ResponseWriter, r *http.Request) {
	machineID, ok := f.machine(w, r)
	if !ok {
		return
	}
	path := r.URL.Query().Get("path")
	action := proto.FilesList
	if path == "" {
		action = proto.FilesRoots
	}
	res, err := f.call(r, machineID, action, proto.FilesRequest{Path: path}, 30*time.Second)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(res.Data)
}

func (f *feature) stat(w http.ResponseWriter, r *http.Request) {
	machineID, ok := f.machine(w, r)
	if !ok {
		return
	}
	res, err := f.call(r, machineID, proto.FilesStat, proto.FilesRequest{Path: r.URL.Query().Get("path")}, 30*time.Second)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(res.Data)
}

func (f *feature) simple(action, auditAction string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		machineID, ok := f.machine(w, r)
		if !ok {
			return
		}
		var req proto.FilesRequest
		if err := core.Decode(r, &req); err != nil {
			core.Fail(w, r, err)
			return
		}
		if strings.TrimSpace(req.Path) == "" {
			core.Fail(w, r, core.ErrBadRequest("Chemin obligatoire"))
			return
		}
		if err := f.d.Audit.Record(r.Context(), auditAction, req.Path, machineID, map[string]any{"new_path": req.NewPath, "recursive": req.Recursive}); err != nil {
			core.Fail(w, r, err)
			return
		}
		if _, err := f.call(r, machineID, action, req, 2*time.Minute); err != nil {
			core.Fail(w, r, err)
			return
		}
		core.OK(w, map[string]any{"ok": true})
	}
}

// download : lecture par blocs de 512 Kio relayée au navigateur. Range simple
// (bytes=N-) pris en charge pour la reprise.
func (f *feature) download(w http.ResponseWriter, r *http.Request) {
	machineID, ok := f.machine(w, r)
	if !ok {
		return
	}
	path := r.URL.Query().Get("path")
	statRes, err := f.call(r, machineID, proto.FilesStat, proto.FilesRequest{Path: path}, 30*time.Second)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	var entry proto.FileEntry
	_ = json.Unmarshal(statRes.Data, &entry)
	if entry.IsDir {
		core.Fail(w, r, core.ErrBadRequest("Impossible de télécharger un dossier"))
		return
	}
	var offset int64
	if rg := r.Header.Get("Range"); strings.HasPrefix(rg, "bytes=") && strings.HasSuffix(rg, "-") {
		offset, _ = strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(rg, "bytes="), "-"), 10, 64)
		if offset < 0 || offset > entry.Size {
			offset = 0
		}
	}
	if err := f.d.Audit.Record(r.Context(), "files.download", path, machineID, map[string]any{"size": entry.Size, "offset": offset}); err != nil {
		core.Fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", entry.Name))
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Length", strconv.FormatInt(entry.Size-offset, 10))
	if offset > 0 {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", offset, entry.Size-1, entry.Size))
		w.WriteHeader(http.StatusPartialContent)
	}
	for offset < entry.Size {
		res, err := f.call(r, machineID, proto.FilesRead, proto.FilesRequest{Path: path, Offset: offset, Length: proto.FilesChunkBytes}, time.Minute)
		if err != nil {
			return
		}
		var rr proto.FilesReadResult
		if json.Unmarshal(res.Data, &rr) != nil || len(rr.Data) == 0 {
			return
		}
		if _, err := w.Write(rr.Data); err != nil {
			return
		}
		offset += int64(len(rr.Data))
		if rr.EOF {
			return
		}
	}
}

// upload : le corps brut est envoyé par blocs. ?path=<chemin complet du fichier>
// &offset=N pour reprendre un envoi interrompu (le fichier est tronqué si offset=0).
func (f *feature) upload(w http.ResponseWriter, r *http.Request) {
	machineID, ok := f.machine(w, r)
	if !ok {
		return
	}
	path := r.URL.Query().Get("path")
	if strings.TrimSpace(path) == "" {
		core.Fail(w, r, core.ErrBadRequest("Chemin de destination obligatoire"))
		return
	}
	offset, _ := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if offset < 0 {
		offset = 0
	}
	if err := f.d.Audit.Record(r.Context(), "files.upload", path, machineID, map[string]any{"size": r.ContentLength, "offset": offset}); err != nil {
		core.Fail(w, r, err)
		return
	}
	body := http.MaxBytesReader(w, r.Body, 4<<30)
	buf := make([]byte, proto.FilesChunkBytes)
	first := true
	written := offset
	for {
		n, rerr := io.ReadFull(body, buf)
		if n > 0 || first {
			req := proto.FilesRequest{Path: path, Offset: written, Data: buf[:n], Truncate: first && offset == 0}
			if _, err := f.call(r, machineID, proto.FilesWrite, req, time.Minute); err != nil {
				core.Fail(w, r, fmt.Errorf("écriture à l'octet %d : %w", written, err))
				return
			}
			written += int64(n)
			first = false
		}
		if rerr == io.EOF || rerr == io.ErrUnexpectedEOF {
			break
		}
		if rerr != nil {
			core.Fail(w, r, core.ErrBadRequest(fmt.Sprintf("envoi interrompu à l'octet %d : reprenez avec offset=%d", written, written)))
			return
		}
	}
	core.OK(w, map[string]any{"ok": true, "size": written})
}
