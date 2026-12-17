package proto

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
)

// InstallerConfig : configuration ajoutée par le serveur à la fin d'un binaire
// d'agent téléchargé depuis la console. Lancé sans argument, l'agent la lit et
// s'installe tout seul (adresse, jeton d'enrôlement, empreinte de l'AC).
//
// Disposition en fin de fichier : JSON, longueur du JSON (8 octets, petit-boutiste),
// marqueur installerMagic. Le chargeur de l'OS ignore ces octets.
type InstallerConfig struct {
	Server        string `json:"server"`
	Token         string `json:"token"`
	CAFingerprint string `json:"ca_fingerprint"`
}

const installerMagic = "REGIE-INSTALL-v1"

// maxInstallerJSON borne la lecture d'une fin de fichier quelconque.
const maxInstallerJSON = 16 << 10

func installerJSON(c InstallerConfig) ([]byte, error) { return json.Marshal(c) }

// InstallerTrailerSize : nombre d'octets qu'AppendInstaller ajoutera.
func InstallerTrailerSize(c InstallerConfig) int64 {
	b, _ := installerJSON(c)
	return int64(len(b)) + 8 + int64(len(installerMagic))
}

// AppendInstaller écrit la configuration à la suite du binaire.
func AppendInstaller(w io.Writer, c InstallerConfig) error {
	b, err := installerJSON(c)
	if err != nil {
		return err
	}
	var n [8]byte
	binary.LittleEndian.PutUint64(n[:], uint64(len(b)))
	for _, part := range [][]byte{b, n[:], []byte(installerMagic)} {
		if _, err := w.Write(part); err != nil {
			return err
		}
	}
	return nil
}

// ReadInstaller lit la configuration embarquée. Sans configuration, renvoie
// nil et la taille du fichier ; sinon la configuration et la taille du binaire
// seul (sans la configuration).
func ReadInstaller(r io.ReaderAt, size int64) (*InstallerConfig, int64, error) {
	tail := int64(len(installerMagic)) + 8
	if size < tail {
		return nil, size, nil
	}
	buf := make([]byte, tail)
	if _, err := r.ReadAt(buf, size-tail); err != nil {
		return nil, size, err
	}
	if !bytes.Equal(buf[8:], []byte(installerMagic)) {
		return nil, size, nil
	}
	n := binary.LittleEndian.Uint64(buf[:8])
	if n == 0 || n > maxInstallerJSON || int64(n) > size-tail {
		return nil, size, errors.New("configuration embarquée invalide (longueur)")
	}
	start := size - tail - int64(n)
	js := make([]byte, n)
	if _, err := r.ReadAt(js, start); err != nil {
		return nil, size, err
	}
	var c InstallerConfig
	if err := json.Unmarshal(js, &c); err != nil {
		return nil, size, errors.New("configuration embarquée invalide (JSON)")
	}
	if c.Server == "" || c.Token == "" {
		return nil, size, errors.New("configuration embarquée incomplète (adresse ou jeton absent)")
	}
	return &c, start, nil
}
