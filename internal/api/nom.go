// nom.go — Noms d'utilisateur générés et règles des mots de passe.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package api

import (
	"crypto/rand"
	"fmt"
	"math/big"
)

// Le nom d'utilisateur : deux mots tirés d'une liste et un nombre de 4 chiffres
// (par exemple cavalier-rapide-4821), tirés au hasard avec crypto/rand.
var (
	mots1 = []string{"cavalier", "fou", "tour", "dame", "roi", "pion", "gambit", "roque", "echiquier", "pat",
		"mat", "sicilienne", "catalane", "ouverture", "finale", "fianchetto", "zugzwang", "promotion", "clouage", "fourchette"}
	mots2 = []string{"rapide", "ruse", "calme", "hardi", "agile", "brave", "discret", "fougueux", "patient", "subtil",
		"vif", "tenace", "audacieux", "prudent", "malin", "sage", "fier", "habile", "solide", "furtif"}
)

// tirer donne un entier aléatoire dans [0, n), avec crypto/rand (imprévisible).
func tirer(n int) (int, error) {
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		return 0, err
	}
	return int(v.Int64()), nil
}

// GenererNom tire un nom d'utilisateur. Si le nom existe déjà, l'inscription en tire un autre.
func GenererNom() (string, error) {
	i, err := tirer(len(mots1))
	if err != nil {
		return "", err
	}
	j, err := tirer(len(mots2))
	if err != nil {
		return "", err
	}
	n, err := tirer(9000) // 1000 à 9999 : toujours 4 chiffres
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s-%s-%d", mots1[i], mots2[j], 1000+n), nil
}
