// sante.go — Sondes /healthz et /readyz.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package api

import (
	"context"
	"net/http"
	"time"
)

// healthz traite GET /healthz (livenessProbe) : le processus répond. Si Stockfish est mort, le pod ne peut
// plus jouer : on répond 503 et Kubernetes redémarre le conteneur.
func (a *API) healthz(w http.ResponseWriter, r *http.Request) {
	if a.moteurVivant != nil && !a.moteurVivant() {
		ecrireErreur(w, http.StatusServiceUnavailable, "Stockfish arrêté")
		return
	}
	ecrireJSON(w, http.StatusOK, map[string]string{"etat": "vivant"})
}

// readyz traite GET /readyz (readinessProbe) : 200 seulement si la base répond et que le serveur écoute en
// UDP. Sinon, Kubernetes retire le pod des Services, sans le redémarrer.
func (a *API) readyz(w http.ResponseWriter, r *http.Request) {
	ctx, annuler := context.WithTimeout(r.Context(), 2*time.Second)
	defer annuler()
	if a.bd == nil || a.bd.Ping(ctx) != nil {
		ecrireErreur(w, http.StatusServiceUnavailable, "base de données injoignable")
		return
	}
	if a.udpPret == nil || !a.udpPret() {
		ecrireErreur(w, http.StatusServiceUnavailable, "UDP pas encore prêt")
		return
	}
	ecrireJSON(w, http.StatusOK, map[string]string{"etat": "pret"})
}
