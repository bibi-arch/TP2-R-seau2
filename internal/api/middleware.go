// middleware.go — Middleware qui exige un access token valide.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/golang-jwt/jwt/v5"

	"echecs/internal/jeton"
)

// cleClaims est la clé du contexte. Son type n'est pas exporté, pour qu'aucun autre paquet ne
// puisse écrire ou lire cette valeur par erreur (cours 10, « Contexte (middleware) »).
type cleClaims struct{}

// exigerJeton protège une route : Authorization: Bearer <access_token>. Le jeton est validé
// (algorithme imposé, expiration obligatoire, jti non révoqué), puis ses claims sont rangées
// dans le contexte de la requête pour le gestionnaire suivant.
func (a *API) exigerJeton(suivant http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		brut, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || brut == "" {
			ecrireErreur(w, http.StatusUnauthorized, "jeton manquant")
			return
		}
		claims, err := a.jetons.ValiderAccess(r.Context(), brut)
		if errors.Is(err, jeton.ErrJetonInvalide) {
			ecrireErreur(w, http.StatusUnauthorized, "jeton invalide")
			return
		}
		if err != nil {
			ecrireErreur(w, http.StatusInternalServerError, "erreur interne")
			return
		}
		ctx := context.WithValue(r.Context(), cleClaims{}, claims)
		suivant.ServeHTTP(w, r.WithContext(ctx))
	})
}

// ClaimsDe donne les claims rangées par le middleware (nil hors d'une route protégée).
func ClaimsDe(ctx context.Context) *jwt.RegisteredClaims {
	claims, _ := ctx.Value(cleClaims{}).(*jwt.RegisteredClaims)
	return claims
}
