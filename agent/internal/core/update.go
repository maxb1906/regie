package core

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/maxb1906/regie/proto"
)

// selfUpdate télécharge, vérifie (SHA-256 + signature ed25519 de l'instance) et
// remplace le binaire, puis quitte : le gestionnaire de services relance l'agent.
func (a *Agent) selfUpdate(ctx context.Context, u proto.AgentUpdate) {
	if u.Version == Version {
		return
	}
	if err := a.applyUpdate(ctx, u); err != nil {
		a.log.Error("mise à jour de l'agent refusée", "version", u.Version, "err", err)
		return
	}
	a.log.Info("agent mis à jour, redémarrage", "de", Version, "vers", u.Version)
	time.Sleep(500 * time.Millisecond)
	os.Exit(3) // relance par le service (Restart=always / OnFailure=restart / KeepAlive)
}

func (a *Agent) applyUpdate(ctx context.Context, u proto.AgentUpdate) error {
	pub, err := base64.StdEncoding.DecodeString(a.cfg.UpdatePublicKey)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return errors.New("clé publique de mise à jour absente")
	}
	sig, err := base64.StdEncoding.DecodeString(u.Signature)
	if err != nil || !ed25519.Verify(ed25519.PublicKey(pub), []byte(u.SHA256), sig) {
		return errors.New("signature invalide")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, _ = filepath.EvalSymlinks(exe)
	tmp := exe + ".new"
	dctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	req, _ := http.NewRequestWithContext(dctx, http.MethodGet, a.cfg.ServerURL+u.URL, nil)
	resp, err := a.HTTP().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("téléchargement : HTTP %d", resp.StatusCode)
	}
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, 200<<20)); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	f.Close()
	if hex.EncodeToString(h.Sum(nil)) != u.SHA256 {
		os.Remove(tmp)
		return errors.New("empreinte SHA-256 différente de celle annoncée")
	}
	if runtime.GOOS == "windows" {
		// Un exécutable en cours d'utilisation peut être renommé, pas écrasé.
		old := exe + ".old"
		_ = os.Remove(old)
		if err := os.Rename(exe, old); err != nil {
			return err
		}
		if err := os.Rename(tmp, exe); err != nil {
			_ = os.Rename(old, exe)
			return err
		}
		return nil
	}
	return os.Rename(tmp, exe)
}
