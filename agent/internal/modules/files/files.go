// Package files : explorateur de fichiers distant (lister, téléverser,
// télécharger par blocs avec reprise, renommer, supprimer, créer un dossier).
package files

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/maxb1906/regie/agent/internal/modules"
	"github.com/maxb1906/regie/proto"
)

func init() {
	modules.Register(proto.ModuleFiles, handle)
}

func handle(j *modules.Job, action string, payload json.RawMessage) (modules.Result, error) {
	var req proto.FilesRequest
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &req); err != nil {
			return modules.Result{}, err
		}
	}
	if action != proto.FilesRoots {
		if req.Path == "" {
			return modules.Result{}, errors.New("chemin manquant")
		}
		req.Path = filepath.Clean(req.Path)
		if !filepath.IsAbs(req.Path) {
			return modules.Result{}, errors.New("chemin absolu requis")
		}
	}
	var (
		data any
		err  error
	)
	switch action {
	case proto.FilesRoots:
		data = roots()
	case proto.FilesList:
		data, err = list(req.Path)
	case proto.FilesStat:
		var fi os.FileInfo
		if fi, err = os.Stat(req.Path); err == nil {
			data = entry(req.Path, fi)
		}
	case proto.FilesMkdir:
		err = os.MkdirAll(req.Path, 0o755)
	case proto.FilesRename:
		if req.NewPath == "" || !filepath.IsAbs(req.NewPath) {
			return modules.Result{}, errors.New("nouveau chemin absolu requis")
		}
		err = os.Rename(req.Path, filepath.Clean(req.NewPath))
	case proto.FilesDelete:
		if isRoot(req.Path) {
			return modules.Result{}, errors.New("suppression d'une racine refusée")
		}
		if req.Recursive {
			err = os.RemoveAll(req.Path)
		} else {
			err = os.Remove(req.Path)
		}
	case proto.FilesRead:
		data, err = read(req)
	case proto.FilesWrite:
		data, err = write(req)
	default:
		return modules.Result{}, fmt.Errorf("action inconnue %q", action)
	}
	if err != nil {
		return modules.Result{}, err
	}
	return modules.Result{Data: data}, nil
}

func isRoot(p string) bool {
	return filepath.Dir(p) == p
}

func roots() []proto.FileEntry {
	out := []proto.FileEntry{}
	if runtime.GOOS == "windows" {
		for c := 'A'; c <= 'Z'; c++ {
			p := string(c) + `:\`
			if fi, err := os.Stat(p); err == nil {
				e := entry(p, fi)
				e.Name = string(c) + ":"
				out = append(out, e)
			}
		}
		return out
	}
	if fi, err := os.Stat("/"); err == nil {
		e := entry("/", fi)
		e.Name = "/"
		out = append(out, e)
	}
	return out
}

func entry(path string, fi os.FileInfo) proto.FileEntry {
	return proto.FileEntry{Name: fi.Name(), Path: path, IsDir: fi.IsDir(), Size: fi.Size(), Mode: fi.Mode().String(), ModTime: fi.ModTime().Unix()}
}

func list(path string) (proto.FilesListResult, error) {
	des, err := os.ReadDir(path)
	if err != nil {
		return proto.FilesListResult{}, err
	}
	res := proto.FilesListResult{Path: path, Entries: make([]proto.FileEntry, 0, len(des))}
	for _, d := range des {
		full := filepath.Join(path, d.Name())
		fi, err := d.Info()
		if err != nil {
			res.Entries = append(res.Entries, proto.FileEntry{Name: d.Name(), Path: full, IsDir: d.IsDir()})
			continue
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			if st, err := os.Stat(full); err == nil {
				e := entry(full, st)
				e.Name = d.Name()
				e.Mode = "L" + e.Mode
				res.Entries = append(res.Entries, e)
				continue
			}
		}
		res.Entries = append(res.Entries, entry(full, fi))
	}
	slices.SortFunc(res.Entries, func(a, b proto.FileEntry) int {
		if a.IsDir != b.IsDir {
			if a.IsDir {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return res, nil
}

func read(req proto.FilesRequest) (proto.FilesReadResult, error) {
	f, err := os.Open(req.Path)
	if err != nil {
		return proto.FilesReadResult{}, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return proto.FilesReadResult{}, err
	}
	if fi.IsDir() {
		return proto.FilesReadResult{}, errors.New("c'est un dossier")
	}
	n := req.Length
	if n <= 0 || n > proto.FilesChunkBytes {
		n = proto.FilesChunkBytes
	}
	buf := make([]byte, n)
	got, err := f.ReadAt(buf, req.Offset)
	if err != nil && !errors.Is(err, io.EOF) {
		return proto.FilesReadResult{}, err
	}
	return proto.FilesReadResult{Data: buf[:got], EOF: req.Offset+int64(got) >= fi.Size(), Size: fi.Size()}, nil
}

func write(req proto.FilesRequest) (map[string]any, error) {
	if len(req.Data) > proto.FilesChunkBytes*2 {
		return nil, errors.New("bloc trop gros")
	}
	flags := os.O_CREATE | os.O_WRONLY
	if req.Offset == 0 && req.Truncate {
		flags |= os.O_TRUNC
	}
	if err := os.MkdirAll(filepath.Dir(req.Path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(req.Path, flags, 0o644)
	if err != nil {
		return nil, err
	}
	if _, err := f.WriteAt(req.Data, req.Offset); err != nil {
		f.Close()
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	return map[string]any{"written": len(req.Data), "offset": req.Offset + int64(len(req.Data))}, nil
}
