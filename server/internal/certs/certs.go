package certs

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Manager struct {
	dir string

	caCert *x509.Certificate
	caKey  *rsa.PrivateKey

	leafKey    *rsa.PrivateKey
	switchCert tls.Certificate
	portalCert tls.Certificate

	jwtKey *rsa.PrivateKey
	jwtKID string

	mu          sync.RWMutex
	dynamicLeaf map[string]*tls.Certificate
}

func LoadOrCreate(dir, publicHost, portalDomain string, extraSANs []string) (*Manager, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	m := &Manager{
		dir:         dir,
		jwtKID:      "3083c1b2-5d68-434b-be32-11f915570500",
		dynamicLeaf: make(map[string]*tls.Certificate),
	}

	if err := m.ensureCA(); err != nil {
		return nil, fmt.Errorf("CA: %w", err)
	}
	if err := m.ensureLeafKey(); err != nil {
		return nil, fmt.Errorf("leaf key: %w", err)
	}
	if err := m.ensureSwitchCert(); err != nil {
		return nil, fmt.Errorf("switch cert: %w", err)
	}
	if err := m.ensurePortalCert(publicHost, portalDomain, extraSANs); err != nil {
		return nil, fmt.Errorf("portal cert: %w", err)
	}
	if err := m.ensureJWTKey(); err != nil {
		return nil, fmt.Errorf("jwt key: %w", err)
	}
	return m, nil
}

func (m *Manager) ensureCA() error {
	certPath := filepath.Join(m.dir, "ca.crt")
	keyPath := filepath.Join(m.dir, "ca.key")
	if fileExists(certPath) && fileExists(keyPath) {
		cert, key, err := loadCertAndKey(certPath, keyPath)
		if err == nil {
			m.caCert = cert
			m.caKey = key
			return nil
		}
	}

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return err
	}
	serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	pubHash := sha256.Sum256(x509.MarshalPKCS1PublicKey(&key.PublicKey))
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			Organization: []string{"OvertureNX Private Network CA"},
			CommonName:   "OvertureNX Root CA",
		},
		NotBefore:             time.Now().Add(-24 * time.Hour),
		NotAfter:              time.Now().Add(10 * 365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            2,
		SubjectKeyId:          pubHash[:20],
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return err
	}
	if err := saveCertAndKey(certPath, keyPath, der, key); err != nil {
		return err
	}
	parsed, err := x509.ParseCertificate(der)
	if err != nil {
		return err
	}
	m.caCert = parsed
	m.caKey = key
	return nil
}

func (m *Manager) ensureSwitchCert() error {
	certPath := filepath.Join(m.dir, "switch.crt")
	keyPath := filepath.Join(m.dir, "switch.key")
	if fileExists(certPath) && fileExists(keyPath) {
		if pair, err := tls.LoadX509KeyPair(certPath, keyPath); err == nil {
			m.switchCert = pair
			return nil
		}
	}

	dnsNames := []string{
		"*.nintendo.com",
		"*.nintendo.net",
		"*.baas.nintendo.com",
		"*.accounts.nintendo.com",
		"*.ndas.srv.nintendo.net",
		"*.hac.lp1.ndas.srv.nintendo.net",
		"*.dragons.nintendo.net",
		"*.hac.lp1.dragons.nintendo.net",
		"*.bcat.srv.nintendo.net",
		"*.cdn.nintendo.net",
		"*.ctest.srv.nintendo.net",
		"*.hac.lp1.ctest.srv.nintendo.net",
		"*.penne.srv.nintendo.net",
		"*.hac.lp1.penne.srv.nintendo.net",
		"*.s.n.srv.nintendo.net",
		"*.r.n.srv.nintendo.net",
		"*.n.n.srv.nintendo.net",
		"*.op2.nintendo.net",
		"*.five.nintendo.net",
		"*.frs.srv.nintendo.net",
		"accounts.nintendo.com",
		"api.accounts.nintendo.com",
		"m-lp1.baas.nintendo.com",
		"e0d67c509fb203858ebcb2fe3f88c2aa.baas.nintendo.com",
		"dauth-lp1.ndas.srv.nintendo.net",
		"aauth-lp1.ndas.srv.nintendo.net",
		"aauth.hac.lp1.ndas.srv.nintendo.net",
		"dcert-lp1.ndas.srv.nintendo.net",
		"acert-lp1.ndas.srv.nintendo.net",
		"ctest.cdn.nintendo.net",
		"g2b309e01-lp1.s.n.srv.nintendo.net",
		"g23380901-lp1.s.n.srv.nintendo.net",
	}

	pair, err := m.issueLeafCert(certPath, keyPath, "*.nintendo.net", dnsNames, nil)
	if err != nil {
		return err
	}
	m.switchCert = pair
	return nil
}

func (m *Manager) ensureLeafKey() error {
	keyPath := filepath.Join(m.dir, "leaf.key")
	if fileExists(keyPath) {
		if raw, err := os.ReadFile(keyPath); err == nil {
			if blk, _ := pem.Decode(raw); blk != nil {
				if k, err := x509.ParsePKCS1PrivateKey(blk.Bytes); err == nil {
					m.leafKey = k
					return nil
				}
			}
		}
	}
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return err
	}
	kPem := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(k)})
	if err := os.WriteFile(keyPath, kPem, 0o600); err != nil {
		return err
	}
	m.leafKey = k
	return nil
}

func (m *Manager) ensurePortalCert(publicHost, portalDomain string, extraSANs []string) error {
	certPath := filepath.Join(m.dir, "portal.crt")
	keyPath := filepath.Join(m.dir, "portal.key")
	// Reuse existing portal cert across restarts so browsers do not lose their exception
	if fileExists(certPath) && fileExists(keyPath) {
		if pair, err := tls.LoadX509KeyPair(certPath, keyPath); err == nil {
			if len(pair.Certificate) > 0 {
				if leaf, err := x509.ParseCertificate(pair.Certificate[0]); err == nil && time.Now().Before(leaf.NotAfter.Add(-24*time.Hour)) {
					m.portalCert = pair
					return nil
				}
			}
		}
	}

	dnsSet := map[string]struct{}{"localhost": {}}
	ipSet := map[string]net.IP{
		"127.0.0.1": net.ParseIP("127.0.0.1"),
	}

	addSAN := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		if ip := net.ParseIP(s); ip != nil {
			ipSet[ip.String()] = ip
		} else {
			dnsSet[s] = struct{}{}
		}
	}

	addSAN(publicHost)
	addSAN(portalDomain)
	for _, s := range extraSANs {
		addSAN(s)
	}
	// Auto-detect all local LAN IPv4 addresses so browsers on LAN match SAN
	if ifaces, err := net.InterfaceAddrs(); err == nil {
		for _, a := range ifaces {
			if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil {
				addSAN(ipn.IP.String())
			}
		}
	}

	var dnsNames []string
	for d := range dnsSet {
		dnsNames = append(dnsNames, d)
	}
	var ips []net.IP
	for _, ip := range ipSet {
		ips = append(ips, ip)
	}

	cn := portalDomain
	if cn == "" {
		cn = publicHost
	}
	if cn == "" {
		cn = "overture-nx.local"
	}

	pair, err := m.issueLeafCert(certPath, keyPath, cn, dnsNames, ips)
	if err != nil {
		return err
	}
	m.portalCert = pair
	return nil
}

func (m *Manager) issueLeafCert(certPath, keyPath, cn string, dnsNames []string, ips []net.IP) (tls.Certificate, error) {
	key := m.leafKey
	if key == nil {
		var err error
		key, err = rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			return tls.Certificate{}, err
		}
	}
	serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	leafPubHash := sha256.Sum256(x509.MarshalPKCS1PublicKey(&key.PublicKey))
	akid := m.caCert.SubjectKeyId
	if len(akid) == 0 {
		caPubHash := sha256.Sum256(x509.MarshalPKCS1PublicKey(&m.caKey.PublicKey))
		akid = caPubHash[:20]
	}
	// Keep leaf validity <= 365 days to satisfy strict WebKit/browser max-lifetime checks (<= 398d)
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			Organization: []string{"OvertureNX"},
			CommonName:   cn,
		},
		NotBefore:             time.Now().Add(-24 * time.Hour),
		NotAfter:              time.Now().Add(365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  false,
		SubjectKeyId:          leafPubHash[:20],
		AuthorityKeyId:        akid,
		DNSNames:              dnsNames,
		IPAddresses:           ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, m.caCert, &key.PublicKey, m.caKey)
	if err != nil {
		return tls.Certificate{}, err
	}
	if certPath != "" && keyPath != "" {
		if err := saveCertChainAndKey(certPath, keyPath, der, m.caCert.Raw, key); err != nil {
			return tls.Certificate{}, err
		}
	}
	return tls.Certificate{
		Certificate: [][]byte{der, m.caCert.Raw},
		PrivateKey:  key,
	}, nil
}

// GetCertificateForSNI returns a matching certificate for any SNI (signing an exact dynamic leaf
// for deep Nintendo subdomains so even strict hostname matchers pass).
func (m *Manager) GetCertificateForSNI(serverName string, isSwitch bool) (*tls.Certificate, error) {
	if !isSwitch {
		return &m.portalCert, nil
	}
	sni := strings.ToLower(strings.TrimSpace(serverName))
	if sni == "" {
		return &m.switchCert, nil
	}
	m.mu.RLock()
	if cert, ok := m.dynamicLeaf[sni]; ok {
		m.mu.RUnlock()
		return cert, nil
	}
	m.mu.RUnlock()

	sans := []string{sni}
	if sni == "accounts.nintendo.com" {
		sans = append(sans, "*.accounts.nintendo.com")
	}
	pair, err := m.issueLeafCert("", "", sni, sans, nil)
	if err != nil {
		return &m.switchCert, nil
	}
	m.mu.Lock()
	m.dynamicLeaf[sni] = &pair
	m.mu.Unlock()
	return &pair, nil
}

func (m *Manager) CACertPEM() ([]byte, error) {
	return os.ReadFile(filepath.Join(m.dir, "ca.crt"))
}

func (m *Manager) ensureJWTKey() error {
	keyPath := filepath.Join(m.dir, "jwt_rs256.pem")
	if fileExists(keyPath) {
		raw, err := os.ReadFile(keyPath)
		if err == nil {
			if blk, _ := pem.Decode(raw); blk != nil {
				if k, err := x509.ParsePKCS1PrivateKey(blk.Bytes); err == nil {
					m.jwtKey = k
					return nil
				}
			}
		}
	}
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return err
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(k),
	})
	if err := os.WriteFile(keyPath, pemBytes, 0o600); err != nil {
		return err
	}
	m.jwtKey = k
	return nil
}

const (
	KIDAccounts   = "00000000-0000-4000-8000-000000000001"
	KIDBAASID     = "00000000-0000-4000-8000-000000000002"
	KIDBAASAccess = "00000000-0000-4000-8000-000000000003"
	KIDDCert      = "00000000-0000-4000-8000-000000000010"
	KIDACert      = "00000000-0000-4000-8000-000000000011"
	KIDDragons    = "00000000-0000-4000-8000-000000000012"
)

func (m *Manager) JWTKID() string {
	return m.jwtKID
}

// kidForJKU assigns a DISTINCT kid per issuer/endpoint because Horizon OS binds
// kid <-> issuer during Switch account import and rejects tokens if accounts and
// BAAS share the same kid.
func (m *Manager) kidForJKU(jku string) string {
	l := strings.ToLower(jku)
	switch {
	case strings.Contains(l, "accounts.nintendo.com"):
		return KIDAccounts
	case strings.Contains(l, "baas.nintendo.com") && strings.Contains(l, "internal_certificates"):
		return KIDBAASAccess
	case strings.Contains(l, "baas.nintendo.com"):
		return KIDBAASID
	case strings.Contains(l, "dcert"):
		return KIDDCert
	case strings.Contains(l, "acert"):
		return KIDACert
	case strings.Contains(l, "dragons"):
		return KIDDragons
	default:
		return m.jwtKID
	}
}

func (m *Manager) SignJWT(jku string, claims map[string]any) (string, error) {
	return m.SignJWTWithKID(jku, m.kidForJKU(jku), claims)
}

func (m *Manager) SignJWTWithKID(jku, kid string, claims map[string]any) (string, error) {
	if kid == "" {
		kid = m.jwtKID
	}
	hdr := map[string]any{
		"alg": "RS256",
		"typ": "JWT",
		"kid": kid,
	}
	if jku != "" {
		hdr["jku"] = jku
	}
	hdrJSON, err := json.Marshal(hdr)
	if err != nil {
		return "", err
	}
	payJSON, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	enc := base64.RawURLEncoding
	signingInput := enc.EncodeToString(hdrJSON) + "." + enc.EncodeToString(payJSON)
	h := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, m.jwtKey, crypto.SHA256, h[:])
	if err != nil {
		return "", err
	}
	return signingInput + "." + enc.EncodeToString(sig), nil
}

func ParseJWTClaims(token string) (map[string]any, error) {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) < 2 {
		return nil, fmt.Errorf("invalid jwt format")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, err
	}
	var claims map[string]any
	if err := json.Unmarshal(raw, &claims); err != nil {
		return nil, err
	}
	return claims, nil
}

func (m *Manager) JWKSForKIDs(usage string, kids ...string) map[string]any {
	pub := &m.jwtKey.PublicKey
	nB64 := base64.RawURLEncoding.EncodeToString(pub.N.Bytes())
	eBytes := big.NewInt(int64(pub.E)).Bytes()
	eB64 := base64.RawURLEncoding.EncodeToString(eBytes)
	if len(kids) == 0 {
		kids = []string{m.jwtKID}
	}
	keys := make([]map[string]any, 0, len(kids))
	for _, k := range kids {
		jwk := map[string]any{
			"kty": "RSA",
			"alg": "RS256",
			"use": "sig",
			"kid": k,
			"n":   nB64,
			"e":   eB64,
		}
		if usage != "" {
			jwk["usage"] = usage
		}
		keys = append(keys, jwk)
	}
	return map[string]any{
		"keys": keys,
	}
}

func (m *Manager) JWKS(usage string) map[string]any {
	switch usage {
	case "developer":
		return m.JWKSForKIDs("developer", KIDBAASID, m.jwtKID)
	case "internal":
		return m.JWKSForKIDs("internal", KIDBAASAccess, m.jwtKID)
	case "accounts":
		return m.JWKSForKIDs("", KIDAccounts)
	case "dcert":
		return m.JWKSForKIDs("", KIDDCert)
	case "acert":
		return m.JWKSForKIDs("", KIDACert)
	case "dragons":
		return m.JWKSForKIDs("", KIDDragons)
	default:
		return m.JWKSForKIDs(usage, m.jwtKID)
	}
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func loadCertAndKey(certPath, keyPath string) (*x509.Certificate, *rsa.PrivateKey, error) {
	cRaw, err := os.ReadFile(certPath)
	if err != nil {
		return nil, nil, err
	}
	kRaw, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, nil, err
	}
	cBlk, _ := pem.Decode(cRaw)
	kBlk, _ := pem.Decode(kRaw)
	if cBlk == nil || kBlk == nil {
		return nil, nil, fmt.Errorf("invalid pem")
	}
	cert, err := x509.ParseCertificate(cBlk.Bytes)
	if err != nil {
		return nil, nil, err
	}
	key, err := x509.ParsePKCS1PrivateKey(kBlk.Bytes)
	if err != nil {
		return nil, nil, err
	}
	return cert, key, nil
}

func saveCertAndKey(certPath, keyPath string, certDER []byte, key *rsa.PrivateKey) error {
	cPem := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER})
	kPem := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	if err := os.WriteFile(certPath, cPem, 0o644); err != nil {
		return err
	}
	return os.WriteFile(keyPath, kPem, 0o600)
}

func saveCertChainAndKey(certPath, keyPath string, leafDER, caDER []byte, key *rsa.PrivateKey) error {
	cPem := append(
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER}),
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})...,
	)
	kPem := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	if err := os.WriteFile(certPath, cPem, 0o644); err != nil {
		return err
	}
	return os.WriteFile(keyPath, kPem, 0o600)
}
