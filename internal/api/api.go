// api.go — Configuration, routes et démarrage de l'API HTTP.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

// Package api est l'API HTTP du serveur : comptes, jetons, joueurs connectés, parties sauvegardées.
//
// Énoncé : « Protocole : API HTTPS », « API HTTP du serveur ».
package api

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"echecs/internal/jeton"
	"echecs/internal/stockage"
)

// Config : ce que l'API lit dans la configuration du serveur.
type Config struct {
	Hote           string        // "" : toutes les interfaces (dans un conteneur); 127.0.0.1 en développement
	Port           int           // 8080 dans le cluster, 8443 en développement
	TLS            bool          // true en développement (HTTPS direct); false derrière la Gateway
	Certificat     string        // chemin du certificat, si TLS
	Cle            string        // chemin de la clé privée du certificat, si TLS
	ConfianceXFF   bool          // dans le cluster : l'adresse du client vient de X-Forwarded-For (Envoy)
	Origines       []string      // origines autorisées, si un en-tête Origin est présent
	FenetreSession time.Duration // une session sans message depuis cette durée est fermée (30 s)
}

// API regroupe ce dont les gestionnaires ont besoin.
type API struct {
	cfg            Config
	bd             *stockage.BD
	jetons         *jeton.Gestionnaire
	udpPret        func() bool     // le serveur écoute-t-il en UDP? (/readyz)
	moteurVivant   func() bool     // Stockfish tourne-t-il encore? (/healthz)
	essaisNom      *limiteurEssais // /login : par nom d'utilisateur
	essaisAdresse  *limiteurEssais // /login : par adresse
	appels         *limiteurAppels
	hachageFactice []byte // pour qu'un nom inconnu prenne autant de temps qu'un mauvais mot de passe
}

// Nouvelle prépare l'API.
func Nouvelle(cfg Config, bd *stockage.BD, jetons *jeton.Gestionnaire, udpPret, moteurVivant func() bool) (*API, error) {
	aleatoire := make([]byte, 16)
	_, _ = rand.Read(aleatoire)
	factice, err := bcrypt.GenerateFromPassword(aleatoire, bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	return &API{
		cfg:            cfg,
		bd:             bd,
		jetons:         jetons,
		udpPret:        udpPret,
		moteurVivant:   moteurVivant,
		essaisNom:      nouveauLimiteurEssais(seuilEchecsNom),
		essaisAdresse:  nouveauLimiteurEssais(seuilEchecsAdresse),
		appels:         nouveauLimiteurAppels(30, time.Minute),
		hachageFactice: factice,
	}, nil
}

// Routes déclare les routes de l'énoncé, avec les motifs « MÉTHODE /chemin » du ServeMux de Go 1.22.
func (a *API) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /inscription", a.inscription)
	mux.HandleFunc("POST /login", a.login)
	mux.HandleFunc("POST /refresh", a.refresh)
	mux.Handle("POST /logout", a.exigerJeton(http.HandlerFunc(a.logout)))
	mux.Handle("GET /joueurs", a.exigerJeton(http.HandlerFunc(a.joueurs)))
	mux.Handle("GET /parties", a.exigerJeton(http.HandlerFunc(a.parties)))
	mux.HandleFunc("GET /healthz", a.healthz)
	mux.HandleFunc("GET /readyz", a.readyz)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		ecrireErreur(w, http.StatusNotFound, "route inconnue") // les erreurs sont toujours en JSON
	})
	return a.verifierOrigine(mux)
}

// Serveur construit le http.Server avec ses quatre délais : un client lent ne peut pas garder
// une connexion (et une goroutine) ouverte indéfiniment.
func (a *API) Serveur() *http.Server {
	srv := &http.Server{
		Addr:              net.JoinHostPort(a.cfg.Hote, fmt.Sprint(a.cfg.Port)),
		Handler:           a.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	if a.cfg.TLS {
		srv.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS13}
	}
	return srv
}

// Ecouter sert en HTTPS (développement) ou en HTTP (derrière la Gateway, qui termine le TLS).
func (a *API) Ecouter(srv *http.Server) error {
	if a.cfg.TLS {
		return srv.ListenAndServeTLS(a.cfg.Certificat, a.cfg.Cle)
	}
	return srv.ListenAndServe()
}

// LancerMenage oublie périodiquement les compteurs de limitation périmés.
func (a *API) LancerMenage(ctx context.Context) {
	minuterie := time.NewTicker(time.Minute)
	defer minuterie.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-minuterie.C:
			a.essaisNom.menage()
			a.essaisAdresse.menage()
			a.appels.menage()
		}
	}
}

// verifierOrigine refuse une requête dont l'en-tête Origin n'est pas autorisé. Un client Go
// n'envoie pas cet en-tête; s'il est présent, la requête vient d'un navigateur.
func (a *API) verifierOrigine(suivant http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if o := r.Header.Get("Origin"); o != "" && !slices.Contains(a.cfg.Origines, o) {
			ecrireErreur(w, http.StatusForbidden, "origine refusée")
			return
		}
		suivant.ServeHTTP(w, r)
	})
}

// adresseClient donne l'adresse du client. Derrière la Gateway, r.RemoteAddr est celle d'Envoy et celle du client
// est la dernière entrée de X-Forwarded-For (ajoutée par Envoy). Hors du cluster,
// cet en-tête pourrait être forgé par le client : on ne le croit que si la configuration le dit.
func (a *API) adresseClient(r *http.Request) string {
	if a.cfg.ConfianceXFF {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			entrees := strings.Split(xff, ",")
			return strings.TrimSpace(entrees[len(entrees)-1])
		}
	}
	hote, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return hote
}

// ecrireJSON répond en JSON avec le code HTTP donné.
func ecrireJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// ecrireErreur répond une erreur, toujours sous la forme {"erreur": "message"}.
func ecrireErreur(w http.ResponseWriter, code int, message string) {
	ecrireJSON(w, code, map[string]string{"erreur": message})
}

// lireJSON lit le corps de la requête, limité à 4 Kio (http.MaxBytesReader) : un corps plus
// gros, ou du JSON invalide, répond 400.
func lireJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		ecrireErreur(w, http.StatusBadRequest, "donnée invalide")
		return false
	}
	return true
}
