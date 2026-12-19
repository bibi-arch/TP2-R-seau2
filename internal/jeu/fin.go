// fin.go — Détection des fins de partie.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package jeu

import "echecs/internal/protocole"

// Détection de la fin d'une partie (Stockfish ne la déclare pas). EtatApres est une fonction
// pure : elle reçoit ce que Stockfish a dit (échec, nombre de coups légaux) et l'historique,
// et se teste sans Stockfish.
//
// Dans l'ordre :
//   - mat : aucun coup légal, et le roi est en échec;
//   - pat : aucun coup légal, sans échec;
//   - nulle par la règle des 50 coups : compteur de demi-coups de la FEN = 100;
//   - nulle par répétition : la position (4 premiers champs) paraît pour la 3ᵉ fois;
//   - nulle par matériel insuffisant;
//   - sinon : échec ou en cours.
//
// Simplification de l'énoncé : le serveur applique lui-même la nulle des 50 coups et la nulle
// par répétition, sans qu'un joueur la réclame.

// EtatApres calcule l'état (champ 19) d'une position. historique contient les clés de
// répétition de toutes les positions de la partie, position courante comprise.
func EtatApres(fen string, enEchec bool, nbCoupsLegaux int, historique []string) (byte, error) {
	pos, err := LireFEN(fen)
	if err != nil {
		return 0, err
	}
	if nbCoupsLegaux == 0 {
		if enEchec {
			return protocole.EtatMat, nil
		}
		return protocole.EtatPat, nil
	}
	if pos.DemiCoups >= 100 {
		return protocole.EtatNulle, nil
	}
	cle := CleRepetition(fen)
	fois := 0
	for _, h := range historique {
		if h == cle {
			fois++
		}
	}
	if fois >= 3 {
		return protocole.EtatNulle, nil
	}
	if MaterielInsuffisant(pos) {
		return protocole.EtatNulle, nil
	}
	if enEchec {
		return protocole.EtatEchec, nil
	}
	return protocole.EtatEnCours, nil
}

// EstFinale indique si un état met fin à la partie (mat, pat, nulle, abandon).
func EstFinale(etat byte) bool {
	return etat == protocole.EtatMat || etat == protocole.EtatPat ||
		etat == protocole.EtatNulle || etat == protocole.EtatAbandon
}
