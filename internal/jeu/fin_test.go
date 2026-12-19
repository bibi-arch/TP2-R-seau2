// fin_test.go — Tests de la lecture FEN et des fins de partie.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package jeu

import (
	"testing"

	"echecs/internal/protocole"
)

// TestEtatApres couvre chaque fin de partie. EtatApres est une fonction pure : pas besoin de Stockfish.
func TestEtatApres(t *testing.T) {
	const enCours = "rnbqkbnr/pppppppp/8/8/4P3/8/PPPP1PPP/RNBQKBNR b KQkq - 0 1"
	cas := []struct {
		nom        string
		fen        string
		enEchec    bool
		nbCoups    int
		historique []string
		attendu    byte
	}{
		{"mat", "rnb1kbnr/pppp1ppp/8/4p3/6Pq/5P2/PPPPP2P/RNBQKBNR w KQkq - 1 3", true, 0, nil, protocole.EtatMat},
		{"pat", "7k/5Q2/6K1/8/8/8/8/8 b - - 0 1", false, 0, nil, protocole.EtatPat},
		{"50 coups", "8/8/8/4k3/8/8/4P3/4K3 w - - 100 80", false, 5, nil, protocole.EtatNulle},
		{"répétition (3ᵉ fois)", enCours, false, 20,
			[]string{CleRepetition(enCours), "autre", CleRepetition(enCours), CleRepetition(enCours)}, protocole.EtatNulle},
		{"répétition (2ᵉ fois seulement)", enCours, false, 20,
			[]string{CleRepetition(enCours), CleRepetition(enCours)}, protocole.EtatEnCours},
		{"matériel insuffisant", "8/8/8/4k3/8/8/8/2B1K3 b - - 0 1", false, 5, nil, protocole.EtatNulle},
		{"échec", "rnbqkbnr/ppp2ppp/3p4/1B2p3/4P3/8/PPPP1PPP/RNBQK1NR b KQkq - 1 3", true, 6, nil, protocole.EtatEchec},
		{"en cours", enCours, false, 20, nil, protocole.EtatEnCours},
	}
	for _, c := range cas {
		etat, err := EtatApres(c.fen, c.enEchec, c.nbCoups, c.historique)
		if err != nil {
			t.Fatalf("%s : %v", c.nom, err)
		}
		if etat != c.attendu {
			t.Errorf("%s : état %d, attendu %d", c.nom, etat, c.attendu)
		}
	}
}

// TestLireFEN lit la position de départ, refuse des FEN mal formées et vérifie la clé de répétition.
func TestLireFEN(t *testing.T) {
	pos, err := LireFEN(FENDepart)
	if err != nil {
		t.Fatal(err)
	}
	if len(pos.Pieces) != 32 || pos.Trait != 'w' || pos.DemiCoups != 0 {
		t.Errorf("position de départ mal lue : %d pièces, trait %c, %d demi-coups", len(pos.Pieces), pos.Trait, pos.DemiCoups)
	}
	for _, mauvaise := range []string{"", "8/8/8 w - - 0 1", "rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR x KQkq - 0 1", "9/8/8/8/8/8/8/8 w - - 0 1"} {
		if _, err := LireFEN(mauvaise); err == nil {
			t.Errorf("FEN invalide acceptée : %q", mauvaise)
		}
	}
	if CleRepetition(FENDepart) != "rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq -" {
		t.Errorf("clé de répétition : %q", CleRepetition(FENDepart))
	}
}

// TestFormats vérifie le format des coups et des cases avant leur envoi à Stockfish.
func TestFormats(t *testing.T) {
	for _, bon := range []string{"e2e4", "e7e8q", "a1h8"} {
		if !CoupBienForme(bon) {
			t.Errorf("%q devrait être accepté", bon)
		}
	}
	for _, mauvais := range []string{"", "e2e9", "e7e8k", "e2e4\nquit", "E2E4"} {
		if CoupBienForme(mauvais) {
			t.Errorf("%q devrait être refusé", mauvais)
		}
	}
	if !CaseBienFormee("e2") || CaseBienFormee("i9") {
		t.Error("format de case")
	}
}
