// Package pki : autorité de certification interne de l'instance. Elle signe le
// certificat serveur de la passerelle agents et un certificat client par agent
// (mTLS). Gère aussi la clé ed25519 de signature des mises à jour de l'agent.
package pki

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/maxb1906/regie/server/internal/core"
)

const (
	AgentCertValidity  = 365 * 24 * time.Hour
	ServerCertValidity = 397 * 24 * time.Hour
	RenewBefore        = 30 * 24 * time.Hour
)

// CA : autorité interne.
type CA struct {
	db      *pgxpool.Pool
	secrets *core.Secrets
	cert    *x509.Certificate
	certPEM []byte
	key     *ecdsa.PrivateKey

	mu      sync.RWMutex
	revoked map[string]bool

	updateKey ed25519.PrivateKey
}

// Load charge l'AC depuis la base ou la crée au premier démarrage.
func Load(ctx context.Context, db *pgxpool.Pool, s *core.Secrets) (*CA, error) {
	ca := &CA{db: db, secrets: s, revoked: map[string]bool{}}
	var certPEM string
	var keyEnc []byte
	err := db.QueryRow(ctx, `SELECT cert_pem, key_enc FROM pki_ca WHERE id=1`).Scan(&certPEM, &keyEnc)
	switch {
	case core.IsNoRows(err):
		if err := ca.create(ctx); err != nil {
			return nil, err
		}
	case err != nil:
		return nil, err
	default:
		keyDER, err := s.Open(keyEnc)
		if err != nil {
			return nil, fmt.Errorf("clé de l'AC illisible (clé maître différente ?) : %w", err)
		}
		key, err := x509.ParseECPrivateKey(keyDER)
		if err != nil {
			return nil, err
		}
		block, _ := pem.Decode([]byte(certPEM))
		if block == nil {
			return nil, errors.New("certificat d'AC corrompu")
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, err
		}
		ca.cert, ca.key, ca.certPEM = cert, key, []byte(certPEM)
	}
	if err := ca.loadUpdateKey(ctx); err != nil {
		return nil, err
	}
	return ca, ca.ReloadRevoked(ctx)
}

func (ca *CA) create(ctx context.Context) error {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	tpl := &x509.Certificate{
		SerialNumber:          randSerial(),
		Subject:               pkix.Name{CommonName: "Régie - AC interne", Organization: []string{"Régie"}},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().AddDate(20, 0, 0),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLenZero:        true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		return err
	}
	cert, _ := x509.ParseCertificate(der)
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return err
	}
	enc, err := ca.secrets.Seal(keyDER)
	if err != nil {
		return err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if _, err := ca.db.Exec(ctx, `INSERT INTO pki_ca(id, cert_pem, key_enc) VALUES (1,$1,$2)`, string(certPEM), enc); err != nil {
		return err
	}
	ca.cert, ca.key, ca.certPEM = cert, key, certPEM
	return nil
}

func (ca *CA) loadUpdateKey(ctx context.Context) error {
	var stored struct {
		Key string `json:"key"`
	}
	found, err := core.GetSetting(ctx, ca.db, "agent_update_key", &stored)
	if err != nil {
		return err
	}
	if found {
		enc, err := base64.StdEncoding.DecodeString(stored.Key)
		if err != nil {
			return err
		}
		seed, err := ca.secrets.Open(enc)
		if err != nil {
			return err
		}
		ca.updateKey = ed25519.NewKeyFromSeed(seed)
		return nil
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	enc, err := ca.secrets.Seal(priv.Seed())
	if err != nil {
		return err
	}
	stored.Key = base64.StdEncoding.EncodeToString(enc)
	if err := core.SetSetting(ctx, ca.db, "agent_update_key", stored); err != nil {
		return err
	}
	ca.updateKey = priv
	return nil
}

// CertPEM : certificat de l'AC (distribué aux agents).
func (ca *CA) CertPEM() []byte { return ca.certPEM }

// Pool : magasin contenant l'AC.
func (ca *CA) Pool() *x509.CertPool {
	p := x509.NewCertPool()
	p.AddCert(ca.cert)
	return p
}

// UpdatePublicKey : clé publique ed25519 (base64) de vérification des mises à jour.
func (ca *CA) UpdatePublicKey() string {
	return base64.StdEncoding.EncodeToString(ca.updateKey.Public().(ed25519.PublicKey))
}

// SignUpdate signe le SHA-256 (hex) d'un binaire d'agent.
func (ca *CA) SignUpdate(sha256hex string) string {
	return base64.StdEncoding.EncodeToString(ed25519.Sign(ca.updateKey, []byte(sha256hex)))
}

// ServerCertificate émet le certificat TLS de la passerelle pour les hôtes donnés.
func (ca *CA) ServerCertificate(hosts []string) (tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	tpl := &x509.Certificate{
		SerialNumber: randSerial(),
		Subject:      pkix.Name{CommonName: "regie-agent-gateway"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(ServerCertValidity),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	for _, h := range hosts {
		if ip := net.ParseIP(h); ip != nil {
			tpl.IPAddresses = append(tpl.IPAddresses, ip)
		} else if h != "" {
			tpl.DNSNames = append(tpl.DNSNames, h)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, ca.cert, &key.PublicKey, ca.key)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der, ca.cert.Raw}, PrivateKey: key}, nil
}

// SignAgentCSR signe la demande d'un agent. Le CN est forcé à l'ID machine.
func (ca *CA) SignAgentCSR(csrPEM, machineID string) (certPEM string, serial string, notAfter time.Time, err error) {
	block, _ := pem.Decode([]byte(csrPEM))
	if block == nil || block.Type != "CERTIFICATE REQUEST" {
		return "", "", time.Time{}, core.ErrBadRequest("CSR invalide")
	}
	csr, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil {
		return "", "", time.Time{}, core.ErrBadRequest("CSR illisible")
	}
	if err := csr.CheckSignature(); err != nil {
		return "", "", time.Time{}, core.ErrBadRequest("Signature du CSR invalide")
	}
	sn := randSerial()
	notAfter = time.Now().Add(AgentCertValidity)
	tpl := &x509.Certificate{
		SerialNumber: sn,
		Subject:      pkix.Name{CommonName: machineID, OrganizationalUnit: []string{"regie-agent"}},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     notAfter,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, ca.cert, csr.PublicKey, ca.key)
	if err != nil {
		return "", "", time.Time{}, err
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), sn.Text(16), notAfter, nil
}

// Revoke révoque un certificat.
func (ca *CA) Revoke(ctx context.Context, serial, machineID, reason string) error {
	if serial == "" {
		return nil
	}
	if _, err := ca.db.Exec(ctx, `INSERT INTO pki_revoked(serial, machine_id, reason) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`,
		serial, machineID, reason); err != nil {
		return err
	}
	ca.mu.Lock()
	ca.revoked[serial] = true
	ca.mu.Unlock()
	return nil
}

// IsRevoked : vérification locale (cache mémoire).
func (ca *CA) IsRevoked(serial string) bool {
	ca.mu.RLock()
	defer ca.mu.RUnlock()
	return ca.revoked[serial]
}

// ReloadRevoked recharge la liste de révocation.
func (ca *CA) ReloadRevoked(ctx context.Context) error {
	rows, err := ca.db.Query(ctx, `SELECT serial FROM pki_revoked`)
	if err != nil {
		return err
	}
	defer rows.Close()
	m := map[string]bool{}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return err
		}
		m[s] = true
	}
	ca.mu.Lock()
	ca.revoked = m
	ca.mu.Unlock()
	return rows.Err()
}

func randSerial() *big.Int {
	n, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	return n
}

// NotAfter : date d'expiration du certificat de l'autorité.
func (c *CA) NotAfter() time.Time { return c.cert.NotAfter }
