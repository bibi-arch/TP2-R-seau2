// config.go — Fichier de configuration du client (JSON).
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

// Package client est le client Go : le pont entre l'interface (WebSocket locale, JSON) et le
// serveur (API HTTPS et UDP). Il n'affiche rien lui-même.
//
// Énoncé : « Client Go », « Configuration du client ».
package client

import (
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"sync"

	"echecs/internal/protocole"
)

// Config est le fichier JSON dont le chemin est passé en argument au démarrage du client.
// Deux clients sur le même poste : un fichier chacun (port de WebSocket, fichier de jeton
// et nom d'utilisateur différents). scripts/config-client.sh en crée un.
type Config struct {
	Serveur            string   `json:"serveur"`              // 127.0.0.1
	PortUDP            int      `json:"port_udp"`             // 8081
	PortHTTPS          int      `json:"port_https"`           // 443 (Gateway), ou 8443 en développement
	ClePubliqueServeur string   `json:"cle_publique_serveur"` // PEM « PUBLIC KEY » (x509.MarshalPKIXPublicKey)
	CertificatGateway  string   `json:"certificat_gateway"`   // PEM du certificat auto-signé
	PortWS             int      `json:"port_ws"`              // WebSocket locale
	FichierJeton       string   `json:"fichier_jeton"`        // où écrire le jeton local
	Origines           []string `json:"origines"`             // origines autorisées pour la WebSocket
	Utilisateur        string   `json:"utilisateur"`          // reçu à l'inscription

	chemin      string
	mu          sync.Mutex // protège Utilisateur et l'écriture du fichier
	clePublique *ecdsa.PublicKey
	certificats *x509.CertPool
}

// Charger lit et valide la configuration.
func Charger(chemin string) (*Config, error) {
	donnees, err := os.ReadFile(chemin)
	if err != nil {
		return nil, err
	}
	c := &Config{chemin: chemin}
	if err := json.Unmarshal(donnees, c); err != nil {
		return nil, fmt.Errorf("%s : JSON invalide : %w", chemin, err)
	}
	if c.Serveur == "" || !portValide(c.PortUDP) || !portValide(c.PortHTTPS) || !portValide(c.PortWS) {
		return nil, errors.New("configuration : serveur et ports (1 à 65535) obligatoires")
	}
	if c.FichierJeton == "" {
		return nil, errors.New("configuration : fichier_jeton obligatoire")
	}
	if c.clePublique, err = protocole.LireClePubliquePEM([]byte(c.ClePubliqueServeur)); err != nil {
		return nil, fmt.Errorf("configuration : cle_publique_serveur : %w", err)
	}
	// On fait confiance à CE certificat précis (RootCAs), jamais à InsecureSkipVerify.
	c.certificats = x509.NewCertPool()
	if !c.certificats.AppendCertsFromPEM([]byte(c.CertificatGateway)) {
		return nil, errors.New("configuration : certificat_gateway illisible")
	}
	return c, nil
}

// portValide indique si p est un numéro de port utilisable (1 à 65535).
func portValide(p int) bool { return p > 0 && p < 65536 }

// ClePublique donne la clé ECDSA permanente du serveur, qui sert à vérifier la poignée de main.
func (c *Config) ClePublique() *ecdsa.PublicKey { return c.clePublique }

// Certificats donne le seul certificat auquel le client HTTPS fait confiance.
func (c *Config) Certificats() *x509.CertPool { return c.certificats }

// AdresseUDP donne l'adresse UDP du serveur, par exemple « 127.0.0.1:8081 ».
func (c *Config) AdresseUDP() string { return net.JoinHostPort(c.Serveur, strconv.Itoa(c.PortUDP)) }

// URLAPI donne l'adresse de l'API, par exemple « https://127.0.0.1:443 ».
func (c *Config) URLAPI() string {
	return "https://" + net.JoinHostPort(c.Serveur, strconv.Itoa(c.PortHTTPS))
}

// NomUtilisateur donne le nom enregistré à l'inscription.
func (c *Config) NomUtilisateur() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Utilisateur
}

// ChangerUtilisateur enregistre le nom reçu à l'inscription dans le fichier : le joueur n'a
// plus qu'à retenir son mot de passe.
func (c *Config) ChangerUtilisateur(nom string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Utilisateur = nom
	donnees, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(c.chemin, append(donnees, '\n'), 0o644)
}
