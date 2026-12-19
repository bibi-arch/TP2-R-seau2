// traduction.go — Traduction entre le JSON de l'interface et les messages UDP.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package client

import (
	"context"
	"errors"
	"log"
	"strings"
	"sync"
	"time"

	"echecs/internal/protocole"
)

// Pont traduit dans les deux sens entre le JSON de l'interface et les messages du serveur
// (API HTTPS et UDP). Les demandes de l'interface sont traitées l'une après l'autre, par une
// seule goroutine : la session UDP n'a de toute façon qu'une requête en attente à la fois.
type Pont struct {
	cfg    *Config
	api    *ClientAPI
	versUI func(v any) // envoie un message à l'interface (s'il y en a une)

	demandes chan Demande

	mu       sync.Mutex // protège ce qui suit
	session  *SessionUDP
	statut   byte
	connecte bool // dernier état annoncé à l'interface
	partie   *partieCourante
}

// partieCourante est ce que le client sait de la partie en cours, pour traduire les messages
// (« moi » ou « adversaire ») et détecter un événement manqué (demi-coups).
type partieCourante struct {
	uuid      protocole.UUID
	couleur   byte
	solitaire bool
	demiCoups int // -1 : inconnu (reprise, reconnexion) → l'état sera redemandé
}

// NouveauPont prépare le pont; BrancherUI lui donne la fonction d'envoi vers l'interface.
func NouveauPont(cfg *Config, api *ClientAPI) *Pont {
	return &Pont{
		cfg:      cfg,
		api:      api,
		versUI:   func(any) {},
		demandes: make(chan Demande, 32),
		statut:   protocole.StatutActif,
	}
}

// BrancherUI donne la fonction qui envoie un message à l'interface.
func (p *Pont) BrancherUI(envoyer func(v any)) { p.versUI = envoyer }

// Soumettre met une demande de l'interface dans la file.
func (p *Pont) Soumettre(d Demande) {
	select {
	case p.demandes <- d:
	default:
		p.refus(d.Type, CodeServeurInjoignable, "trop de demandes en attente")
	}
}

// ConnecteAuServeur donne l'état de la session, annoncé à une interface qui vient de se connecter.
func (p *Pont) ConnecteAuServeur() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.connecte
}

// Demarrer lance la goroutine qui traite les demandes, et celle qui renouvelle le jeton.
func (p *Pont) Demarrer(ctx context.Context) {
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case d := <-p.demandes:
				p.traiterDemande(d)
			}
		}
	}()
	go func() { // renouveler l'access token avant qu'il expire (AccessToken le fait à moins d'une minute)
		minuterie := time.NewTicker(30 * time.Second)
		defer minuterie.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-minuterie.C:
				_, _ = p.api.AccessToken()
			}
		}
	}()
}

// Arreter ferme la session UDP.
func (p *Pont) Arreter() {
	p.mu.Lock()
	s := p.session
	p.session = nil
	p.mu.Unlock()
	if s != nil {
		s.Fermer()
	}
}

// ---------------------------------------------------------------------------------------
// Session UDP : ouverture, surveillance, reconnexion

// annoncerServeur prévient l'interface quand l'état de la session change.
func (p *Pont) annoncerServeur(connecte bool) {
	p.mu.Lock()
	change := p.connecte != connecte
	p.connecte = connecte
	p.mu.Unlock()
	if change {
		p.versUI(msgServeur{Type: "serveur", Connecte: connecte})
	}
}

// ouvrirSession fait la poignée de main UDP, puis le LoginRequest avec un access token valide.
func (p *Pont) ouvrirSession() error {
	jeton, err := p.api.AccessToken() // renouvelé avec /refresh au besoin
	if err != nil {
		return err
	}
	p.mu.Lock()
	statut, ancienne := p.statut, p.session
	p.session = nil
	p.mu.Unlock()
	if ancienne != nil {
		ancienne.Fermer()
	}
	s, err := Connecter(p.cfg.AdresseUDP(), p.cfg.ClePublique(), jeton, statut)
	if err != nil {
		return err
	}
	p.mu.Lock()
	p.session = s
	p.mu.Unlock()
	p.annoncerServeur(true)
	go p.pomperEvenements(s)
	go p.surveiller(s)
	s.LancerPing(p.surPong)
	return nil
}

// surveiller attend la perte de la session (3 essais sans réponse), prévient l'interface
// et refait une poignée de main, en espaçant les essais.
func (p *Pont) surveiller(s *SessionUDP) {
	select {
	case <-s.Fermee():
		return
	case <-s.Perdue():
	}
	s.Fermer()
	p.mu.Lock()
	if p.session == s {
		p.session = nil
	}
	p.mu.Unlock()
	p.annoncerServeur(false)
	log.Printf("session perdue : nouvelle poignée de main bientôt")

	delais := []time.Duration{time.Second, 2 * time.Second, 5 * time.Second}
	for i := 0; ; i++ {
		time.Sleep(delais[min(i, len(delais)-1)])
		p.mu.Lock()
		dejaRouverte := p.session != nil
		p.mu.Unlock()
		if dejaRouverte {
			return
		}
		err := p.ouvrirSession()
		if err == nil {
			log.Printf("session rétablie")
			return
		}
		var e *ErreurAPI
		if errors.As(err, &e) && e.Statut == 401 { // refresh token expiré ou révoqué : il faut se reconnecter
			p.refus("connexion", CodeIdentificationRefusee, "reconnexion impossible : connectez-vous de nouveau")
			return
		}
	}
}

// pomperEvenements traduit les événements de la session jusqu'à sa fermeture.
func (p *Pont) pomperEvenements(s *SessionUDP) {
	for {
		select {
		case <-s.Fermee():
			return
		case m := <-s.Evenements():
			p.traduireEvenement(m)
		}
	}
}

// sessionCourante donne la session UDP ouverte, ou nil.
func (p *Pont) sessionCourante() *SessionUDP {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.session
}

// ---------------------------------------------------------------------------------------
// Réponses vers l'interface

// refus envoie à l'interface un « resultat » en échec. Sans message, on prend celui du code.
func (p *Pont) refus(demande string, code int, message string) {
	if message == "" {
		message = messagesCodes[code]
	}
	p.versUI(msgResultat{Type: "resultat", Demande: demande, Succes: false, Code: code, Message: message})
}

// succes envoie à l'interface un « resultat » réussi.
func (p *Pont) succes(demande, message string) {
	p.versUI(msgResultat{Type: "resultat", Demande: demande, Succes: true, Code: CodeSucces, Message: message})
}

// requete envoie une requête UDP; un refus du serveur (code ≠ 0), une session perdue ou
// l'absence de session reviennent à l'interface en « resultat ».
func (p *Pont) requete(demande string, typ byte, champs ...protocole.Champ) (protocole.Message, bool) {
	s := p.sessionCourante()
	if s == nil {
		p.refus(demande, CodeServeurInjoignable, "pas de session avec le serveur : connectez-vous")
		return protocole.Message{}, false
	}
	m, err := s.Requete(typ, champs)
	if err != nil {
		p.refus(demande, CodeServeurInjoignable, "")
		return protocole.Message{}, false
	}
	if c, err := m.Octet(protocole.ChampCodeResultat); err != nil || c != protocole.CodeSucces {
		p.refus(demande, int(c), "") // codes 3 à 9 recopiés tels quels
		return protocole.Message{}, false
	}
	return m, true
}

// champ raccourcit l'écriture d'un champ TLV.
func champ(etiquette byte, valeur []byte) protocole.Champ {
	return protocole.Champ{Etiquette: etiquette, Valeur: valeur}
}

// commencer retient la partie qui commence (ou reprend).
func (p *Pont) commencer(u protocole.UUID, couleur byte, solitaire bool, demiCoups int) {
	p.mu.Lock()
	p.partie = &partieCourante{uuid: u, couleur: couleur, solitaire: solitaire, demiCoups: demiCoups}
	p.mu.Unlock()
}

// terminer oublie la partie, si c'est bien celle qu'on suit.
func (p *Pont) terminer(u protocole.UUID) {
	p.mu.Lock()
	if p.partie != nil && p.partie.uuid == u {
		p.partie = nil
	}
	p.mu.Unlock()
}

// majDemiCoups retient le nombre de demi-coups joués, pour comparer avec le Pong.
func (p *Pont) majDemiCoups(u protocole.UUID, n int) {
	p.mu.Lock()
	if p.partie != nil && p.partie.uuid == u {
		p.partie.demiCoups = n
	}
	p.mu.Unlock()
}

// nomAdversaire donne « stockfish » en solitaire, « adversaire » en ligne.
func (p *Pont) nomAdversaire(u protocole.UUID) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.partie != nil && p.partie.uuid == u && p.partie.solitaire {
		return "stockfish"
	}
	return "adversaire"
}

// estFinal indique si l'état met fin à la partie.
func estFinal(etat byte) bool {
	return etat == protocole.EtatMat || etat == protocole.EtatPat || etat == protocole.EtatNulle || etat == protocole.EtatAbandon
}

// ---------------------------------------------------------------------------------------
// Demandes de l'interface

// traiterDemande aiguille une demande de l'interface selon son type.
func (p *Pont) traiterDemande(d Demande) {
	switch d.Type {
	case "inscription":
		p.inscription(d)
	case "connexion":
		p.connexion(d)
	case "joueurs":
		liste, err := p.api.Joueurs()
		if err != nil {
			p.refus(d.Type, CodeAPI(err), "")
			return
		}
		p.versUI(msgJoueurs{Type: "joueurs", Joueurs: liste})
	case "parties":
		liste, err := p.api.Parties()
		if err != nil {
			p.refus(d.Type, CodeAPI(err), "")
			return
		}
		p.versUI(msgParties{Type: "parties", Parties: liste})
	case "inviter":
		p.inviter(d)
	case "repondre":
		p.repondre(d)
	case "solitaire":
		p.solitaire(d)
	case "reprendre":
		p.reprendre(d)
	case "jouer":
		p.jouer(d)
	case "coups_possibles":
		p.coupsPossibles(d)
	case "nulle":
		p.nulle(d)
	case "abandonner", "sauvegarder":
		p.quitter(d)
	case "etat":
		if u, ok := p.uuidPartie(d); ok {
			p.resynchroniser(u, d.Type)
		}
	case "statut":
		p.changerStatut(d)
	default:
		p.refus(d.Type, CodeDonneeInvalide, "demande inconnue")
	}
}

// uuidPartie lit l'UUID de partie d'une demande; refuse la demande s'il est mal formé.
func (p *Pont) uuidPartie(d Demande) (protocole.UUID, bool) {
	u, err := protocole.ParseUUID(d.Partie)
	if err != nil {
		p.refus(d.Type, CodeDonneeInvalide, "UUID de partie invalide")
		return u, false
	}
	return u, true
}

// inscription crée un compte par l'API et enregistre le nom reçu dans la configuration.
func (p *Pont) inscription(d Demande) {
	_, nom, err := p.api.Inscription(d.MotDePasse)
	if err != nil {
		p.refus(d.Type, CodeAPI(err), "")
		return
	}
	if err := p.cfg.ChangerUtilisateur(nom); err != nil {
		log.Printf("enregistrement du nom dans la configuration : %v", err)
	}
	p.succes(d.Type, nom) // l'interface affiche le nom généré
}

// connexion fait le login par l'API, puis ouvre la session UDP.
func (p *Pont) connexion(d Demande) {
	nom := p.cfg.NomUtilisateur()
	if nom == "" {
		p.refus(d.Type, CodeDonneeInvalide, "aucun nom d'utilisateur : inscrivez-vous d'abord")
		return
	}
	if err := p.api.Login(nom, d.MotDePasse); err != nil {
		p.refus(d.Type, CodeAPI(err), "")
		return
	}
	if err := p.ouvrirSession(); err != nil {
		switch {
		case errors.Is(err, ErrIdentification):
			p.refus(d.Type, CodeIdentificationRefusee, "")
		case errors.Is(err, ErrSignature):
			p.refus(d.Type, CodeServeurInjoignable, err.Error())
		default:
			p.refus(d.Type, CodeServeurInjoignable, "")
		}
		return
	}
	p.succes(d.Type, nom)
}

// inviter envoie une invitation (GameRequest en ligne).
func (p *Pont) inviter(d Demande) {
	adversaire, err := protocole.ParseUUID(d.Adversaire)
	if err != nil {
		p.refus(d.Type, CodeDonneeInvalide, "UUID de l'adversaire invalide")
		return
	}
	if _, ok := p.requete(d.Type, protocole.GameRequest,
		champ(protocole.ChampModePartie, protocole.Octet(protocole.ModeEnLigne)),
		champ(protocole.ChampUUIDAdversaire, adversaire.Octets())); ok {
		p.succes(d.Type, "invitation envoyée")
	}
}

// repondre accepte ou refuse une invitation; si elle est acceptée, la partie commence.
func (p *Pont) repondre(d Demande) {
	u, ok := p.uuidPartie(d)
	if !ok {
		return
	}
	if d.Accepte == nil {
		p.refus(d.Type, CodeDonneeInvalide, "« accepte » obligatoire")
		return
	}
	reponse := protocole.ReponseRefuser
	if *d.Accepte {
		reponse = protocole.ReponseAccepter
	}
	m, ok := p.requete(d.Type, protocole.GameRequest,
		champ(protocole.ChampUUIDPartie, u.Octets()),
		champ(protocole.ChampReponseInvitation, protocole.Octet(reponse)))
	if !ok {
		return
	}
	if !*d.Accepte {
		p.succes(d.Type, "invitation refusée")
		return
	}
	couleur, _ := m.Octet(protocole.ChampCouleur)
	fen, _ := m.Texte(protocole.ChampPosition)
	p.commencer(u, couleur, false, demiCoupsConnus(fen))
	p.versUI(msgDebut{Type: "debut", Partie: u.String(), Couleur: nomCouleur(couleur), Position: fen})
}

// demiCoupsConnus donne 0 pour la position de départ; sinon (reprise), le nombre reste inconnu
// jusqu'à l'action 7.
func demiCoupsConnus(fen string) int {
	if strings.HasPrefix(fen, "rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq -") {
		return 0
	}
	return -1
}

// solitaire commence une partie contre Stockfish. Si le joueur a les noirs, Stockfish a déjà joué.
func (p *Pont) solitaire(d Demande) {
	champs := []protocole.Champ{champ(protocole.ChampModePartie, protocole.Octet(protocole.ModeSolitaire))}
	if d.Niveau != "" {
		n, ok := niveaux[d.Niveau]
		if !ok {
			p.refus(d.Type, CodeDonneeInvalide, "niveau : debutant, faible, moyen ou expert")
			return
		}
		champs = append(champs, champ(protocole.ChampNiveauStockfish, protocole.Octet(n)))
	}
	m, ok := p.requete(d.Type, protocole.GameRequest, champs...)
	if !ok {
		return
	}
	u, _ := m.UUID(protocole.ChampUUIDPartie)
	couleur, _ := m.Octet(protocole.ChampCouleur)
	fen, _ := m.Texte(protocole.ChampPosition)
	coup, err := m.Texte(protocole.ChampCoup) // présent si le joueur a les noirs
	demi := 0
	if err == nil {
		demi = 1
	}
	p.commencer(u, couleur, true, demi)
	p.versUI(msgDebut{Type: "debut", Partie: u.String(), Couleur: nomCouleur(couleur), Position: fen})
	if err == nil {
		p.versUI(msgCoup{Type: "coup", Partie: u.String(), Joueur: "stockfish", Coup: coup, Etat: "en_cours", Position: fen})
	}
}

// reprendre reprend une partie sauvegardée.
func (p *Pont) reprendre(d Demande) {
	u, ok := p.uuidPartie(d)
	if !ok {
		return
	}
	m, ok := p.requete(d.Type, protocole.GameRequest, champ(protocole.ChampUUIDPartie, u.Octets()))
	if !ok {
		return
	}
	couleur, err1 := m.Octet(protocole.ChampCouleur)
	fen, err2 := m.Texte(protocole.ChampPosition)
	if err1 != nil || err2 != nil { // en ligne : l'adversaire reçoit une nouvelle invitation
		p.succes(d.Type, "invitation de reprise envoyée")
		return
	}
	p.commencer(u, couleur, true, -1) // seul le solitaire reprend aussitôt
	p.versUI(msgDebut{Type: "debut", Partie: u.String(), Couleur: nomCouleur(couleur), Position: fen})
	p.resynchroniser(u, "") // pour connaître les demi-coups et le dernier coup
}

// jouer envoie un coup. En solitaire, la réponse contient aussi le coup de Stockfish.
func (p *Pont) jouer(d Demande) {
	u, ok := p.uuidPartie(d)
	if !ok {
		return
	}
	m, ok := p.requete(d.Type, protocole.ActionRequest,
		champ(protocole.ChampUUIDPartie, u.Octets()),
		champ(protocole.ChampAction, protocole.Octet(protocole.ActionJouerCoup)),
		champ(protocole.ChampCoup, protocole.Texte(d.Coup)))
	if !ok {
		return // l'interface remet la pièce à sa case de départ
	}
	etat, _ := m.Octet(protocole.ChampEtatPartie)
	fen, _ := m.Texte(protocole.ChampPosition)
	demi, _ := m.Int(protocole.ChampDemiCoupsJoues)
	p.majDemiCoups(u, int(demi))
	coupStockfish, err := m.Texte(protocole.ChampCoup)
	if err != nil {
		p.versUI(msgCoup{Type: "coup", Partie: u.String(), Joueur: "moi", Coup: d.Coup, Etat: nomEtat(etat), Position: fen})
	} else {
		// Le serveur ne renvoie que la position APRÈS la réponse de Stockfish : les deux messages la portent.
		p.versUI(msgCoup{Type: "coup", Partie: u.String(), Joueur: "moi", Coup: d.Coup, Etat: "en_cours", Position: fen})
		p.versUI(msgCoup{Type: "coup", Partie: u.String(), Joueur: "stockfish", Coup: coupStockfish, Etat: nomEtat(etat), Position: fen})
	}
	if estFinal(etat) {
		p.versUI(msgFin{Type: "fin", Partie: u.String(), Etat: nomEtat(etat)})
		p.terminer(u)
	}
}

// coupsPossibles demande les coups légaux de la pièce sur une case (action 1).
func (p *Pont) coupsPossibles(d Demande) {
	u, ok := p.uuidPartie(d)
	if !ok {
		return
	}
	m, ok := p.requete(d.Type, protocole.ActionRequest,
		champ(protocole.ChampUUIDPartie, u.Octets()),
		champ(protocole.ChampAction, protocole.Octet(protocole.ActionCoupsPossiblesDeLaPieceSurLaCase26)),
		champ(protocole.ChampCase, protocole.Texte(d.Case)))
	if !ok {
		return
	}
	coups := []string{}
	for _, c := range m.Toutes(protocole.ChampCoup) {
		coups = append(coups, string(c))
	}
	p.versUI(msgCoupsPossibles{Type: "coups_possibles", Partie: u.String(), Coups: coups})
}

// nulle propose, accepte ou refuse la nulle (actions 2, 3 et 4).
func (p *Pont) nulle(d Demande) {
	u, ok := p.uuidPartie(d)
	if !ok {
		return
	}
	actions := map[string]byte{
		"proposer": protocole.ActionProposerNulle,
		"accepter": protocole.ActionAccepterNulle,
		"refuser":  protocole.ActionRefuserNulle,
	}
	action, connu := actions[d.Choix]
	if !connu {
		p.refus(d.Type, CodeDonneeInvalide, "choix : proposer, accepter ou refuser")
		return
	}
	m, ok := p.requete(d.Type, protocole.ActionRequest,
		champ(protocole.ChampUUIDPartie, u.Octets()), champ(protocole.ChampAction, protocole.Octet(action)))
	if !ok {
		return
	}
	if action == protocole.ActionAccepterNulle {
		etat, _ := m.Octet(protocole.ChampEtatPartie)
		p.versUI(msgFin{Type: "fin", Partie: u.String(), Etat: nomEtat(etat)})
		p.terminer(u)
		return
	}
	p.succes(d.Type, d.Choix)
}

// quitter abandonne (action 5) ou sauvegarde et quitte (action 6).
func (p *Pont) quitter(d Demande) {
	u, ok := p.uuidPartie(d)
	if !ok {
		return
	}
	action := protocole.ActionAbandonner
	if d.Type == "sauvegarder" {
		action = protocole.ActionSauvegarderEtQuitter
	}
	m, ok := p.requete(d.Type, protocole.ActionRequest,
		champ(protocole.ChampUUIDPartie, u.Octets()), champ(protocole.ChampAction, protocole.Octet(action)))
	if !ok {
		return
	}
	p.terminer(u)
	if action == protocole.ActionAbandonner {
		etat, _ := m.Octet(protocole.ChampEtatPartie)
		p.versUI(msgFin{Type: "fin", Partie: u.String(), Etat: nomEtat(etat)})
		return
	}
	p.versUI(msgPartie{Type: "suspendue", Partie: u.String()})
}

// changerStatut passe le joueur à actif ou inactif (StatutRequest).
func (p *Pont) changerStatut(d Demande) {
	if d.Actif == nil {
		p.refus(d.Type, CodeDonneeInvalide, "« actif » obligatoire")
		return
	}
	statut := protocole.StatutInactif
	if *d.Actif {
		statut = protocole.StatutActif
	}
	m, ok := p.requete(d.Type, protocole.StatutRequest, champ(protocole.ChampStatut, protocole.Octet(statut)))
	if !ok {
		return
	}
	p.mu.Lock()
	p.statut = statut // gardé pour les prochaines poignées de main
	p.mu.Unlock()
	if u, err := m.UUID(protocole.ChampUUIDPartie); err == nil { // passer à inactif a sauvegardé la partie
		p.terminer(u)
		p.versUI(msgPartie{Type: "suspendue", Partie: u.String()})
	}
	if *d.Actif {
		p.succes(d.Type, "actif")
	} else {
		p.succes(d.Type, "inactif")
	}
}

// resynchroniser demande l'état de la partie (action 7) quand le client a manqué un événement (Pong),
// après une reprise, ou à la demande de l'interface. demande : "" si aucune demande n'est en cause.
func (p *Pont) resynchroniser(u protocole.UUID, demande string) {
	s := p.sessionCourante()
	if s == nil {
		return
	}
	m, err := s.Requete(protocole.ActionRequest, []protocole.Champ{
		champ(protocole.ChampUUIDPartie, u.Octets()),
		champ(protocole.ChampAction, protocole.Octet(protocole.ActionEtatPartie)),
	})
	if err != nil {
		if demande != "" {
			p.refus(demande, CodeServeurInjoignable, "")
		}
		return
	}
	if c, _ := m.Octet(protocole.ChampCodeResultat); c != protocole.CodeSucces {
		p.terminer(u)
		if demande != "" {
			p.refus(demande, int(c), "")
		}
		return
	}
	etat, _ := m.Octet(protocole.ChampEtatPartie)
	fen, _ := m.Texte(protocole.ChampPosition)
	demi, _ := m.Int(protocole.ChampDemiCoupsJoues)
	couleur, _ := m.Octet(protocole.ChampCouleur)

	p.mu.Lock()
	inconnue := p.partie == nil || p.partie.uuid != u
	if inconnue { // reconnexion : on retrouve la partie en cours (le mode reste inconnu : « adversaire »)
		p.partie = &partieCourante{uuid: u, couleur: couleur}
	}
	p.partie.demiCoups = int(demi)
	p.mu.Unlock()

	if inconnue || demande != "" {
		p.versUI(msgDebut{Type: "debut", Partie: u.String(), Couleur: nomCouleur(couleur), Position: fen})
	}
	if dernier, err := m.Texte(protocole.ChampCoup); err == nil {
		// Le dernier coup a été joué par celui qui n'a PAS le trait.
		joueur := p.nomAdversaire(u)
		trait := protocole.CouleurBlanc
		if champs := strings.Fields(fen); len(champs) > 1 && champs[1] == "b" {
			trait = protocole.CouleurNoir
		}
		if trait != couleur {
			joueur = "moi"
		}
		p.versUI(msgCoup{Type: "coup", Partie: u.String(), Joueur: joueur, Coup: dernier, Etat: nomEtat(etat), Position: fen})
	}
}

// surPong compare les demi-coups du Pong avec ceux qu'on connaît. S'il y en a plus, un événement
// a été manqué (un datagramme de relais peut se perdre) : on redemande l'état (action 7).
func (p *Pont) surPong(m protocole.Message) {
	u, err := m.UUID(protocole.ChampUUIDPartie)
	if err != nil {
		return // aucune partie en cours sur le serveur
	}
	demi, _ := m.Int(protocole.ChampDemiCoupsJoues)
	p.mu.Lock()
	manque := p.partie == nil || p.partie.uuid != u || int(demi) > p.partie.demiCoups
	p.mu.Unlock()
	if manque {
		log.Printf("événement manqué (Pong : %d demi-coups) : resynchronisation", demi)
		p.resynchroniser(u, "")
	}
}

// ---------------------------------------------------------------------------------------
// Événements du serveur

// traduireEvenement traduit un Evenement du serveur en message JSON pour l'interface.
func (p *Pont) traduireEvenement(m protocole.Message) {
	typ, _ := m.Octet(protocole.ChampTypeEvenement)
	u, _ := m.UUID(protocole.ChampUUIDPartie)
	partie := u.String()
	switch typ {
	case protocole.EvenementInvitationRecue:
		inviteur, _ := m.UUID(protocole.ChampUUIDAdversaire)
		nom, _ := m.Texte(protocole.ChampNomUtilisateur)
		p.versUI(msgInvitation{Type: "invitation", Partie: partie,
			Adversaire: JoueurAPI{UUID: inviteur.String(), Utilisateur: nom}})
	case protocole.EvenementPartieCommencee:
		couleur, _ := m.Octet(protocole.ChampCouleur)
		fen, _ := m.Texte(protocole.ChampPosition)
		p.commencer(u, couleur, false, demiCoupsConnus(fen))
		p.versUI(msgDebut{Type: "debut", Partie: partie, Couleur: nomCouleur(couleur), Position: fen})
	case protocole.EvenementInvitationRefusee:
		p.versUI(msgResultat{Type: "resultat", Demande: "inviter", Succes: false,
			Code: int(protocole.CodeAdversaireIndisponible), Message: "invitation refusée ou expirée"})
	case protocole.EvenementCoupAdversaire:
		coup, _ := m.Texte(protocole.ChampCoup)
		etat, _ := m.Octet(protocole.ChampEtatPartie)
		fen, _ := m.Texte(protocole.ChampPosition)
		demi, _ := m.Int(protocole.ChampDemiCoupsJoues)
		p.majDemiCoups(u, int(demi))
		p.versUI(msgCoup{Type: "coup", Partie: partie, Joueur: "adversaire", Coup: coup, Etat: nomEtat(etat), Position: fen})
		if estFinal(etat) {
			p.versUI(msgFin{Type: "fin", Partie: partie, Etat: nomEtat(etat)})
			p.terminer(u)
		}
	case protocole.EvenementNulleProposee:
		p.versUI(msgPartie{Type: "nulle_proposee", Partie: partie})
	case protocole.EvenementNulleRefusee:
		p.versUI(msgResultat{Type: "resultat", Demande: "nulle", Succes: false,
			Code: int(protocole.CodeAdversaireIndisponible), Message: "nulle refusée"})
	case protocole.EvenementFinPartie:
		etat, _ := m.Octet(protocole.ChampEtatPartie)
		p.versUI(msgFin{Type: "fin", Partie: partie, Etat: nomEtat(etat)})
		p.terminer(u)
	case protocole.EvenementPartieSuspendue:
		p.versUI(msgPartie{Type: "suspendue", Partie: partie})
		p.terminer(u)
	}
}
