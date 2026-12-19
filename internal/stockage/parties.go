// parties.go — Parties : lecture et mises à jour conditionnelles.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package stockage

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"echecs/internal/protocole"
)

// États d'une partie dans la base (son cycle de vie). Le champ 19 du protocole est gardé à
// part, dans EtatJeu : 0 à 5 (en cours, échec, pat, mat, nulle, abandon); 6 (suspendue) se
// déduit de Etat == EtatSuspendue.
const (
	EtatEnAttente = "en_attente" // invitation envoyée, pas encore acceptée
	EtatEnCours   = "en_cours"
	EtatSuspendue = "suspendue" // sauvegardée : paraît dans GET /parties
	EtatTerminee  = "terminee"
)

// Partie : joueurs, position FEN, historique des positions (pour la répétition), état, tour
// (2ᵉ champ de la FEN), niveau de Stockfish, expiration.
type Partie struct {
	UUID          protocole.UUID
	Mode          byte           // protocole.ModeSolitaire ou protocole.ModeEnLigne
	JoueurA       protocole.UUID // l'inviteur, ou le joueur en solitaire
	JoueurB       protocole.UUID // l'invité; nul en solitaire (l'adversaire est Stockfish)
	Invite        protocole.UUID // qui doit répondre à l'invitation en attente (nul sinon)
	CouleurA      byte           // couleur de A
	CouleurConnue bool           // false tant qu'une nouvelle invitation n'est pas acceptée
	Niveau        byte           // niveau de Stockfish, gardé pour qu'une reprise garde le même adversaire
	Etat          string
	EstReprise    bool // invitation de reprise : refusée ou expirée, la partie redevient suspendue
	EtatJeu       byte
	FEN           string
	Historique    []string // clés de répétition de toutes les positions de la partie
	DernierCoup   string
	DemiCoups     int // demi-coups joués depuis le début (champ 24)
	NullePar      protocole.UUID
	Expiration    time.Time
	MiseAJour     time.Time
}

// Participe indique si le joueur fait partie de la partie.
func (p Partie) Participe(joueur protocole.UUID) bool {
	return p.JoueurA == joueur || (!p.JoueurB.EstNul() && p.JoueurB == joueur)
}

// CouleurDe donne la couleur du joueur (protocole.CouleurBlanc ou protocole.CouleurNoir).
func (p Partie) CouleurDe(joueur protocole.UUID) byte {
	if joueur == p.JoueurA {
		return p.CouleurA
	}
	return 1 - p.CouleurA
}

// Adversaire donne l'autre joueur (nul en solitaire).
func (p Partie) Adversaire(joueur protocole.UUID) protocole.UUID {
	if joueur == p.JoueurA {
		return p.JoueurB
	}
	return p.JoueurA
}

const colonnes = `uuid, mode, joueur_a, joueur_b, invite, couleur_a, niveau, etat, est_reprise,
	etat_jeu, fen, historique, dernier_coup, demi_coups, nulle_par, expiration, mise_a_jour`

// nulOuTexte : un UUID nul devient NULL dans la base.
func nulOuTexte(u protocole.UUID) any {
	if u.EstNul() {
		return nil
	}
	return u.String()
}

// lireUUID fait l'inverse de nulOuTexte : NULL donne un UUID nul.
func lireUUID(s sql.NullString) protocole.UUID {
	if !s.Valid {
		return protocole.UUID{}
	}
	u, _ := protocole.ParseUUID(s.String)
	return u
}

// scanneur est ce qu'ont en commun *sql.Row et *sql.Rows : lirePartie sert aux deux.
type scanneur interface{ Scan(dest ...any) error }

// lirePartie lit une ligne de la table parties, colonnes dans l'ordre de la constante colonnes.
func lirePartie(s scanneur) (Partie, error) {
	var p Partie
	var u, a, historique string
	var bb, invite, nulle sql.NullString
	var couleur sql.NullByte
	err := s.Scan(&u, &p.Mode, &a, &bb, &invite, &couleur, &p.Niveau, &p.Etat, &p.EstReprise,
		&p.EtatJeu, &p.FEN, &historique, &p.DernierCoup, &p.DemiCoups, &nulle, &p.Expiration, &p.MiseAJour)
	if err != nil {
		return p, err
	}
	p.UUID, _ = protocole.ParseUUID(u)
	p.JoueurA, _ = protocole.ParseUUID(a)
	p.JoueurB, p.Invite, p.NullePar = lireUUID(bb), lireUUID(invite), lireUUID(nulle)
	p.CouleurA, p.CouleurConnue = couleur.Byte, couleur.Valid
	if historique != "" {
		p.Historique = strings.Split(historique, "\n")
	}
	return p, nil
}

// plusieurs lit toutes les parties qui répondent à la fin de requête donnée (WHERE ...).
func (b *BD) plusieurs(ctx context.Context, requete string, args ...any) ([]Partie, error) {
	lignes, err := b.db.QueryContext(ctx, `SELECT `+colonnes+` FROM parties `+requete, args...)
	if err != nil {
		return nil, err
	}
	defer lignes.Close()
	var parties []Partie
	for lignes.Next() {
		p, err := lirePartie(lignes)
		if err != nil {
			return nil, err
		}
		parties = append(parties, p)
	}
	return parties, lignes.Err()
}

// CreerPartie ajoute une partie; elle expire après duree (2 min pour une invitation, 10 min sinon).
func (b *BD) CreerPartie(ctx context.Context, p Partie, duree time.Duration) error {
	var couleur any
	if p.CouleurConnue {
		couleur = p.CouleurA
	}
	_, err := b.db.ExecContext(ctx,
		`INSERT INTO parties (`+colonnes+`)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NOW() + INTERVAL ? SECOND, NOW())`,
		p.UUID.String(), p.Mode, p.JoueurA.String(), nulOuTexte(p.JoueurB), nulOuTexte(p.Invite), couleur,
		p.Niveau, p.Etat, p.EstReprise, p.EtatJeu, p.FEN, strings.Join(p.Historique, "\n"), p.DernierCoup,
		p.DemiCoups, nulOuTexte(p.NullePar), secondes(duree))
	return err
}

// ChargerPartie lit une partie par son UUID.
func (b *BD) ChargerPartie(ctx context.Context, u protocole.UUID) (Partie, error) {
	p, err := lirePartie(b.db.QueryRowContext(ctx, `SELECT `+colonnes+` FROM parties WHERE uuid = ?`, u.String()))
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrIntrouvable
	}
	return p, err
}

// PartiesActives : les parties en cours et les invitations en attente du joueur
// (règle « une seule partie à la fois » : une invitation compte comme une partie).
func (b *BD) PartiesActives(ctx context.Context, joueur protocole.UUID) ([]Partie, error) {
	return b.plusieurs(ctx, `WHERE etat IN ('en_attente', 'en_cours') AND (joueur_a = ? OR joueur_b = ?)
		ORDER BY mise_a_jour DESC`, joueur.String(), joueur.String())
}

// PartieEnCours donne la partie en cours du joueur, s'il en a une (Pong, statut inactif).
func (b *BD) PartieEnCours(ctx context.Context, joueur protocole.UUID) (Partie, bool, error) {
	parties, err := b.plusieurs(ctx, `WHERE etat = 'en_cours' AND (joueur_a = ? OR joueur_b = ?)
		ORDER BY mise_a_jour DESC LIMIT 1`, joueur.String(), joueur.String())
	if err != nil || len(parties) == 0 {
		return Partie{}, false, err
	}
	return parties[0], true, nil
}

// InvitationsDe : les invitations en attente où le joueur est inviteur ou invité.
func (b *BD) InvitationsDe(ctx context.Context, joueur protocole.UUID) ([]Partie, error) {
	return b.plusieurs(ctx, `WHERE etat = 'en_attente' AND (joueur_a = ? OR joueur_b = ?)`,
		joueur.String(), joueur.String())
}

// PartiesSauvegardees : les parties suspendues du joueur (GET /parties).
func (b *BD) PartiesSauvegardees(ctx context.Context, joueur protocole.UUID) ([]Partie, error) {
	return b.plusieurs(ctx, `WHERE etat = 'suspendue' AND (joueur_a = ? OR joueur_b = ?)
		ORDER BY mise_a_jour DESC`, joueur.String(), joueur.String())
}

// PartiesExpirees : parties en cours sans coup depuis l'expiration (10 min).
func (b *BD) PartiesExpirees(ctx context.Context) ([]Partie, error) {
	return b.plusieurs(ctx, `WHERE etat = 'en_cours' AND expiration < NOW()`)
}

// InvitationsExpirees : invitations en attente depuis plus de 2 minutes.
func (b *BD) InvitationsExpirees(ctx context.Context) ([]Partie, error) {
	return b.plusieurs(ctx, `WHERE etat = 'en_attente' AND expiration < NOW()`)
}

// EnregistrerCoup enregistre la nouvelle position, à condition que personne n'ait modifié la
// partie entre-temps (concurrence optimiste : le nombre de demi-coups doit être celui qu'on a lu).
// L'expiration est repoussée de duree (10 min après le dernier coup).
func (b *BD) EnregistrerCoup(ctx context.Context, p Partie, demiCoupsLus int, duree time.Duration) (bool, error) {
	return uneLigne(b.db.ExecContext(ctx,
		`UPDATE parties SET fen = ?, historique = ?, dernier_coup = ?, demi_coups = ?, etat_jeu = ?, etat = ?,
		        nulle_par = NULL, expiration = NOW() + INTERVAL ? SECOND, mise_a_jour = NOW()
		 WHERE uuid = ? AND etat = 'en_cours' AND demi_coups = ?`,
		p.FEN, strings.Join(p.Historique, "\n"), p.DernierCoup, p.DemiCoups, p.EtatJeu, p.Etat,
		secondes(duree), p.UUID.String(), demiCoupsLus))
}

// Suspendre : la mise à jour conditionnelle de l'énoncé, sans la condition sur l'expiration
// (action 6, passage à inactif, session fermée). true : c'est cet appel qui a suspendu la partie.
func (b *BD) Suspendre(ctx context.Context, u protocole.UUID) (bool, error) {
	return uneLigne(b.db.ExecContext(ctx,
		`UPDATE parties SET etat = 'suspendue', nulle_par = NULL, mise_a_jour = NOW()
		 WHERE uuid = ? AND etat = 'en_cours'`, u.String()))
}

// SuspendreSiExpiree : la mise à jour conditionnelle de l'énoncé. Plusieurs pods la font, un
// seul voit RowsAffected() == 1 : lui seul relaie l'événement 7.
func (b *BD) SuspendreSiExpiree(ctx context.Context, u protocole.UUID) (bool, error) {
	return uneLigne(b.db.ExecContext(ctx,
		`UPDATE parties SET etat = 'suspendue', nulle_par = NULL, mise_a_jour = NOW()
		 WHERE uuid = ? AND etat = 'en_cours' AND expiration < NOW()`, u.String()))
}

// Terminer met fin à la partie (nulle acceptée, abandon) avec l'état du champ 19.
func (b *BD) Terminer(ctx context.Context, u protocole.UUID, etatJeu byte) (bool, error) {
	return uneLigne(b.db.ExecContext(ctx,
		`UPDATE parties SET etat = 'terminee', etat_jeu = ?, nulle_par = NULL, mise_a_jour = NOW()
		 WHERE uuid = ? AND etat = 'en_cours'`, etatJeu, u.String()))
}

// ProposerNulle retient qui a proposé la nulle (action 2); nul : la proposition est retirée (action 4).
func (b *BD) ProposerNulle(ctx context.Context, u, joueur protocole.UUID) (bool, error) {
	return uneLigne(b.db.ExecContext(ctx,
		`UPDATE parties SET nulle_par = ? WHERE uuid = ? AND etat = 'en_cours'`, nulOuTexte(joueur), u.String()))
}

// AccepterInvitation démarre la partie avec la couleur de A.
func (b *BD) AccepterInvitation(ctx context.Context, u protocole.UUID, couleurA byte, duree time.Duration) (bool, error) {
	return uneLigne(b.db.ExecContext(ctx,
		`UPDATE parties SET etat = 'en_cours', couleur_a = ?, invite = NULL, est_reprise = 0,
		        expiration = NOW() + INTERVAL ? SECOND, mise_a_jour = NOW()
		 WHERE uuid = ? AND etat = 'en_attente'`, couleurA, secondes(duree), u.String()))
}

// AnnulerInvitation : une nouvelle invitation est supprimée; une invitation de reprise rend
// la partie suspendue (elle ne doit pas être perdue). seulementExpiree : ajoute la condition
// sur l'expiration (vérification périodique : un seul pod gagne).
func (b *BD) AnnulerInvitation(ctx context.Context, p Partie, seulementExpiree bool) (bool, error) {
	condition := ` WHERE uuid = ? AND etat = 'en_attente'`
	if seulementExpiree {
		condition += ` AND expiration < NOW()`
	}
	if p.EstReprise {
		return uneLigne(b.db.ExecContext(ctx,
			`UPDATE parties SET etat = 'suspendue', invite = NULL, est_reprise = 0, mise_a_jour = NOW()`+condition,
			p.UUID.String()))
	}
	return uneLigne(b.db.ExecContext(ctx, `DELETE FROM parties`+condition, p.UUID.String()))
}

// ReprendreSolitaire remet en cours une partie suspendue contre Stockfish.
func (b *BD) ReprendreSolitaire(ctx context.Context, u protocole.UUID, duree time.Duration) (bool, error) {
	return uneLigne(b.db.ExecContext(ctx,
		`UPDATE parties SET etat = 'en_cours', expiration = NOW() + INTERVAL ? SECOND, mise_a_jour = NOW()
		 WHERE uuid = ? AND etat = 'suspendue'`, secondes(duree), u.String()))
}

// InviterReprise : une partie en ligne suspendue redevient une invitation, adressée à l'adversaire.
func (b *BD) InviterReprise(ctx context.Context, u, invite protocole.UUID, duree time.Duration) (bool, error) {
	return uneLigne(b.db.ExecContext(ctx,
		`UPDATE parties SET etat = 'en_attente', est_reprise = 1, invite = ?,
		        expiration = NOW() + INTERVAL ? SECOND, mise_a_jour = NOW()
		 WHERE uuid = ? AND etat = 'suspendue'`, invite.String(), secondes(duree), u.String()))
}
