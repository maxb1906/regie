// Command releasekey gère la clé ed25519 de l'éditeur, qui signe les versions
// publiées de Régie (fichier SHA256SUMS-<version>). Le serveur et le service de
// mise à jour refusent toute archive dont la signature ne correspond pas à la
// clé publique compilée dans le binaire (server/internal/selfupdate/publisher.go).
//
//	releasekey gen  -out FICHIER        crée la clé privée (0600) et affiche la clé publique
//	releasekey pub  -key FICHIER        affiche la clé publique
//	releasekey sign -key FICHIER SUMS   écrit SUMS.sig (signature base64 du fichier)
//	releasekey verify -pub CLÉ SUMS     vérifie SUMS.sig
//
// La clé privée ne doit jamais entrer dans le dépôt : la garder hors du dossier
// du projet et dans le gestionnaire de mots de passe.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	fs := flag.NewFlagSet(os.Args[1], flag.ExitOnError)
	out := fs.String("out", "", "fichier de la clé privée à créer")
	key := fs.String("key", os.Getenv("REGIE_RELEASE_KEY_FILE"), "fichier de la clé privée")
	pub := fs.String("pub", "", "clé publique (base64)")
	_ = fs.Parse(os.Args[2:])
	var err error
	switch os.Args[1] {
	case "gen":
		err = gen(*out)
	case "pub":
		var k ed25519.PrivateKey
		if k, err = load(*key); err == nil {
			fmt.Println(base64.StdEncoding.EncodeToString(k.Public().(ed25519.PublicKey)))
		}
	case "sign":
		err = sign(*key, fs.Arg(0))
	case "verify":
		err = verify(*pub, fs.Arg(0))
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "erreur :", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage : releasekey gen -out FICHIER | pub -key FICHIER | sign -key FICHIER SUMS | verify -pub CLÉ SUMS")
	os.Exit(2)
}

func gen(path string) error {
	if path == "" {
		return errors.New("-out requis")
	}
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("%s existe déjà : refus d'écraser une clé", path)
	}
	seed := make([]byte, ed25519.SeedSize)
	if _, err := rand.Read(seed); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(base64.StdEncoding.EncodeToString(seed)+"\n"), 0o600); err != nil {
		return err
	}
	k := ed25519.NewKeyFromSeed(seed)
	fmt.Println(base64.StdEncoding.EncodeToString(k.Public().(ed25519.PublicKey)))
	return nil
}

func load(path string) (ed25519.PrivateKey, error) {
	if path == "" {
		return nil, errors.New("-key requis (ou REGIE_RELEASE_KEY_FILE)")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New("clé privée illisible")
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

func sign(keyPath, file string) error {
	k, err := load(keyPath)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	sig := ed25519.Sign(k, data)
	return os.WriteFile(file+".sig", []byte(base64.StdEncoding.EncodeToString(sig)+"\n"), 0o644)
}

func verify(pubB64, file string) error {
	p, err := base64.StdEncoding.DecodeString(strings.TrimSpace(pubB64))
	if err != nil || len(p) != ed25519.PublicKeySize {
		return errors.New("clé publique invalide")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	s, err := os.ReadFile(file + ".sig")
	if err != nil {
		return err
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(s)))
	if err != nil || !ed25519.Verify(p, data, sig) {
		return errors.New("signature invalide")
	}
	fmt.Println("signature valide")
	return nil
}
