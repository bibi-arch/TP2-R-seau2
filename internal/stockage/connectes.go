// connectes.go — Joueurs connectés.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package stockage

import (
	"context"
	"time"

	"echecs/internal/protocole"
)

// Joueurs connectés : statut (actif ou inactif) et dernier signe de vie, tenus à jour par le
// pod qui détient la session du joueur. id_session identifie la session courante : un pod ne
// retire ou ne met à jour que SA session, jamais une session plus récente ouverte ailleurs.

// Joueur est un joueur connecté, tel que GET /joueurs le retourne.
type Joueur struct {
	UUID        string `json:"uuid"`
	Utilisateur string `json:"utilisateur"`
}

// sansPartieActive : aucune partie en cours ni invitation en attente (« une seule partie à la fois »).
const sansPartieActive = `NOT EXISTS (SELECT 1 FROM parties p
	WHERE p.etat IN ('en_attente', 'en_cours') AND (p.joueur_a = c.joueur OR p.joueur_b = c.joueur))`

// EnregistrerConnecte ajoute le joueur, ou remplace sa session précédente (LoginRequest).
func (b *BD) EnregistrerConnecte(ctx context.Context, joueur, idSession protocole.UUID, pod string, statut byte) error {
	_, err := b.db.ExecContext(ctx,
		`INSERT INTO connectes (joueur, id_session, pod, statut, vu_le) VALUES (?, ?, ?, ?, NOW())
		 ON DUPLICATE KEY UPDATE id_session = VALUES(id_session), pod = VALUES(pod),
		                         statut = VALUES(statut), vu_le = NOW()`,
		joueur.String(), idSession.String(), pod, statut)
	return err
}

// SigneDeVie met à jour le dernier signe de vie (Ping). false : la session a été remplacée.
func (b *BD) SigneDeVie(ctx context.Context, joueur, idSession protocole.UUID) (bool, error) {
	return uneLigne(b.db.ExecContext(ctx,
		`UPDATE connectes SET vu_le = NOW() WHERE joueur = ? AND id_session = ?`,
		joueur.String(), idSession.String()))
}

// ChangerStatut enregistre le nouveau statut (StatutRequest).
func (b *BD) ChangerStatut(ctx context.Context, joueur, idSession protocole.UUID, statut byte) error {
	_, err := b.db.ExecContext(ctx,
		`UPDATE connectes SET statut = ?, vu_le = NOW() WHERE joueur = ? AND id_session = ?`,
		statut, joueur.String(), idSession.String())
	return err
}

// RetirerConnecte retire le joueur quand SA session est fermée. false : la ligne appartenait
// déjà à une session plus récente (sur ce pod ou un autre), qu'il ne faut pas toucher.
func (b *BD) RetirerConnecte(ctx context.Context, joueur, idSession protocole.UUID) (bool, error) {
	return uneLigne(b.db.ExecContext(ctx,
		`DELETE FROM connectes WHERE joueur = ? AND id_session = ?`,
		joueur.String(), idSession.String()))
}

// Disponible : connecté (signe de vie récent), actif, et sans partie en cours.
// fenetre : la durée après laquelle une session silencieuse est fermée (30 s).
func (b *BD) Disponible(ctx context.Context, joueur protocole.UUID, fenetre time.Duration) (bool, error) {
	var n int
	err := b.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM connectes c
		 WHERE c.joueur = ? AND c.statut = 1 AND c.vu_le > NOW() - INTERVAL ? SECOND AND `+sansPartieActive,
		joueur.String(), secondes(fenetre)).Scan(&n)
	return n > 0, err
}

// JoueursDisponibles : la liste de GET /joueurs (sans le demandeur lui-même).
func (b *BD) JoueursDisponibles(ctx context.Context, sauf protocole.UUID, fenetre time.Duration) ([]Joueur, error) {
	lignes, err := b.db.QueryContext(ctx,
		`SELECT co.uuid, co.utilisateur FROM connectes c JOIN comptes co ON co.uuid = c.joueur
		 WHERE c.statut = 1 AND c.vu_le > NOW() - INTERVAL ? SECOND AND c.joueur <> ? AND `+sansPartieActive+`
		 ORDER BY co.utilisateur`,
		secondes(fenetre), sauf.String())
	if err != nil {
		return nil, err
	}
	defer lignes.Close()
	joueurs := []Joueur{} // liste vide → [] en JSON, pas null
	for lignes.Next() {
		var j Joueur
		if err := lignes.Scan(&j.UUID, &j.Utilisateur); err != nil {
			return nil, err
		}
		joueurs = append(joueurs, j)
	}
	return joueurs, lignes.Err()
}
