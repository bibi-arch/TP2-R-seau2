// api.go — Appels HTTPS du client à l'API du serveur.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package client

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// ClientAPI appelle l'API HTTPS du serveur (cours 20 : TLS; cours 21 : JWT).
// Les jetons ne sont gardés qu'en mémoire.
type ClientAPI struct {
	base string
	http *http.Client

	mu      sync.Mutex
	access  string
	refresh string
	expire  time.Time // expiration de l'access token
}

// ErreurAPI est une réponse d'erreur de l'API ({"erreur": "..."}).
type ErreurAPI struct {
	Route   string
	Statut  int
	Message string
}

// Error décrit l'erreur : la route, le statut HTTP et le message.
func (e *ErreurAPI) Error() string { return fmt.Sprintf("%s : %d %s", e.Route, e.Statut, e.Message) }

// JoueurAPI est un élément de la réponse de GET /joueurs.
type JoueurAPI struct {
	UUID        string `json:"uuid"`
	Utilisateur string `json:"utilisateur"`
}

// PartieAPI est un élément de la réponse de GET /parties.
type PartieAPI struct {
	UUID               string `json:"uuid"`
	Mode               string `json:"mode"`
	Adversaire         string `json:"adversaire"`
	AdversaireConnecte bool   `json:"adversaire_connecte"`
	Couleur            string `json:"couleur"`
	Position           string `json:"position"`
	MiseAJour          string `json:"mise_a_jour"`
}

// NouveauClientAPI crée le client HTTPS. Il fait confiance au seul certificat de la configuration
// (x509.CertPool passé à RootCAs), jamais à InsecureSkipVerify.
func NouveauClientAPI(cfg *Config) *ClientAPI {
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: cfg.Certificats(), MinVersion: tls.VersionTLS12},
	}
	return &ClientAPI{
		base: cfg.URLAPI(),
		http: &http.Client{Transport: transport, Timeout: 5 * time.Second},
	}
}

// appeler envoie une requête JSON et lit la réponse JSON.
func (c *ClientAPI) appeler(methode, route string, corps any, jeton string, reponse any) error {
	var lecteur *bytes.Reader
	if corps != nil {
		donnees, err := json.Marshal(corps)
		if err != nil {
			return err
		}
		lecteur = bytes.NewReader(donnees)
	} else {
		lecteur = bytes.NewReader(nil)
	}
	req, err := http.NewRequest(methode, c.base+route, lecteur)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if jeton != "" {
		req.Header.Set("Authorization", "Bearer "+jeton)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err // réseau : serveur injoignable
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		var e struct {
			Erreur string `json:"erreur"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&e)
		return &ErreurAPI{Route: route, Statut: resp.StatusCode, Message: e.Erreur}
	}
	if reponse != nil && resp.StatusCode != http.StatusNoContent {
		return json.NewDecoder(resp.Body).Decode(reponse)
	}
	return nil
}

// Inscription appelle POST /inscription. Le serveur génère le nom d'utilisateur.
func (c *ClientAPI) Inscription(motDePasse string) (uuid, nom string, err error) {
	var r struct {
		UUID        string `json:"uuid"`
		Utilisateur string `json:"utilisateur"`
	}
	err = c.appeler(http.MethodPost, "/inscription", map[string]string{"mot_de_passe": motDePasse}, "", &r)
	return r.UUID, r.Utilisateur, err
}

// Login appelle POST /login et garde les jetons reçus en mémoire.
func (c *ClientAPI) Login(nom, motDePasse string) error {
	var r struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpireDans   int    `json:"expire_dans"`
	}
	if err := c.appeler(http.MethodPost, "/login",
		map[string]string{"utilisateur": nom, "mot_de_passe": motDePasse}, "", &r); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.access, c.refresh = r.AccessToken, r.RefreshToken
	c.expire = time.Now().Add(time.Duration(r.ExpireDans) * time.Second)
	return nil
}

// AccessToken donne un access token valide, renouvelé avec /refresh s'il expire dans moins
// d'une minute (le client le renouvelle avant qu'il expire).
func (c *ClientAPI) AccessToken() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.refresh == "" {
		return "", &ErreurAPI{Route: "/refresh", Statut: http.StatusUnauthorized, Message: "pas connecté"}
	}
	if time.Until(c.expire) > time.Minute {
		return c.access, nil
	}
	var r struct {
		AccessToken string `json:"access_token"`
		ExpireDans  int    `json:"expire_dans"`
	}
	if err := c.appeler(http.MethodPost, "/refresh", map[string]string{"refresh_token": c.refresh}, "", &r); err != nil {
		return "", err
	}
	c.access = r.AccessToken
	c.expire = time.Now().Add(time.Duration(r.ExpireDans) * time.Second)
	return c.access, nil
}

// Joueurs appelle GET /joueurs.
func (c *ClientAPI) Joueurs() ([]JoueurAPI, error) {
	jeton, err := c.AccessToken()
	if err != nil {
		return nil, err
	}
	liste := []JoueurAPI{}
	return liste, c.appeler(http.MethodGet, "/joueurs", nil, jeton, &liste)
}

// Parties appelle GET /parties.
func (c *ClientAPI) Parties() ([]PartieAPI, error) {
	jeton, err := c.AccessToken()
	if err != nil {
		return nil, err
	}
	liste := []PartieAPI{}
	return liste, c.appeler(http.MethodGet, "/parties", nil, jeton, &liste)
}

// CodeAPI traduit une erreur de l'API en code pour l'interface (tableau « Refus »).
func CodeAPI(err error) int {
	var e *ErreurAPI
	if !errors.As(err, &e) {
		return CodeServeurInjoignable // aucune réponse
	}
	switch e.Statut {
	case http.StatusBadRequest:
		return CodeDonneeInvalide
	case http.StatusUnauthorized:
		if e.Route == "/login" {
			return CodeIdentifiantsInvalides
		}
		return CodeIdentificationRefusee
	case http.StatusTooManyRequests:
		return CodeTropDEssais
	}
	return CodeServeurInjoignable
}
