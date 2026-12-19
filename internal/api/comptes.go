// comptes.go — Routes des comptes : inscription, login, refresh et logout.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package api

import (
	"errors"
	"log"
	"net/http"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"

	"echecs/internal/jeton"
	"echecs/internal/protocole"
	"echecs/internal/stockage"
)

// motDePasseValide exige au moins 10 caractères et au plus 72 octets en UTF-8 (bcrypt refuse
// un mot de passe plus long). len compte les octets, RuneCountInString les caractères.
func motDePasseValide(mdp string) bool {
	return utf8.ValidString(mdp) && utf8.RuneCountInString(mdp) >= 10 && len(mdp) <= 72
}

// inscription traite POST /inscription {"mot_de_passe"} → 201 {"uuid", "utilisateur"}.
// Aucune donnée personnelle : le serveur génère le nom d'utilisateur.
func (a *API) inscription(w http.ResponseWriter, r *http.Request) {
	var corps struct {
		MotDePasse string `json:"mot_de_passe"`
	}
	if !lireJSON(w, r, &corps) {
		return
	}
	if !motDePasseValide(corps.MotDePasse) {
		ecrireErreur(w, http.StatusBadRequest, "mot de passe : au moins 10 caractères et au plus 72 octets")
		return
	}
	hachage, err := bcrypt.GenerateFromPassword([]byte(corps.MotDePasse), bcrypt.DefaultCost) // sel automatique
	if err != nil {
		ecrireErreur(w, http.StatusInternalServerError, "erreur interne")
		return
	}
	// Si le nom tiré existe déjà, on en tire un autre.
	for essai := 0; essai < 5; essai++ {
		nom, err := GenererNom()
		if err != nil {
			break
		}
		c := stockage.Compte{UUID: protocole.NouvelUUID(), Utilisateur: nom, Hachage: string(hachage)}
		cree, err := a.bd.CreerCompte(r.Context(), c)
		if err != nil {
			log.Printf("inscription : %v", err) // jamais le mot de passe dans le journal
			break
		}
		if cree {
			ecrireJSON(w, http.StatusCreated, map[string]string{"uuid": c.UUID.String(), "utilisateur": nom})
			return
		}
	}
	ecrireErreur(w, http.StatusInternalServerError, "erreur interne")
}

// login traite POST /login {"utilisateur", "mot_de_passe"}
// → 200 {"uuid", "access_token", "refresh_token", "expire_dans"}.
// Tout échec répond 401 « identifiants invalides », que le nom existe ou non; 429 après trop d'essais.
func (a *API) login(w http.ResponseWriter, r *http.Request) {
	var corps struct {
		Utilisateur string `json:"utilisateur"`
		MotDePasse  string `json:"mot_de_passe"`
	}
	if !lireJSON(w, r, &corps) {
		return
	}
	cleNom, cleIP := "nom:"+corps.Utilisateur, "ip:"+a.adresseClient(r)
	if a.essaisNom.bloque(cleNom) || a.essaisAdresse.bloque(cleIP) {
		ecrireErreur(w, http.StatusTooManyRequests, "trop d'essais")
		return
	}

	compte, err := a.bd.CompteParNom(r.Context(), corps.Utilisateur)
	trouve := err == nil
	if err != nil && !errors.Is(err, stockage.ErrIntrouvable) {
		ecrireErreur(w, http.StatusInternalServerError, "erreur interne")
		return
	}
	// Nom inconnu : on compare quand même avec un hachage factice, pour que la réponse prenne
	// le même temps. Sinon, la durée trahirait les noms qui existent.
	hachage := a.hachageFactice
	if trouve {
		hachage = []byte(compte.Hachage)
	}
	if bcrypt.CompareHashAndPassword(hachage, []byte(corps.MotDePasse)) != nil || !trouve {
		a.essaisNom.echec(cleNom)
		a.essaisAdresse.echec(cleIP)
		ecrireErreur(w, http.StatusUnauthorized, "identifiants invalides")
		return
	}
	a.essaisNom.reussite(cleNom)

	sujet := compte.UUID.String()
	access, err1 := a.jetons.CreerAccess(sujet)
	refresh, err2 := a.jetons.CreerRefresh(sujet)
	if err1 != nil || err2 != nil {
		ecrireErreur(w, http.StatusInternalServerError, "erreur interne")
		return
	}
	ecrireJSON(w, http.StatusOK, map[string]any{
		"uuid":          sujet,
		"access_token":  access,
		"refresh_token": refresh,
		"expire_dans":   int(jeton.DureeAccess.Seconds()), // 900
	})
}

// refresh traite POST /refresh {"refresh_token"} → 200 {"access_token", "expire_dans"}.
func (a *API) refresh(w http.ResponseWriter, r *http.Request) {
	var corps struct {
		RefreshToken string `json:"refresh_token"`
	}
	if !lireJSON(w, r, &corps) {
		return
	}
	claims, err := a.jetons.ValiderRefresh(r.Context(), corps.RefreshToken)
	if errors.Is(err, jeton.ErrJetonInvalide) {
		ecrireErreur(w, http.StatusUnauthorized, "jeton invalide")
		return
	}
	if err != nil {
		ecrireErreur(w, http.StatusInternalServerError, "erreur interne")
		return
	}
	access, err := a.jetons.CreerAccess(claims.Subject)
	if err != nil {
		ecrireErreur(w, http.StatusInternalServerError, "erreur interne")
		return
	}
	ecrireJSON(w, http.StatusOK, map[string]any{
		"access_token": access,
		"expire_dans":  int(jeton.DureeAccess.Seconds()),
	})
}

// logout traite POST /logout (route protégée) → 204. Le jti de l'access token est révoqué en base,
// pour que tous les pods le voient.
func (a *API) logout(w http.ResponseWriter, r *http.Request) {
	claims := ClaimsDe(r.Context())
	if err := a.bd.Revoquer(r.Context(), claims.ID, claims.ExpiresAt.Time); err != nil {
		ecrireErreur(w, http.StatusInternalServerError, "erreur interne")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
