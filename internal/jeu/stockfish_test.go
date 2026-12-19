// stockfish_test.go — Tests avec le vrai Stockfish (sautés s'il est absent).
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package jeu

import (
	"errors"
	"os"
	"os/exec"
	"testing"
	"time"

	"echecs/internal/protocole"
)

// demarrerPourTest lance Stockfish s'il est installé (variable STOCKFISH, ou stockfish dans
// le PATH); sinon le test est sauté.
func demarrerPourTest(t *testing.T) *Stockfish {
	t.Helper()
	chemin := os.Getenv("STOCKFISH")
	if chemin == "" {
		var err error
		if chemin, err = exec.LookPath("stockfish"); err != nil {
			t.Skip("Stockfish introuvable : définir STOCKFISH pour lancer ce test")
		}
	}
	sf, err := Demarrer(chemin, 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sf.Fermer)
	return sf
}

// TestStockfishCoupsLegaux compte les 20 coups du départ et les 2 coups du cavalier g1.
func TestStockfishCoupsLegaux(t *testing.T) {
	sf := demarrerPourTest(t)
	coups, err := sf.CoupsLegaux(FENDepart)
	if err != nil {
		t.Fatal(err)
	}
	if len(coups) != 20 {
		t.Errorf("%d coups légaux au départ, attendu 20", len(coups))
	}
	cavalier, _ := sf.CoupsPossibles(FENDepart, "g1")
	if len(cavalier) != 2 {
		t.Errorf("cavalier g1 : %v, attendu g1f3 et g1h3", cavalier)
	}
}

// TestStockfishJouerCoup joue e2e4, puis vérifie qu'un coup illégal est refusé.
func TestStockfishJouerCoup(t *testing.T) {
	sf := demarrerPourTest(t)
	r, err := sf.JouerCoup(FENDepart, "e2e4", []string{CleRepetition(FENDepart)})
	if err != nil {
		t.Fatal(err)
	}
	if r.FEN != "rnbqkbnr/pppppppp/8/8/4P3/8/PPPP1PPP/RNBQKBNR b KQkq - 0 1" || r.Etat != protocole.EtatEnCours {
		t.Errorf("après e2e4 : %q, état %d", r.FEN, r.Etat)
	}
	if _, err := sf.JouerCoup(FENDepart, "e2e5", nil); !errors.Is(err, ErrCoupInvalide) {
		t.Errorf("e2e5 devrait être refusé, obtenu %v", err)
	}
}

// TestStockfishMat joue le mat du sot (1. f3 e5 2. g4 Dh4#).
func TestStockfishMat(t *testing.T) {
	sf := demarrerPourTest(t)
	r, err := sf.JouerCoup("rnbqkbnr/pppp1ppp/8/4p3/6P1/5P2/PPPPP2P/RNBQKBNR b KQkq - 0 2", "d8h4", nil)
	if err != nil {
		t.Fatal(err)
	}
	if r.Etat != protocole.EtatMat {
		t.Errorf("état %d après Dh4, attendu mat (%d)", r.Etat, protocole.EtatMat)
	}
}

// TestStockfishPat vérifie qu'une position de pat n'a aucun coup légal.
func TestStockfishPat(t *testing.T) {
	sf := demarrerPourTest(t)
	coups, err := sf.CoupsLegaux("7k/5Q2/6K1/8/8/8/8/8 b - - 0 1")
	if err != nil {
		t.Fatal(err)
	}
	if len(coups) != 0 {
		t.Errorf("pat : %v, attendu aucun coup", coups)
	}
}

// TestStockfishMeilleurCoup vérifie qu'à chaque niveau, Stockfish propose un coup légal.
func TestStockfishMeilleurCoup(t *testing.T) {
	sf := demarrerPourTest(t)
	for niveau := byte(0); niveau <= 3; niveau++ {
		coup, err := sf.MeilleurCoup(FENDepart, niveau)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := sf.JouerCoup(FENDepart, coup, nil); err != nil {
			t.Errorf("niveau %d : coup de Stockfish %q refusé : %v", niveau, coup, err)
		}
	}
}
