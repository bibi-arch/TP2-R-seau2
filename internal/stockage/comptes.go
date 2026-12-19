// comptes.go — Requêtes sur les comptes.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package stockage

import (
	"context"
	"database/sql"
	"errors"

	"echecs/internal/protocole"
)

// Compte : aucune donnée personnelle (ni nom ni prénom). Le nom d'utilisateur est généré
// par le serveur, et seul le hachage bcrypt du mot de passe est gardé.
type Compte struct {
	UUID        protocole.UUID
	Utilisateur string
	Hachage     string
}

// CreerCompte ajoute un compte. Il retourne false si le nom d'utilisateur existe déjà
// (INSERT IGNORE n'ajoute rien quand la contrainte UNIQUE est violée) : l'API en tire alors un autre.
func (b *BD) CreerCompte(ctx context.Context, c Compte) (bool, error) {
	return uneLigne(b.db.ExecContext(ctx,
		`INSERT IGNORE INTO comptes (uuid, utilisateur, hachage) VALUES (?, ?, ?)`,
		c.UUID.String(), c.Utilisateur, c.Hachage))
}

// CompteParNom retrouve un compte par son nom d'utilisateur (POST /login).
func (b *BD) CompteParNom(ctx context.Context, nom string) (Compte, error) {
	return b.unCompte(ctx, `SELECT uuid, utilisateur, hachage FROM comptes WHERE utilisateur = ?`, nom)
}

// CompteParUUID retrouve un compte par son UUID (le sub d'un jeton).
func (b *BD) CompteParUUID(ctx context.Context, u protocole.UUID) (Compte, error) {
	return b.unCompte(ctx, `SELECT uuid, utilisateur, hachage FROM comptes WHERE uuid = ?`, u.String())
}

// unCompte exécute une requête qui retourne au plus un compte.
func (b *BD) unCompte(ctx context.Context, requete string, arg any) (Compte, error) {
	var c Compte
	var u string
	err := b.db.QueryRowContext(ctx, requete, arg).Scan(&u, &c.Utilisateur, &c.Hachage)
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrIntrouvable
	}
	if err != nil {
		return c, err
	}
	c.UUID, err = protocole.ParseUUID(u)
	return c, err
}
