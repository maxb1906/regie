// Package selfupdate : vérification des versions publiées de Régie et
// application d'une mise à jour par le service root « regie-update ».
//
// Chaîne de confiance : l'éditeur signe SHA256SUMS-<version> avec sa clé
// ed25519 (tools/releasekey) ; la clé publique est compilée dans le binaire
// (publisher.go). Le serveur (compte regie) télécharge et vérifie l'archive
// puis dépose une demande ; le service root revérifie tout avec SA propre copie
// de la clé avant d'exécuter l'installeur. Un compte regie compromis ne peut
// donc pas faire exécuter autre chose qu'une version signée par l'éditeur.
package selfupdate

import (
	"bufio"
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Noms des fichiers d'une version publiée.
func ArchiveName(version, arch string) string {
	return fmt.Sprintf("regie-%s-linux-%s.tar.gz", version, arch)
}
func SumsName(version string) string { return "SHA256SUMS-" + version }
func SigName(version string) string  { return SumsName(version) + ".sig" }

// Fichiers d'échange entre le serveur et le service de mise à jour (dans data_dir/updates).
const (
	RequestFile = "request.json"
	StatusFile  = "status.json"
)

// Request : demande déposée par le serveur.
type Request struct {
	Version     string    `json:"version"`
	Arch        string    `json:"arch"`
	RequestedBy string    `json:"requested_by"`
	RequestedAt time.Time `json:"requested_at"`
}

// Status : avancement écrit par le service de mise à jour.
type Status struct {
	State      string     `json:"state"` // running | done | failed
	Version    string     `json:"version"`
	From       string     `json:"from"`
	Step       string     `json:"step"`
	Message    string     `json:"message"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	Log        string     `json:"log,omitempty"` // fin du journal de l'installeur
}

var versionRe = regexp.MustCompile(`^\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$`)

// ValidVersion : version sémantique sans « v » (1.2.0, 1.3.0-rc.1).
func ValidVersion(v string) bool { return versionRe.MatchString(v) }

// CompareVersions compare deux versions sémantiques (-1, 0, 1). Une version de
// développement (« dev » ou invalide) est toujours plus ancienne.
func CompareVersions(a, b string) int {
	va, vb := ValidVersion(a), ValidVersion(b)
	switch {
	case !va && !vb:
		return 0
	case !va:
		return -1
	case !vb:
		return 1
	}
	pa, prea, _ := strings.Cut(a, "-")
	pb, preb, _ := strings.Cut(b, "-")
	na, nb := strings.Split(pa, "."), strings.Split(pb, ".")
	for i := 0; i < 3; i++ {
		x, _ := strconv.Atoi(na[i])
		y, _ := strconv.Atoi(nb[i])
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	switch {
	case prea == "" && preb == "":
		return 0
	case prea == "":
		return 1 // 1.2.0 > 1.2.0-rc.1
	case preb == "":
		return -1
	}
	ia, ib := strings.Split(prea, "."), strings.Split(preb, ".")
	for i := 0; i < len(ia) && i < len(ib); i++ {
		x, ex := strconv.Atoi(ia[i])
		y, ey := strconv.Atoi(ib[i])
		switch {
		case ex == nil && ey == nil && x != y:
			if x < y {
				return -1
			}
			return 1
		case (ex == nil) != (ey == nil):
			if ex == nil {
				return -1 // numérique < alphanumérique
			}
			return 1
		case ia[i] != ib[i]:
			if ia[i] < ib[i] {
				return -1
			}
			return 1
		}
	}
	switch {
	case len(ia) < len(ib):
		return -1
	case len(ia) > len(ib):
		return 1
	}
	return 0
}

// trustedKey : clé de vérification (remplacée uniquement par les tests).
var trustedKey = PublisherKey

// VerifySums vérifie la signature de l'éditeur sur un fichier SHA256SUMS.
func VerifySums(sums, sig []byte) error {
	pub, err := base64.StdEncoding.DecodeString(trustedKey)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return errors.New("clé publique de l'éditeur invalide dans ce binaire")
	}
	s, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sig)))
	if err != nil || !ed25519.Verify(pub, sums, s) {
		return errors.New("signature de l'éditeur invalide : version refusée")
	}
	return nil
}

// ParseSums lit un fichier au format sha256sum (« hash *nom » ou « hash  nom »).
func ParseSums(sums []byte) map[string]string {
	out := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(sums))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) != 2 || len(f[0]) != 64 {
			continue
		}
		out[strings.TrimPrefix(f[1], "*")] = strings.ToLower(f[0])
	}
	return out
}

// VerifyArchive contrôle la signature, puis l'empreinte de l'archive attendue
// pour cette version et cette architecture.
func VerifyArchive(version, arch string, sums, sig []byte, archivePath string) error {
	if !ValidVersion(version) {
		return fmt.Errorf("version invalide : %q", version)
	}
	if err := VerifySums(sums, sig); err != nil {
		return err
	}
	want, ok := ParseSums(sums)[ArchiveName(version, arch)]
	if !ok {
		return fmt.Errorf("%s absent de %s", ArchiveName(version, arch), SumsName(version))
	}
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := bufio.NewReader(f).WriteTo(h); err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		return errors.New("empreinte SHA-256 de l'archive incorrecte")
	}
	return nil
}

// WriteJSON écrit un fichier de façon atomique.
func WriteJSON(path string, v any, mode os.FileMode) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, mode); err != nil {
		return err
	}
	_ = os.Chmod(tmp, mode)
	return os.Rename(tmp, path)
}

// ReadStatus lit l'état écrit par le service de mise à jour (nil si absent).
func ReadStatus(dir string) *Status {
	b, err := os.ReadFile(filepath.Join(dir, StatusFile))
	if err != nil {
		return nil
	}
	var s Status
	if json.Unmarshal(b, &s) != nil {
		return nil
	}
	return &s
}
