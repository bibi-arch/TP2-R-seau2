// jetons.go — Jetons révoqués.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package stockage

import (
	"context"
	"time"
)

// Révocation des jetons par le jti (POST /logout). Le même jeton peut être présenté à l'API
// d'un pod, puis au LoginRequest UDP d'un autre : la révocation doit donc être en base,
// vue par tous les pods.

// Revoquer ajoute un jti à la liste des jetons révoqués, jusqu'à son expiration.
func (b *BD) Revoquer(ctx context.Context, jti string, expire time.Time) error {
	_, err := b.db.ExecContext(ctx,
		`INSERT IGNORE INTO jetons_revoques (jti, expire) VALUES (?, ?)`, jti, expire.UTC())
	return err
}

// EstRevoque indique si un jti a été révoqué.
func (b *BD) EstRevoque(ctx context.Context, jti string) (bool, error) {
	var n int
	err := b.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM jetons_revoques WHERE jti = ?`, jti).Scan(&n)
	return n > 0, err
}

// NettoyerRevoques oublie les jetons révoqués déjà expirés : ils seraient refusés de toute façon.
func (b *BD) NettoyerRevoques(ctx context.Context) error {
	_, err := b.db.ExecContext(ctx, `DELETE FROM jetons_revoques WHERE expire < UTC_TIMESTAMP()`)
	return err
}
