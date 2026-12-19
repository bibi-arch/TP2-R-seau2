// json.go — Messages JSON échangés avec l'interface.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package client

import "echecs/internal/protocole"

// Messages JSON échangés avec l'interface (énoncé : « Protocole : WebSocket (JSON) »).
// Chaque message est un objet avec un champ "type".

// Codes du « resultat » (tableau « Refus ») : 0 et 3 à 9 recopiés de l'étiquette 8 de l'UDP.
const (
	CodeSucces                = 0
	CodeIdentificationRefusee = 9  // UDP code 9; API 401 sur une route protégée
	CodeIdentifiantsInvalides = 10 // API 401 sur /login
	CodeTropDEssais           = 11 // API 429
	CodeDonneeInvalide        = 12 // API 400
	CodeServeurInjoignable    = 13 // aucune réponse, ou poignée de main refusée
)

// messagesCodes donne un texte pour chaque code (l'interface se fie au code, jamais au texte).
var messagesCodes = map[int]string{
	CodeSucces:                                "succès",
	int(protocole.CodeJoueurInconnu):          "joueur inconnu",
	int(protocole.CodeAdversaireIndisponible): "adversaire indisponible",
	int(protocole.CodeCoupInvalide):           "coup invalide",
	int(protocole.CodePartieInexistante):      "partie inexistante, terminée ou suspendue",
	int(protocole.CodePasVotreTour):           "ce n'est pas votre tour",
	int(protocole.CodePartieEnCours):          "vous avez déjà une partie en cours",
	CodeIdentificationRefusee:                 "identification refusée",
	CodeIdentifiantsInvalides:                 "identifiants invalides",
	CodeTropDEssais:                           "trop d'essais",
	CodeDonneeInvalide:                        "donnée invalide",
	CodeServeurInjoignable:                    "serveur injoignable ou session perdue",
}

// nomsEtats donne le nom de chaque valeur du champ 19.
var nomsEtats = []string{"en_cours", "echec", "pat", "mat", "nulle", "abandon", "suspendue"}

// nomEtat donne le nom JSON d'un état de partie (champ 19).
func nomEtat(e byte) string {
	if int(e) < len(nomsEtats) {
		return nomsEtats[e]
	}
	return "en_cours"
}

// nomCouleur donne le nom JSON d'une couleur (champ 18).
func nomCouleur(c byte) string {
	if c == protocole.CouleurNoir {
		return "noirs"
	}
	return "blancs"
}

// niveaux fait correspondre les noms JSON des niveaux au champ 7.
var niveaux = map[string]byte{
	"debutant": protocole.NiveauDebutant,
	"faible":   protocole.NiveauFaible,
	"moyen":    protocole.NiveauMoyen,
	"expert":   protocole.NiveauExpert,
}

// Demande est un message de l'interface vers le client. Un seul type Go, avec tous les champs
// possibles; chaque demande n'utilise que les siens.
type Demande struct {
	Type       string `json:"type"`
	Valeur     string `json:"valeur,omitempty"`       // jeton
	MotDePasse string `json:"mot_de_passe,omitempty"` // inscription, connexion
	Adversaire string `json:"adversaire,omitempty"`   // inviter (UUID)
	Partie     string `json:"partie,omitempty"`
	Accepte    *bool  `json:"accepte,omitempty"` // repondre (pointeur : absent ≠ false)
	Niveau     string `json:"niveau,omitempty"`  // solitaire
	Coup       string `json:"coup,omitempty"`    // jouer
	Case       string `json:"case,omitempty"`    // coups_possibles
	Choix      string `json:"choix,omitempty"`   // nulle : proposer, accepter, refuser
	Actif      *bool  `json:"actif,omitempty"`   // statut
}

// Messages du client vers l'interface, un type par valeur de "type".

type msgServeur struct {
	Type     string `json:"type"` // "serveur"
	Connecte bool   `json:"connecte"`
}

type msgResultat struct {
	Type    string `json:"type"` // "resultat"
	Demande string `json:"demande"`
	Succes  bool   `json:"succes"`
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type msgJoueurs struct {
	Type    string      `json:"type"` // "joueurs"
	Joueurs []JoueurAPI `json:"joueurs"`
}

type msgParties struct {
	Type    string      `json:"type"` // "parties"
	Parties []PartieAPI `json:"parties"`
}

type msgInvitation struct {
	Type       string    `json:"type"` // "invitation"
	Partie     string    `json:"partie"`
	Adversaire JoueurAPI `json:"adversaire"`
}

type msgDebut struct {
	Type     string `json:"type"` // "debut"
	Partie   string `json:"partie"`
	Couleur  string `json:"couleur"`
	Position string `json:"position"`
}

type msgCoup struct {
	Type     string `json:"type"` // "coup"
	Partie   string `json:"partie"`
	Joueur   string `json:"joueur"` // "moi", "adversaire" ou "stockfish"
	Coup     string `json:"coup"`
	Etat     string `json:"etat"`
	Position string `json:"position"`
}

type msgCoupsPossibles struct {
	Type   string   `json:"type"` // "coups_possibles"
	Partie string   `json:"partie"`
	Coups  []string `json:"coups"`
}

type msgPartie struct {
	Type   string `json:"type"` // "nulle_proposee" ou "suspendue"
	Partie string `json:"partie"`
}

type msgFin struct {
	Type   string `json:"type"` // "fin"
	Partie string `json:"partie"`
	Etat   string `json:"etat"`
}
