package core

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/host"

	"github.com/maxb1906/regie/proto"
)

// Enroll génère une clé, envoie le CSR avec le jeton et enregistre le certificat.
// La passerelle est authentifiée par l'empreinte SHA-256 du certificat de l'AC
// (épinglage), puisque l'AC interne n'est pas encore connue de l'agent.
func Enroll(ctx context.Context, p Paths, serverURL, token, caFingerprint string) (Config, error) {
	serverURL = strings.TrimRight(serverURL, "/")
	if err := os.MkdirAll(p.Dir, 0o700); err != nil {
		return Config{}, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return Config{}, err
	}
	hostname, _ := os.Hostname()
	csrDER, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: hostname}}, key)
	if err != nil {
		return Config{}, err
	}
	machineKey := ""
	if hi, err := host.InfoWithContext(ctx); err == nil {
		machineKey = hi.HostID
	}
	req := proto.EnrollRequest{
		Token:      token,
		CSR:        string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: csrDER})),
		Hostname:   hostname,
		OS:         runtime.GOOS,
		Arch:       runtime.GOARCH,
		MachineKey: machineKey,
	}
	body, _ := json.Marshal(req)
	client := &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{TLSClientConfig: pinnedTLS(caFingerprint)}}
	hreq, _ := http.NewRequestWithContext(ctx, http.MethodPost, serverURL+"/agent/enroll", bytes.NewReader(body))
	hreq.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(hreq)
	if err != nil {
		return Config{}, fmt.Errorf("connexion à %s : %w", serverURL, err)
	}
	defer resp.Body.Close()
	rb, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error struct{ Message string } `json:"error"`
		}
		_ = json.Unmarshal(rb, &e)
		if e.Error.Message != "" {
			return Config{}, fmt.Errorf("enrôlement refusé : %s", e.Error.Message)
		}
		return Config{}, fmt.Errorf("enrôlement refusé : HTTP %d", resp.StatusCode)
	}
	var er proto.EnrollResponse
	if err := json.Unmarshal(rb, &er); err != nil {
		return Config{}, err
	}
	if caFingerprint != "" && fingerprintPEM(er.CAPEM) != strings.ToLower(caFingerprint) {
		return Config{}, errors.New("l'AC renvoyée ne correspond pas à l'empreinte attendue")
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return Config{}, err
	}
	if err := writeFileAtomic(p.Key(), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		return Config{}, err
	}
	if err := writeFileAtomic(p.Cert(), []byte(er.CertificatePEM), 0o600); err != nil {
		return Config{}, err
	}
	if err := writeFileAtomic(p.CA(), []byte(er.CAPEM), 0o644); err != nil {
		return Config{}, err
	}
	cfg := Config{ServerURL: serverURL, MachineID: er.MachineID, UpdatePublicKey: er.UpdatePublicKey}
	return cfg, SaveConfig(p, cfg)
}

func fingerprintPEM(s string) string {
	block, _ := pem.Decode([]byte(s))
	if block == nil {
		return ""
	}
	sum := sha256.Sum256(block.Bytes)
	return hex.EncodeToString(sum[:])
}

// pinnedTLS vérifie que la chaîne présentée est signée par l'AC dont
// l'empreinte est donnée. Sans empreinte (développement), aucune vérification.
func pinnedTLS(fp string) *tls.Config {
	fp = strings.ToLower(strings.ReplaceAll(fp, ":", ""))
	return &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: true, // remplacé par VerifyPeerCertificate ci-dessous
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			if fp == "" {
				return nil
			}
			if len(raw) < 2 {
				return errors.New("chaîne de certificats incomplète")
			}
			leaf, err := x509.ParseCertificate(raw[0])
			if err != nil {
				return err
			}
			for _, r := range raw[1:] {
				sum := sha256.Sum256(r)
				if hex.EncodeToString(sum[:]) != fp {
					continue
				}
				ca, err := x509.ParseCertificate(r)
				if err != nil {
					return err
				}
				return leaf.CheckSignatureFrom(ca)
			}
			return errors.New("l'AC du serveur ne correspond pas à l'empreinte attendue")
		},
	}
}

// LoadTLS construit la configuration mTLS de l'agent : certificat client et
// vérification du serveur par l'AC interne (sans contrôle du nom d'hôte, l'AC
// étant privée à l'instance : l'agent reste joignable si l'IP du serveur change).
func LoadTLS(p Paths) (*tls.Config, *x509.Certificate, error) {
	cert, err := tls.LoadX509KeyPair(p.Cert(), p.Key())
	if err != nil {
		return nil, nil, fmt.Errorf("certificat de l'agent : %w", err)
	}
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		return nil, nil, err
	}
	caPEM, err := os.ReadFile(p.CA())
	if err != nil {
		return nil, nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		return nil, nil, errors.New("ca.crt invalide")
	}
	return &tls.Config{
		MinVersion:         tls.VersionTLS12,
		Certificates:       []tls.Certificate{cert},
		InsecureSkipVerify: true, // vérification faite dans VerifyConnection
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return errors.New("aucun certificat serveur")
			}
			inter := x509.NewCertPool()
			for _, c := range cs.PeerCertificates[1:] {
				inter.AddCert(c)
			}
			_, err := cs.PeerCertificates[0].Verify(x509.VerifyOptions{Roots: pool, Intermediates: inter, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}})
			return err
		},
	}, leaf, nil
}

// Renew renouvelle le certificat client avant expiration.
func Renew(ctx context.Context, p Paths, cfg Config, client *http.Client) error {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	csrDER, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: cfg.MachineID}}, key)
	if err != nil {
		return err
	}
	body, _ := json.Marshal(proto.RenewRequest{CSR: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: csrDER}))})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, cfg.ServerURL+"/agent/renew", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("renouvellement refusé : HTTP %d", resp.StatusCode)
	}
	var rr proto.RenewResponse
	if err := json.NewDecoder(resp.Body).Decode(&rr); err != nil {
		return err
	}
	keyDER, _ := x509.MarshalECPrivateKey(key)
	if err := writeFileAtomic(p.Key()+".new", pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		return err
	}
	if err := writeFileAtomic(p.Cert()+".new", []byte(rr.CertificatePEM), 0o600); err != nil {
		return err
	}
	if err := os.Rename(p.Key()+".new", p.Key()); err != nil {
		return err
	}
	return os.Rename(p.Cert()+".new", p.Cert())
}
