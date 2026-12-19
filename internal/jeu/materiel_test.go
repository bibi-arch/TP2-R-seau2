// materiel_test.go — Tests du matériel insuffisant.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package jeu

import "testing"

// TestMaterielInsuffisant reprend chaque ligne du tableau de l'énoncé, puis des cas où la partie continue.
func TestMaterielInsuffisant(t *testing.T) {
	cas := []struct {
		nom   string
		fen   string
		nulle bool
	}{
		// Nulle
		{"rois seuls", "8/8/8/4k3/8/8/8/4K3 w - - 0 1", true},
		{"un seul fou", "8/8/8/4k3/8/8/8/2B1K3 w - - 0 1", true},
		{"un seul cavalier", "8/8/8/4k3/8/8/8/1N2K3 w - - 0 1", true},
		{"un fou de chaque côté, cases foncées (c1 et f8)", "5b2/8/8/4k3/8/8/8/2B1K3 w - - 0 1", true},
		{"un fou noir seul", "8/8/8/4k3/8/8/2b5/4K3 w - - 0 1", true},

		// La partie continue
		{"fous de couleurs différentes (c1 foncée, e8 claire)", "4b3/8/8/4k3/8/8/8/2B1K3 w - - 0 1", false},
		{"un pion", "8/8/8/4k3/8/8/4P3/4K3 w - - 0 1", false},
		{"une tour", "8/8/8/4k3/8/8/8/R3K3 w - - 0 1", false},
		{"une dame", "8/8/8/4k3/8/8/8/3QK3 w - - 0 1", false},
		{"deux cavaliers du même côté", "8/8/8/4k3/8/8/8/1N2K1N1 w - - 0 1", false},
		{"fou et cavalier du même côté", "8/8/8/4k3/8/8/8/1NB1K3 w - - 0 1", false},
		{"deux fous du même côté, même couleur", "8/8/8/4k3/8/8/8/2B1KB2 w - - 0 1", false},
		{"position de départ", FENDepart, false},
	}
	for _, c := range cas {
		pos, err := LireFEN(c.fen)
		if err != nil {
			t.Fatalf("%s : %v", c.nom, err)
		}
		if obtenu := MaterielInsuffisant(pos); obtenu != c.nulle {
			t.Errorf("%s : MaterielInsuffisant = %v, attendu %v", c.nom, obtenu, c.nulle)
		}
	}
}

// TestCaseFoncee vérifie la couleur de quelques cases : a1 foncée, h1 claire, c1 et f8 foncées.
func TestCaseFoncee(t *testing.T) {
	cas := map[string]bool{"a1": true, "h1": false, "c1": true, "f8": true, "e8": false, "h8": true}
	for nom, foncee := range cas {
		p := Piece{Colonne: int(nom[0]-'a') + 1, Rangee: int(nom[1] - '0')}
		if caseFoncee(p) != foncee {
			t.Errorf("%s : foncée = %v, attendu %v", nom, caseFoncee(p), foncee)
		}
	}
}
