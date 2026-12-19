// stockage.go — Connexion à MariaDB et création des tables.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

// Package stockage regroupe l'accès à la base MariaDB, partagée par tous les pods.
//
// Ce qui est partagé entre les pods : les comptes, les parties, les joueurs connectés et les
// jetons révoqués. Toutes les requêtes sont paramétrées (?), jamais construites par
// concaténation (cours 10). Les durées sont calculées par la base (NOW() + INTERVAL) :
// tous les pods partagent ainsi la même horloge.
//
// Énoncé : « Plusieurs pods », « Manifestes » (Base de données).
package stockage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"time"

	_ "github.com/go-sql-driver/mysql" // pilote MySQL/MariaDB pour database/sql
)

// ErrIntrouvable : aucune ligne ne correspond.
var ErrIntrouvable = errors.New("introuvable")

// BD est la connexion à la base (un pool de connexions, sûr pour plusieurs goroutines).
type BD struct {
	db *sql.DB
}

// DSN construit la chaîne de connexion.
//   - parseTime=true : les DATETIME deviennent des time.Time;
//   - clientFoundRows=true : RowsAffected compte les lignes TROUVÉES par le WHERE, même si
//     leurs valeurs ne changent pas (par exemple deux signes de vie dans la même seconde).
//     Les mises à jour conditionnelles restent justes : une ligne qui ne passe plus le
//     WHERE n'est pas trouvée.
func DSN(utilisateur, motDePasse, hote string, port int, base string) string {
	return fmt.Sprintf("%s:%s@tcp(%s:%d)/%s?parseTime=true&clientFoundRows=true",
		utilisateur, motDePasse, hote, port, base)
}

// Ouvrir se connecte à la base, en l'attendant si elle n'est pas encore prête (le pod MariaDB
// peut démarrer après le serveur), puis crée les tables si elles n'existent pas.
func Ouvrir(ctx context.Context, dsn string) (*BD, error) {
	db, err := sql.Open("mysql", dsn) // ne se connecte pas encore
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(10) // chaque pod garde au plus 10 connexions vers MariaDB
	db.SetConnMaxLifetime(5 * time.Minute)

	for essai := 1; ; essai++ {
		ctxPing, annuler := context.WithTimeout(ctx, 2*time.Second)
		err = db.PingContext(ctxPing)
		annuler()
		if err == nil {
			break
		}
		if essai == 30 {
			return nil, fmt.Errorf("base de données injoignable : %w", err)
		}
		log.Printf("base de données pas encore prête (%v) : nouvel essai dans 2 s", err)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}

	b := &BD{db: db}
	if err := b.creerTables(ctx); err != nil {
		return nil, err
	}
	return b, nil
}

// Ping vérifie que la base répond (sonde /readyz).
func (b *BD) Ping(ctx context.Context) error { return b.db.PingContext(ctx) }

// Fermer ferme le pool de connexions.
func (b *BD) Fermer() error { return b.db.Close() }

// creerTables crée les tables si elles n'existent pas. Deux pods peuvent démarrer en même
// temps : CREATE TABLE IF NOT EXISTS peut s'exécuter deux fois sans erreur.
func (b *BD) creerTables(ctx context.Context) error {
	tables := []string{
		`CREATE TABLE IF NOT EXISTS comptes (
			uuid        CHAR(36)    NOT NULL PRIMARY KEY,
			utilisateur VARCHAR(64) NOT NULL UNIQUE,
			hachage     VARCHAR(72) NOT NULL,
			cree_le     DATETIME    NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS jetons_revoques (
			jti    CHAR(36) NOT NULL PRIMARY KEY,
			expire DATETIME NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS connectes (
			joueur     CHAR(36)    NOT NULL PRIMARY KEY,
			id_session CHAR(36)    NOT NULL,
			pod        VARCHAR(64) NOT NULL,
			statut     TINYINT     NOT NULL,
			vu_le      DATETIME    NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS parties (
			uuid         CHAR(36)     NOT NULL PRIMARY KEY,
			mode         TINYINT      NOT NULL,
			joueur_a     CHAR(36)     NOT NULL,
			joueur_b     CHAR(36)     NULL,
			invite       CHAR(36)     NULL,
			couleur_a    TINYINT      NULL,
			niveau       TINYINT      NOT NULL DEFAULT 2,
			etat         VARCHAR(12)  NOT NULL,
			est_reprise  TINYINT      NOT NULL DEFAULT 0,
			etat_jeu     TINYINT      NOT NULL DEFAULT 0,
			fen          VARCHAR(100) NOT NULL,
			historique   MEDIUMTEXT   NOT NULL,
			dernier_coup VARCHAR(5)   NOT NULL DEFAULT '',
			demi_coups   INT          NOT NULL DEFAULT 0,
			nulle_par    CHAR(36)     NULL,
			expiration   DATETIME     NOT NULL,
			mise_a_jour  DATETIME     NOT NULL,
			INDEX idx_joueur_a (joueur_a),
			INDEX idx_joueur_b (joueur_b),
			INDEX idx_etat (etat, expiration)
		)`,
	}
	for _, t := range tables {
		if _, err := b.db.ExecContext(ctx, t); err != nil {
			return fmt.Errorf("création des tables : %w", err)
		}
	}
	return nil
}

// secondes convertit une durée pour « INTERVAL ? SECOND ».
func secondes(d time.Duration) int { return int(d / time.Second) }

// uneLigne indique si une mise à jour conditionnelle a touché exactement une ligne :
// c'est ainsi qu'un seul pod « gagne » quand plusieurs font la même vérification.
func uneLigne(res sql.Result, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n == 1, nil
}
