// messages.go — Traitement des messages Login, Ping et Statut.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package serveur

import (
	"context"
	"errors"
	"log"

	"echecs/internal/jeton"
	"echecs/internal/protocole"
	"echecs/internal/stockage"
)

// champ raccourcit l'écriture d'un champ TLV.
func champ(etiquette byte, valeur []byte) protocole.Champ {
	return protocole.Champ{Etiquette: etiquette, Valeur: valeur}
}

// code construit le champ 8 (code de résultat).
func code(c byte) protocole.Champ { return champ(protocole.ChampCodeResultat, protocole.Octet(c)) }

// traiterLogin répond à un LoginRequest {22 jeton, 6 statut} par un LoginResponse {8, 10 si succès}.
// Le jeton est validé exactement comme l'API (même paquet jeton). L'identité vient du compte
// désigné par le sub : le client ne peut pas la choisir.
func (s *Serveur) traiterLogin(ctx context.Context, sess *Session, m protocole.Message) (byte, []protocole.Champ, error) {
	brut, err := m.Texte(protocole.ChampJeton)
	if err != nil {
		return 0, nil, err
	}
	statut, err := m.Octet(protocole.ChampStatut)
	if err != nil || statut > protocole.StatutActif {
		return 0, nil, errors.New("LoginRequest : statut invalide")
	}
	refus := []protocole.Champ{code(protocole.CodeIdentificationRefusee)}

	claims, err := s.jetons.ValiderAccess(ctx, brut)
	if errors.Is(err, jeton.ErrJetonInvalide) {
		return protocole.LoginResponse, refus, nil
	}
	if err != nil {
		return 0, nil, err
	}
	joueur, err := protocole.ParseUUID(claims.Subject)
	if err != nil {
		return protocole.LoginResponse, refus, nil
	}
	if sess.identifie && sess.joueur != joueur {
		return protocole.LoginResponse, refus, nil // une session ne change pas de joueur
	}
	compte, err := s.bd.CompteParUUID(ctx, joueur)
	if errors.Is(err, stockage.ErrIntrouvable) {
		return protocole.LoginResponse, refus, nil
	}
	if err != nil {
		return 0, nil, err
	}
	if err := s.bd.EnregistrerConnecte(ctx, joueur, sess.id, s.cfg.Pod, statut); err != nil {
		return 0, nil, err
	}

	sess.identifie, sess.joueur, sess.nom, sess.statut = true, joueur, compte.Utilisateur, statut

	// Si le joueur avait déjà une session, la nouvelle la remplace : sur ce pod, tout de suite;
	// sur un autre pod, par le relais (le pod qui détient l'ancienne la ferme).
	s.mu.Lock()
	if ancienne := s.parJoueur[joueur]; ancienne != nil && ancienne != sess {
		s.retirerLocalement(ancienne)
	}
	sess.inscritSous = joueur
	s.parJoueur[joueur] = sess
	s.mu.Unlock()
	s.relayer(messageRelais{Genre: genreFermer, Joueur: joueur.String(), Garder: sess.id.String()})

	log.Printf("%s identifié (session %s, %v)", compte.Utilisateur, sess.id, sess.adresse)
	return protocole.LoginResponse, []protocole.Champ{
		code(protocole.CodeSucces),
		champ(protocole.ChampNomUtilisateur, protocole.Texte(compte.Utilisateur)),
	}, nil
}

// traiterPing répond au Ping par un Pong {2 et 24 si une partie est en cours}. Le client compare le nombre
// de demi-coups avec ce qu'il connaît : s'il en connaît moins, il a manqué un événement.
func (s *Serveur) traiterPing(ctx context.Context, sess *Session) (byte, []protocole.Champ, error) {
	if courante, err := s.bd.SigneDeVie(ctx, sess.joueur, sess.id); err != nil {
		log.Printf("signe de vie de %s : %v", sess.nom, err)
	} else if !courante {
		log.Printf("la session %s de %s a été remplacée ailleurs", sess.id, sess.nom)
	}
	var champs []protocole.Champ
	p, enCours, err := s.bd.PartieEnCours(ctx, sess.joueur)
	if err != nil {
		log.Printf("Ping de %s : %v", sess.nom, err)
	}
	if enCours {
		champs = append(champs,
			champ(protocole.ChampUUIDPartie, p.UUID.Octets()),
			champ(protocole.ChampDemiCoupsJoues, protocole.Int(uint32(p.DemiCoups))))
	}
	return protocole.Pong, champs, nil
}

// traiterStatut répond à un StatutRequest {6} par un StatutResponse {8, 2 si une partie a été suspendue}.
// Passer à inactif sauvegarde la partie en cours (comme l'action 6) et annule les invitations.
func (s *Serveur) traiterStatut(ctx context.Context, sess *Session, m protocole.Message) (byte, []protocole.Champ, error) {
	statut, err := m.Octet(protocole.ChampStatut)
	if err != nil || statut > protocole.StatutActif {
		return 0, nil, errors.New("StatutRequest : statut invalide")
	}
	if err := s.bd.ChangerStatut(ctx, sess.joueur, sess.id, statut); err != nil {
		return 0, nil, err
	}
	sess.statut = statut
	champs := []protocole.Champ{code(protocole.CodeSucces)}
	if statut == protocole.StatutInactif {
		if partie, suspendue := s.suspendrePartieDe(ctx, sess.joueur); suspendue {
			champs = append(champs, champ(protocole.ChampUUIDPartie, partie.Octets()))
		}
		s.annulerInvitationsDe(ctx, sess.joueur)
	}
	return protocole.StatutResponse, champs, nil
}
