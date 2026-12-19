// parties.go — Traitement des parties : invitations, coups, nulle, abandon.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package serveur

import (
	"context"
	"crypto/rand"
	"errors"
	"log"
	"strings"

	"echecs/internal/jeu"
	"echecs/internal/protocole"
	"echecs/internal/stockage"
)

// Énoncé : « Déroulement d'une partie ». Un joueur n'a qu'une partie à la fois (une invitation
// en attente compte). Toutes les modifications passent par des mises à jour conditionnelles :
// si deux pods agissent sur la même partie en même temps, un seul réussit.

// evenement construit les champs d'un Evenement : 25 (type), 2 (partie), puis les siens.
func evenement(typ byte, partie protocole.UUID, autres ...protocole.Champ) []protocole.Champ {
	return append([]protocole.Champ{
		champ(protocole.ChampTypeEvenement, protocole.Octet(typ)),
		champ(protocole.ChampUUIDPartie, partie.Octets()),
	}, autres...)
}

// livrer envoie un événement à un joueur, par le relais : le pod qui détient sa session
// (peut-être celui-ci) le chiffre avec ses clés. C'est le SEUL chemin des événements : on ne
// prend jamais le verrou d'une autre session pendant un traitement (pas d'interblocage).
func (s *Serveur) livrer(joueur protocole.UUID, champs []protocole.Champ) {
	if joueur.EstNul() {
		return // solitaire : l'adversaire est Stockfish
	}
	s.relayer(messageRelais{Genre: genreEvenement, Joueur: joueur.String(), Champs: champs})
}

// tirerCouleur tire une couleur au hasard (crypto/rand).
func tirerCouleur() byte {
	b := make([]byte, 1)
	_, _ = rand.Read(b)
	return b[0] & 1 // 0 blancs, 1 noirs
}

// couleurDuTrait donne la couleur qui doit jouer (2ᵉ champ de la FEN : w ou b).
func couleurDuTrait(fen string) byte {
	if champs := strings.Fields(fen); len(champs) > 1 && champs[1] == "b" {
		return protocole.CouleurNoir
	}
	return protocole.CouleurBlanc
}

// occupe indique si le joueur a déjà une partie en cours ou une invitation, en dehors de « sauf ».
func (s *Serveur) occupe(ctx context.Context, joueur, sauf protocole.UUID) (bool, error) {
	actives, err := s.bd.PartiesActives(ctx, joueur)
	if err != nil {
		return false, err
	}
	for _, p := range actives {
		if p.UUID != sauf {
			return true, nil
		}
	}
	return false, nil
}

// suspendrePartieDe suspend la partie en cours du joueur (statut inactif, session fermée) et
// prévient l'adversaire (événement 7).
func (s *Serveur) suspendrePartieDe(ctx context.Context, joueur protocole.UUID) (protocole.UUID, bool) {
	p, enCours, err := s.bd.PartieEnCours(ctx, joueur)
	if err != nil || !enCours {
		return protocole.UUID{}, false
	}
	gagne, err := s.bd.Suspendre(ctx, p.UUID)
	if err != nil || !gagne {
		return protocole.UUID{}, false
	}
	s.livrer(p.Adversaire(joueur), evenement(protocole.EvenementPartieSuspendue, p.UUID))
	return p.UUID, true
}

// annulerInvitationsDe annule les invitations en attente du joueur; l'autre reçoit l'événement 2.
func (s *Serveur) annulerInvitationsDe(ctx context.Context, joueur protocole.UUID) {
	invitations, err := s.bd.InvitationsDe(ctx, joueur)
	if err != nil {
		log.Printf("invitations de %s : %v", joueur, err)
		return
	}
	for _, p := range invitations {
		if gagne, err := s.bd.AnnulerInvitation(ctx, p, false); err == nil && gagne {
			s.livrer(p.Adversaire(joueur), evenement(protocole.EvenementInvitationRefusee, p.UUID))
		}
	}
}

// reponseGame construit un GameResponse avec son code et ses autres champs.
func reponseGame(c byte, autres ...protocole.Champ) (byte, []protocole.Champ, error) {
	return protocole.GameResponse, append([]protocole.Champ{code(c)}, autres...), nil
}

// traiterGame aiguille un GameRequest selon sa forme, qu'on reconnaît aux champs présents.
func (s *Serveur) traiterGame(ctx context.Context, sess *Session, m protocole.Message) (byte, []protocole.Champ, error) {
	switch {
	case m.A(protocole.ChampModePartie):
		return s.nouvellePartie(ctx, sess, m)
	case m.A(protocole.ChampUUIDPartie) && m.A(protocole.ChampReponseInvitation):
		return s.repondreInvitation(ctx, sess, m)
	case m.A(protocole.ChampUUIDPartie):
		return s.reprendrePartie(ctx, sess, m)
	}
	return 0, nil, errors.New("GameRequest : forme inconnue")
}

// nouvellePartie crée une partie : {15 mode; 21 en ligne; 7 en solitaire, niveau moyen par défaut}.
func (s *Serveur) nouvellePartie(ctx context.Context, sess *Session, m protocole.Message) (byte, []protocole.Champ, error) {
	mode, err := m.Octet(protocole.ChampModePartie)
	if err != nil || mode > protocole.ModeEnLigne {
		return 0, nil, errors.New("GameRequest : mode invalide")
	}
	joueur := sess.joueur

	if mode == protocole.ModeSolitaire {
		niveau := protocole.NiveauMoyen
		if m.A(protocole.ChampNiveauStockfish) {
			if niveau, err = m.Octet(protocole.ChampNiveauStockfish); err != nil || niveau > protocole.NiveauExpert {
				return 0, nil, errors.New("GameRequest : niveau invalide")
			}
		}
		if dejaPris, err := s.occupe(ctx, joueur, protocole.UUID{}); err != nil || dejaPris {
			return codeOuErreur(protocole.GameResponse, protocole.CodePartieEnCours, err)
		}
		p := stockage.Partie{
			UUID: protocole.NouvelUUID(), Mode: protocole.ModeSolitaire, JoueurA: joueur,
			CouleurA: tirerCouleur(), CouleurConnue: true, Niveau: niveau,
			Etat: stockage.EtatEnCours, EtatJeu: protocole.EtatEnCours,
			FEN: jeu.FENDepart, Historique: []string{jeu.CleRepetition(jeu.FENDepart)},
		}
		var coupStockfish string
		if p.CouleurA == protocole.CouleurNoir { // les blancs jouent en premier : ici, Stockfish
			if coupStockfish, err = s.sf.MeilleurCoup(p.FEN, niveau); err != nil {
				return 0, nil, err
			}
			r, err := s.sf.JouerCoup(p.FEN, coupStockfish, p.Historique)
			if err != nil {
				return 0, nil, err
			}
			p.FEN, p.EtatJeu, p.DernierCoup, p.DemiCoups = r.FEN, r.Etat, coupStockfish, 1
			p.Historique = append(p.Historique, r.Cle)
		}
		if err := s.bd.CreerPartie(ctx, p, s.cfg.DureePartie); err != nil {
			return 0, nil, err
		}
		champs := []protocole.Champ{
			champ(protocole.ChampUUIDPartie, p.UUID.Octets()),
			champ(protocole.ChampCouleur, protocole.Octet(p.CouleurA)),
			champ(protocole.ChampPosition, protocole.Texte(p.FEN)),
		}
		if coupStockfish != "" {
			champs = append(champs, champ(protocole.ChampCoup, protocole.Texte(coupStockfish)))
		}
		return reponseGame(protocole.CodeSucces, champs...)
	}

	// En ligne : B doit exister (sinon 3), être connecté, actif, sans partie et différent de A (sinon 4).
	cible, err := m.UUID(protocole.ChampUUIDAdversaire)
	if err != nil {
		return 0, nil, err
	}
	if cible == joueur {
		return reponseGame(protocole.CodeAdversaireIndisponible)
	}
	if _, err := s.bd.CompteParUUID(ctx, cible); errors.Is(err, stockage.ErrIntrouvable) {
		return reponseGame(protocole.CodeJoueurInconnu)
	} else if err != nil {
		return 0, nil, err
	}
	if dejaPris, err := s.occupe(ctx, joueur, protocole.UUID{}); err != nil || dejaPris {
		return codeOuErreur(protocole.GameResponse, protocole.CodePartieEnCours, err)
	}
	if libre, err := s.bd.Disponible(ctx, cible, s.cfg.DureeSession); err != nil || !libre {
		return codeOuErreur(protocole.GameResponse, protocole.CodeAdversaireIndisponible, err)
	}
	p := stockage.Partie{
		UUID: protocole.NouvelUUID(), Mode: protocole.ModeEnLigne, JoueurA: joueur, JoueurB: cible,
		Invite: cible, Niveau: protocole.NiveauMoyen, Etat: stockage.EtatEnAttente, EtatJeu: protocole.EtatEnCours,
		FEN: jeu.FENDepart, Historique: []string{jeu.CleRepetition(jeu.FENDepart)},
	}
	if err := s.bd.CreerPartie(ctx, p, s.cfg.DureeInvitation); err != nil {
		return 0, nil, err
	}
	s.livrer(cible, evenement(protocole.EvenementInvitationRecue, p.UUID,
		champ(protocole.ChampUUIDAdversaire, joueur.Octets()),
		champ(protocole.ChampNomUtilisateur, protocole.Texte(sess.nom))))
	return reponseGame(protocole.CodeSucces, champ(protocole.ChampUUIDPartie, p.UUID.Octets()))
}

// repondreInvitation accepte ou refuse une invitation : {2 partie, 23 réponse}.
func (s *Serveur) repondreInvitation(ctx context.Context, sess *Session, m protocole.Message) (byte, []protocole.Champ, error) {
	u, err := m.UUID(protocole.ChampUUIDPartie)
	if err != nil {
		return 0, nil, err
	}
	reponse, err := m.Octet(protocole.ChampReponseInvitation)
	if err != nil || reponse > protocole.ReponseAccepter {
		return 0, nil, errors.New("GameRequest : réponse invalide")
	}
	p, err := s.bd.ChargerPartie(ctx, u)
	if errors.Is(err, stockage.ErrIntrouvable) || (err == nil && (p.Etat != stockage.EtatEnAttente || p.Invite != sess.joueur)) {
		return reponseGame(protocole.CodePartieInexistante)
	}
	if err != nil {
		return 0, nil, err
	}
	inviteur := p.Adversaire(sess.joueur)

	if reponse == protocole.ReponseRefuser {
		if gagne, err := s.bd.AnnulerInvitation(ctx, p, false); err != nil || !gagne {
			return codeOuErreur(protocole.GameResponse, protocole.CodePartieInexistante, err)
		}
		s.livrer(inviteur, evenement(protocole.EvenementInvitationRefusee, u))
		return reponseGame(protocole.CodeSucces, champ(protocole.ChampUUIDPartie, u.Octets()))
	}

	if dejaPris, err := s.occupe(ctx, sess.joueur, u); err != nil || dejaPris {
		return codeOuErreur(protocole.GameResponse, protocole.CodePartieEnCours, err)
	}
	// Nouvelle partie : couleurs tirées au hasard. Reprise : chacun garde sa couleur.
	if !p.CouleurConnue {
		p.CouleurA = tirerCouleur()
	}
	if gagne, err := s.bd.AccepterInvitation(ctx, u, p.CouleurA, s.cfg.DureePartie); err != nil || !gagne {
		return codeOuErreur(protocole.GameResponse, protocole.CodePartieInexistante, err)
	}
	s.livrer(inviteur, evenement(protocole.EvenementPartieCommencee, u,
		champ(protocole.ChampCouleur, protocole.Octet(p.CouleurDe(inviteur))),
		champ(protocole.ChampPosition, protocole.Texte(p.FEN))))
	return reponseGame(protocole.CodeSucces,
		champ(protocole.ChampUUIDPartie, u.Octets()),
		champ(protocole.ChampCouleur, protocole.Octet(p.CouleurDe(sess.joueur))),
		champ(protocole.ChampPosition, protocole.Texte(p.FEN)))
}

// reprendrePartie reprend une partie sauvegardée : {2 seulement}. En solitaire, elle reprend aussitôt; en ligne,
// l'adversaire doit être disponible (sinon 4) et reçoit une nouvelle invitation.
func (s *Serveur) reprendrePartie(ctx context.Context, sess *Session, m protocole.Message) (byte, []protocole.Champ, error) {
	u, err := m.UUID(protocole.ChampUUIDPartie)
	if err != nil {
		return 0, nil, err
	}
	p, err := s.bd.ChargerPartie(ctx, u)
	if errors.Is(err, stockage.ErrIntrouvable) || (err == nil && (p.Etat != stockage.EtatSuspendue || !p.Participe(sess.joueur))) {
		return reponseGame(protocole.CodePartieInexistante)
	}
	if err != nil {
		return 0, nil, err
	}
	if dejaPris, err := s.occupe(ctx, sess.joueur, protocole.UUID{}); err != nil || dejaPris {
		return codeOuErreur(protocole.GameResponse, protocole.CodePartieEnCours, err)
	}

	if p.Mode == protocole.ModeSolitaire {
		if gagne, err := s.bd.ReprendreSolitaire(ctx, u, s.cfg.DureePartie); err != nil || !gagne {
			return codeOuErreur(protocole.GameResponse, protocole.CodePartieInexistante, err)
		}
		return reponseGame(protocole.CodeSucces,
			champ(protocole.ChampUUIDPartie, u.Octets()),
			champ(protocole.ChampCouleur, protocole.Octet(p.CouleurDe(sess.joueur))),
			champ(protocole.ChampPosition, protocole.Texte(p.FEN)))
	}

	adversaire := p.Adversaire(sess.joueur)
	if libre, err := s.bd.Disponible(ctx, adversaire, s.cfg.DureeSession); err != nil || !libre {
		return codeOuErreur(protocole.GameResponse, protocole.CodeAdversaireIndisponible, err)
	}
	if gagne, err := s.bd.InviterReprise(ctx, u, adversaire, s.cfg.DureeInvitation); err != nil || !gagne {
		return codeOuErreur(protocole.GameResponse, protocole.CodePartieInexistante, err)
	}
	s.livrer(adversaire, evenement(protocole.EvenementInvitationRecue, u,
		champ(protocole.ChampUUIDAdversaire, sess.joueur.Octets()),
		champ(protocole.ChampNomUtilisateur, protocole.Texte(sess.nom))))
	return reponseGame(protocole.CodeSucces, champ(protocole.ChampUUIDPartie, u.Octets()))
}

// codeOuErreur retourne l'erreur interne s'il y en a une (aucune réponse), sinon une réponse avec ce code.
func codeOuErreur(typ, c byte, err error) (byte, []protocole.Champ, error) {
	if err != nil {
		return 0, nil, err
	}
	return typ, []protocole.Champ{code(c)}, nil
}

// reponseAction construit un ActionResponse avec son code et ses autres champs.
func reponseAction(c byte, autres ...protocole.Champ) (byte, []protocole.Champ, error) {
	return protocole.ActionResponse, append([]protocole.Champ{code(c)}, autres...), nil
}

// traiterAction traite un ActionRequest {2 partie, 16 action, 17 ou 26 selon l'action}.
func (s *Serveur) traiterAction(ctx context.Context, sess *Session, m protocole.Message) (byte, []protocole.Champ, error) {
	u, err := m.UUID(protocole.ChampUUIDPartie)
	if err != nil {
		return 0, nil, err
	}
	action, err := m.Octet(protocole.ChampAction)
	if err != nil {
		return 0, nil, err
	}
	p, err := s.bd.ChargerPartie(ctx, u)
	if errors.Is(err, stockage.ErrIntrouvable) || (err == nil && (p.Etat != stockage.EtatEnCours || !p.Participe(sess.joueur))) {
		return reponseAction(protocole.CodePartieInexistante) // inexistante, terminée ou suspendue
	}
	if err != nil {
		return 0, nil, err
	}
	adversaire := p.Adversaire(sess.joueur) // nul en solitaire

	switch action {
	case protocole.ActionJouerCoup:
		return s.jouer(ctx, sess, p, m)

	case protocole.ActionCoupsPossiblesDeLaPieceSurLaCase26:
		depart, err := m.Texte(protocole.ChampCase)
		if err != nil {
			return 0, nil, err
		}
		if !jeu.CaseBienFormee(depart) {
			return reponseAction(protocole.CodeCoupInvalide)
		}
		coups, err := s.sf.CoupsPossibles(p.FEN, depart)
		if err != nil {
			return 0, nil, err
		}
		champs := []protocole.Champ{}
		for _, c := range coups { // le champ 17 répété : un par coup légal de cette pièce
			champs = append(champs, champ(protocole.ChampCoup, protocole.Texte(c)))
		}
		return reponseAction(protocole.CodeSucces, champs...)

	case protocole.ActionProposerNulle:
		if p.Mode == protocole.ModeSolitaire {
			s.livrer(sess.joueur, evenement(protocole.EvenementNulleRefusee, u)) // Stockfish refuse
			return reponseAction(protocole.CodeSucces)
		}
		if gagne, err := s.bd.ProposerNulle(ctx, u, sess.joueur); err != nil || !gagne {
			return codeOuErreur(protocole.ActionResponse, protocole.CodePartieInexistante, err)
		}
		s.livrer(adversaire, evenement(protocole.EvenementNulleProposee, u))
		return reponseAction(protocole.CodeSucces)

	case protocole.ActionAccepterNulle:
		if adversaire.EstNul() || p.NullePar != adversaire {
			return reponseAction(protocole.CodePartieInexistante) // aucune nulle proposée par l'adversaire
		}
		if gagne, err := s.bd.Terminer(ctx, u, protocole.EtatNulle); err != nil || !gagne {
			return codeOuErreur(protocole.ActionResponse, protocole.CodePartieInexistante, err)
		}
		etat := champ(protocole.ChampEtatPartie, protocole.Octet(protocole.EtatNulle))
		s.livrer(adversaire, evenement(protocole.EvenementFinPartie, u, etat))
		return reponseAction(protocole.CodeSucces, etat)

	case protocole.ActionRefuserNulle:
		if adversaire.EstNul() || p.NullePar != adversaire {
			return reponseAction(protocole.CodePartieInexistante)
		}
		if _, err := s.bd.ProposerNulle(ctx, u, protocole.UUID{}); err != nil {
			return 0, nil, err
		}
		s.livrer(adversaire, evenement(protocole.EvenementNulleRefusee, u))
		return reponseAction(protocole.CodeSucces)

	case protocole.ActionAbandonner:
		if gagne, err := s.bd.Terminer(ctx, u, protocole.EtatAbandon); err != nil || !gagne {
			return codeOuErreur(protocole.ActionResponse, protocole.CodePartieInexistante, err)
		}
		etat := champ(protocole.ChampEtatPartie, protocole.Octet(protocole.EtatAbandon))
		s.livrer(adversaire, evenement(protocole.EvenementFinPartie, u, etat))
		return reponseAction(protocole.CodeSucces, etat)

	case protocole.ActionSauvegarderEtQuitter:
		if gagne, err := s.bd.Suspendre(ctx, u); err != nil || !gagne {
			return codeOuErreur(protocole.ActionResponse, protocole.CodePartieInexistante, err)
		}
		s.livrer(adversaire, evenement(protocole.EvenementPartieSuspendue, u))
		return reponseAction(protocole.CodeSucces)

	case protocole.ActionEtatPartie:
		champs := []protocole.Champ{
			champ(protocole.ChampEtatPartie, protocole.Octet(p.EtatJeu)),
			champ(protocole.ChampPosition, protocole.Texte(p.FEN)),
			champ(protocole.ChampDemiCoupsJoues, protocole.Int(uint32(p.DemiCoups))),
			champ(protocole.ChampCouleur, protocole.Octet(p.CouleurDe(sess.joueur))),
		}
		if p.DernierCoup != "" {
			champs = append(champs, champ(protocole.ChampCoup, protocole.Texte(p.DernierCoup)))
		}
		return reponseAction(protocole.CodeSucces, champs...)
	}
	return 0, nil, errors.New("ActionRequest : action inconnue")
}

// jouer traite l'action 0 : vérifie le tour (sinon 7) et le coup (sinon 5), joue le coup avec Stockfish,
// calcule l'état; en solitaire, Stockfish répond aussitôt.
func (s *Serveur) jouer(ctx context.Context, sess *Session, p stockage.Partie, m protocole.Message) (byte, []protocole.Champ, error) {
	coup, err := m.Texte(protocole.ChampCoup)
	if err != nil {
		return 0, nil, err
	}
	if !jeu.CoupBienForme(coup) {
		return reponseAction(protocole.CodeCoupInvalide)
	}
	if couleurDuTrait(p.FEN) != p.CouleurDe(sess.joueur) {
		return reponseAction(protocole.CodePasVotreTour)
	}
	r, err := s.sf.JouerCoup(p.FEN, coup, p.Historique)
	if errors.Is(err, jeu.ErrCoupInvalide) {
		return reponseAction(protocole.CodeCoupInvalide)
	}
	if err != nil {
		return 0, nil, err
	}
	demiCoupsLus := p.DemiCoups
	p.FEN, p.EtatJeu, p.DernierCoup, p.DemiCoups = r.FEN, r.Etat, coup, p.DemiCoups+1
	p.Historique = append(p.Historique, r.Cle)

	var coupStockfish string
	if p.Mode == protocole.ModeSolitaire && !jeu.EstFinale(p.EtatJeu) {
		if coupStockfish, err = s.sf.MeilleurCoup(p.FEN, p.Niveau); err != nil {
			return 0, nil, err
		}
		r2, err := s.sf.JouerCoup(p.FEN, coupStockfish, p.Historique)
		if err != nil {
			return 0, nil, err
		}
		p.FEN, p.EtatJeu, p.DernierCoup, p.DemiCoups = r2.FEN, r2.Etat, coupStockfish, p.DemiCoups+1
		p.Historique = append(p.Historique, r2.Cle)
	}
	if jeu.EstFinale(p.EtatJeu) {
		p.Etat = stockage.EtatTerminee
	}
	if gagne, err := s.bd.EnregistrerCoup(ctx, p, demiCoupsLus, s.cfg.DureePartie); err != nil || !gagne {
		return codeOuErreur(protocole.ActionResponse, protocole.CodePartieInexistante, err)
	}

	etat := champ(protocole.ChampEtatPartie, protocole.Octet(p.EtatJeu))
	position := champ(protocole.ChampPosition, protocole.Texte(p.FEN))
	demi := champ(protocole.ChampDemiCoupsJoues, protocole.Int(uint32(p.DemiCoups)))
	if p.Mode == protocole.ModeEnLigne {
		s.livrer(p.Adversaire(sess.joueur), evenement(protocole.EvenementCoupAdversaire, p.UUID,
			champ(protocole.ChampCoup, protocole.Texte(coup)), etat, position, demi))
	}
	champs := []protocole.Champ{etat, position, demi}
	if coupStockfish != "" {
		champs = append(champs, champ(protocole.ChampCoup, protocole.Texte(coupStockfish)))
	}
	return reponseAction(protocole.CodeSucces, champs...)
}
