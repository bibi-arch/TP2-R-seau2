// expiration.go — Expiration des invitations et des parties suspendues.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package serveur

import (
	"context"
	"log"
	"time"

	"echecs/internal/protocole"
)

// verifications lance les vérifications périodiques de chaque pod. Personne ne joue dans une
// partie qui expire : aucun message n'arrive pour déclencher la suspension, d'où ces vérifications.
func (s *Serveur) verifications(ctx context.Context) {
	sessions := time.NewTicker(5 * time.Second)
	parties := time.NewTicker(30 * time.Second)
	defer sessions.Stop()
	defer parties.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-sessions.C:
			s.fermerSessionsSilencieuses()
		case <-parties.C:
			ctxBD, annuler := context.WithTimeout(ctx, 20*time.Second)
			s.expirerParties(ctxBD)
			annuler()
		}
	}
}

// fermerSessionsSilencieuses ferme les sessions sans aucun message depuis 30 secondes.
func (s *Serveur) fermerSessionsSilencieuses() {
	limite := time.Now().Add(-s.cfg.DureeSession)
	var silencieuses []*Session
	s.mu.RLock()
	for _, sess := range s.parAdresse {
		if sess.dernierMessage().Before(limite) {
			silencieuses = append(silencieuses, sess)
		}
	}
	s.mu.RUnlock() // jamais de verrou de session pendant que s.mu est tenu
	for _, sess := range silencieuses {
		s.fermerSession(sess)
	}
}

// fermerSession ferme une session : le joueur est retiré des joueurs connectés, et sa partie en cours est aussitôt
// suspendue (avec la même mise à jour conditionnelle; événement 7 à l'adversaire). Si ce pod
// tombe avant de le faire, l'expiration de 10 minutes prend le relais.
func (s *Serveur) fermerSession(sess *Session) {
	s.mu.Lock()
	s.retirerLocalement(sess)
	s.mu.Unlock()

	sess.mu.Lock()
	identifie, joueur, id, nom := sess.identifie, sess.joueur, sess.id, sess.nom
	sess.mu.Unlock()
	log.Printf("session %s (%s) fermée : aucun message depuis %v", id, nom, s.cfg.DureeSession)
	if !identifie {
		return
	}
	ctx, annuler := context.WithTimeout(context.Background(), 10*time.Second)
	defer annuler()
	// Seulement si la ligne « connectes » est encore la nôtre : si le joueur s'est reconnecté
	// ailleurs entre-temps, sa partie continue avec la nouvelle session.
	if retire, err := s.bd.RetirerConnecte(ctx, joueur, id); err != nil || !retire {
		return
	}
	s.suspendrePartieDe(ctx, joueur)
	s.annulerInvitationsDe(ctx, joueur)
}

// expirerParties suspend les parties sans coup depuis 10 minutes et annule les invitations de plus de 2 minutes.
// Plusieurs pods font la même vérification, mais un seul voit sa requête conditionnelle
// modifier la ligne (RowsAffected() == 1) : lui seul relaie l'événement.
func (s *Serveur) expirerParties(ctx context.Context) {
	expirees, err := s.bd.PartiesExpirees(ctx)
	if err != nil {
		log.Printf("parties expirées : %v", err)
	}
	for _, p := range expirees {
		if gagne, err := s.bd.SuspendreSiExpiree(ctx, p.UUID); err == nil && gagne {
			log.Printf("partie %s suspendue : expirée", p.UUID)
			s.livrer(p.JoueurA, evenement(protocole.EvenementPartieSuspendue, p.UUID))
			s.livrer(p.JoueurB, evenement(protocole.EvenementPartieSuspendue, p.UUID))
		}
	}

	invitations, err := s.bd.InvitationsExpirees(ctx)
	if err != nil {
		log.Printf("invitations expirées : %v", err)
	}
	for _, p := range invitations {
		if gagne, err := s.bd.AnnulerInvitation(ctx, p, true); err == nil && gagne {
			log.Printf("invitation %s expirée", p.UUID)
			s.livrer(p.JoueurA, evenement(protocole.EvenementInvitationRefusee, p.UUID))
			s.livrer(p.JoueurB, evenement(protocole.EvenementInvitationRefusee, p.UUID))
		}
	}

	if err := s.bd.NettoyerRevoques(ctx); err != nil {
		log.Printf("ménage des jetons révoqués : %v", err)
	}
}
