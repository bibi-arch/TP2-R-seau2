// message.go — Constantes du protocole UDP.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

// Package protocole contient ce que le client et le serveur partagent pour l'UDP :
// format des messages, TLV, hachage, chiffrement et poignée de main.
//
// Énoncé : « Protocole : UDP ».
package protocole

// Message est un message décodé et déjà validé (hachage, déchiffrement, séquence).
type Message struct {
	Type   byte
	Champs map[byte][][]byte // un champ peut être répété
}

// Types de message
const (
	HelloRequest   byte = 0
	HelloResponse  byte = 100
	LoginRequest   byte = 60
	LoginResponse  byte = 160
	Ping           byte = 50
	Pong           byte = 150
	GameRequest    byte = 30
	GameResponse   byte = 130
	ActionRequest  byte = 40
	ActionResponse byte = 140
	StatutRequest  byte = 80
	StatutResponse byte = 180
	Evenement      byte = 70
)

// Sens indique dans quelle direction circule un type de message. Ces valeurs ne
// circulent jamais sur le réseau : iota convient.
type Sens byte

const (
	ClientVersServeur Sens = iota
	ServeurVersClient
)

// sensDesTypes reprend la colonne « Sens » du tableau « Types de messages ».
// Le client rejette tout type ClientVersServeur, le serveur tout type ServeurVersClient;
// un type absent de la table est inconnu, et rejeté lui aussi.
var sensDesTypes = map[byte]Sens{
	HelloRequest:   ClientVersServeur,
	HelloResponse:  ServeurVersClient,
	LoginRequest:   ClientVersServeur,
	LoginResponse:  ServeurVersClient,
	Ping:           ClientVersServeur,
	Pong:           ServeurVersClient,
	GameRequest:    ClientVersServeur,
	GameResponse:   ServeurVersClient,
	ActionRequest:  ClientVersServeur,
	ActionResponse: ServeurVersClient,
	StatutRequest:  ClientVersServeur,
	StatutResponse: ServeurVersClient,
	Evenement:      ServeurVersClient,
}

// champsObligatoires reprend les champs marqués « O » du tableau « Contenu de chaque message ».
// Les champs conditionnels (par exemple le 10 du LoginResponse, présent seulement en cas de succès)
// sont vérifiés par le code qui traite le message. Le numéro de séquence (9), présent dans tous
// les messages chiffrés, est vérifié à part, dans Decoder.
var champsObligatoires = map[byte][]byte{
	HelloRequest:   {ChampClePublique},
	HelloResponse:  {ChampCodeResultat, ChampClePublique, ChampSignature},
	LoginRequest:   {ChampJeton, ChampStatut},
	LoginResponse:  {ChampCodeResultat},
	GameResponse:   {ChampCodeResultat},
	ActionRequest:  {ChampUUIDPartie, ChampAction},
	ActionResponse: {ChampCodeResultat},
	StatutRequest:  {ChampStatut},
	StatutResponse: {ChampCodeResultat},
	Evenement:      {ChampTypeEvenement, ChampUUIDPartie},
	// Ping, Pong et GameRequest n'ont aucun champ toujours présent (le GameRequest a trois formes).
}

// EnClair indique si un type circule en clair. Seuls les deux messages Hello le font :
// tous les autres sont chiffrés. C'est le type qui décide, jamais l'expéditeur.
func EnClair(typ byte) bool {
	return typ == HelloRequest || typ == HelloResponse
}

// ReponseA donne le type de la réponse à une requête : c'est toujours la requête + 100
// (0 → 100, 60 → 160, 50 → 150, 30 → 130, 40 → 140, 80 → 180).
func ReponseA(requete byte) byte {
	return requete + 100
}

// Étiquettes de champs
const (
	ChampUUIDPartie        byte = 2
	ChampSignature         byte = 3
	ChampStatut            byte = 6
	ChampNiveauStockfish   byte = 7
	ChampCodeResultat      byte = 8
	ChampNumeroSequence    byte = 9
	ChampNomUtilisateur    byte = 10
	ChampClePublique       byte = 14
	ChampModePartie        byte = 15
	ChampAction            byte = 16
	ChampCoup              byte = 17
	ChampCouleur           byte = 18
	ChampEtatPartie        byte = 19
	ChampPosition          byte = 20
	ChampUUIDAdversaire    byte = 21
	ChampJeton             byte = 22
	ChampReponseInvitation byte = 23
	ChampDemiCoupsJoues    byte = 24
	ChampTypeEvenement     byte = 25
	ChampCase              byte = 26
)

// Codes de résultat
const (
	CodeSucces                 byte = 0
	CodeJoueurInconnu          byte = 3
	CodeAdversaireIndisponible byte = 4
	CodeCoupInvalide           byte = 5
	CodePartieInexistante      byte = 6 // Partie terminée ou suspendue
	CodePasVotreTour           byte = 7
	CodePartieEnCours          byte = 8
	CodeIdentificationRefusee  byte = 9
)

// Actions
const (
	ActionJouerCoup                          byte = 0
	ActionCoupsPossiblesDeLaPieceSurLaCase26 byte = 1
	ActionProposerNulle                      byte = 2
	ActionAccepterNulle                      byte = 3
	ActionRefuserNulle                       byte = 4
	ActionAbandonner                         byte = 5
	ActionSauvegarderEtQuitter               byte = 6
	ActionEtatPartie                         byte = 7
)

// Événements
const (
	EvenementInvitationRecue   byte = 0
	EvenementPartieCommencee   byte = 1
	EvenementInvitationRefusee byte = 2 // Ou expirée
	EvenementCoupAdversaire    byte = 3
	EvenementNulleProposee     byte = 4
	EvenementNulleRefusee      byte = 5
	EvenementFinPartie         byte = 6 // Abandon, nulle
	EvenementPartieSuspendue   byte = 7
)

// États de partie
const (
	EtatEnCours   byte = 0
	EtatEchec     byte = 1
	EtatPat       byte = 2
	EtatMat       byte = 3
	EtatNulle     byte = 4
	EtatAbandon   byte = 5
	EtatSuspendue byte = 6
)

// Niveaux de Stockfish
const (
	NiveauDebutant byte = 0
	NiveauFaible   byte = 1
	NiveauMoyen    byte = 2
	NiveauExpert   byte = 3
)

// Mode de partie
const (
	ModeSolitaire byte = 0
	ModeEnLigne   byte = 1
)

// Couleurs
const (
	CouleurBlanc byte = 0
	CouleurNoir  byte = 1
)

// Réponses à l'invitation
const (
	ReponseRefuser  byte = 0
	ReponseAccepter byte = 1
)

// Statut
const (
	StatutInactif byte = 0
	StatutActif   byte = 1
)
