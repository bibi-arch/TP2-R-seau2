// joueurs.go — Routes /joueurs et /parties.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package api

import (
	"log"
	"net/http"
	"time"

	"echecs/internal/protocole"
)

// joueurs traite GET /joueurs → 200, liste de {"uuid", "utilisateur"} : session UDP active, statut actif, sans
// partie en cours. Le nombre d'appels est limité par jeton et par adresse, pour empêcher
// d'aspirer la liste ou de suivre la présence d'un joueur.
func (a *API) joueurs(w http.ResponseWriter, r *http.Request) {
	claims := ClaimsDe(r.Context())
	if !a.appels.autoriser("jti:"+claims.ID) || !a.appels.autoriser("ip:"+a.adresseClient(r)) {
		ecrireErreur(w, http.StatusTooManyRequests, "trop d'appels")
		return
	}
	moi, _ := protocole.ParseUUID(claims.Subject) // déjà vérifié par le middleware
	liste, err := a.bd.JoueursDisponibles(r.Context(), moi, a.cfg.FenetreSession)
	if err != nil {
		log.Printf("GET /joueurs : %v", err)
		ecrireErreur(w, http.StatusInternalServerError, "erreur interne")
		return
	}
	ecrireJSON(w, http.StatusOK, liste)
}

// partieSauvegardee est un élément de la réponse de GET /parties.
type partieSauvegardee struct {
	UUID               string `json:"uuid"`
	Mode               string `json:"mode"`                // "solitaire" ou "en_ligne"
	Adversaire         string `json:"adversaire"`          // nom d'utilisateur, ou "stockfish"
	AdversaireConnecte bool   `json:"adversaire_connecte"` // la partie peut-elle être reprise maintenant?
	Couleur            string `json:"couleur"`             // "blancs" ou "noirs"
	Position           string `json:"position"`            // FEN
	MiseAJour          string `json:"mise_a_jour"`         // RFC 3339
}

// NomCouleur donne le nom d'une couleur : 0 → "blancs", 1 → "noirs".
func NomCouleur(c byte) string {
	if c == protocole.CouleurNoir {
		return "noirs"
	}
	return "blancs"
}

// parties traite GET /parties → 200 : les parties sauvegardées du joueur authentifié (le sub du jeton).
func (a *API) parties(w http.ResponseWriter, r *http.Request) {
	moi, _ := protocole.ParseUUID(ClaimsDe(r.Context()).Subject)
	parties, err := a.bd.PartiesSauvegardees(r.Context(), moi)
	if err != nil {
		log.Printf("GET /parties : %v", err)
		ecrireErreur(w, http.StatusInternalServerError, "erreur interne")
		return
	}
	liste := []partieSauvegardee{}
	for _, p := range parties {
		s := partieSauvegardee{
			UUID:               p.UUID.String(),
			Mode:               "solitaire",
			Adversaire:         "stockfish",
			AdversaireConnecte: true, // toujours true en solitaire
			Couleur:            NomCouleur(p.CouleurDe(moi)),
			Position:           p.FEN,
			MiseAJour:          p.MiseAJour.UTC().Format(time.RFC3339),
		}
		if p.Mode == protocole.ModeEnLigne {
			adversaire := p.Adversaire(moi)
			s.Mode = "en_ligne"
			if compte, err := a.bd.CompteParUUID(r.Context(), adversaire); err == nil {
				s.Adversaire = compte.Utilisateur
			}
			s.AdversaireConnecte, _ = a.bd.Disponible(r.Context(), adversaire, a.cfg.FenetreSession)
		}
		liste = append(liste, s)
	}
	ecrireJSON(w, http.StatusOK, liste)
}
