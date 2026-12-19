// fen.go — Lecture des positions FEN.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package jeu

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// Format FEN : six champs séparés par des espaces.
//
//	pièces  trait  roques  prise-en-passant  demi-coups  numéro-du-coup
//	rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq - 0 1
//
// Pièces : rangées de la 8ᵉ à la 1ʳᵉ séparées par /, colonnes de a à h; K roi, Q dame,
// R tour, B fou, N cavalier, P pion (majuscule : blancs, minuscule : noirs); un chiffre
// pour une suite de cases vides.

// FENDepart est la position de départ.
const FENDepart = "rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq - 0 1"

// Piece est une pièce sur l'échiquier. Colonne : a = 1 ... h = 8. Rangée : 1 à 8.
type Piece struct {
	Lettre  byte // K Q R B N P (blancs) ou k q r b n p (noirs)
	Colonne int
	Rangee  int
}

// Blanche indique si la pièce est blanche (lettre majuscule).
func (p Piece) Blanche() bool { return p.Lettre >= 'A' && p.Lettre <= 'Z' }

// Case donne la case en notation algébrique (« e2 »).
func (p Piece) Case() string {
	return string([]byte{byte('a' + p.Colonne - 1), byte('0' + p.Rangee)})
}

// Position est ce que le serveur lit dans une FEN.
type Position struct {
	Pieces    []Piece
	Trait     byte // 'w' (blancs) ou 'b' (noirs)
	DemiCoups int  // compteur de la règle des 50 coups (5ᵉ champ)
}

// LireFEN découpe une FEN.
func LireFEN(fen string) (Position, error) {
	champs := strings.Fields(fen)
	if len(champs) != 6 {
		return Position{}, errors.New("FEN : six champs attendus")
	}
	rangees := strings.Split(champs[0], "/")
	if len(rangees) != 8 {
		return Position{}, errors.New("FEN : huit rangées attendues")
	}
	var pos Position
	for i, r := range rangees {
		rangee := 8 - i // la première rangée écrite est la 8ᵉ
		colonne := 1
		for j := 0; j < len(r); j++ {
			c := r[j]
			switch {
			case c >= '1' && c <= '8':
				colonne += int(c - '0') // une suite de cases vides
			case strings.IndexByte("KQRBNPkqrbnp", c) >= 0:
				pos.Pieces = append(pos.Pieces, Piece{Lettre: c, Colonne: colonne, Rangee: rangee})
				colonne++
			default:
				return Position{}, errors.New("FEN : caractère inattendu dans les pièces")
			}
		}
		if colonne != 9 {
			return Position{}, errors.New("FEN : une rangée n'a pas huit cases")
		}
	}
	if champs[1] != "w" && champs[1] != "b" {
		return Position{}, errors.New("FEN : trait invalide")
	}
	pos.Trait = champs[1][0]
	demi, err := strconv.Atoi(champs[4])
	if err != nil || demi < 0 {
		return Position{}, errors.New("FEN : compteur de demi-coups invalide")
	}
	pos.DemiCoups = demi
	return pos, nil
}

// CleRepetition donne ce qu'on compare pour la nulle par répétition : les 4 premiers champs
// de la FEN (pièces, trait, roques, prise en passant).
func CleRepetition(fen string) string {
	champs := strings.Fields(fen)
	if len(champs) < 4 {
		return fen
	}
	return strings.Join(champs[:4], " ")
}

var (
	formatCoup = regexp.MustCompile(`^[a-h][1-8][a-h][1-8][qrbn]?$`)
	formatCase = regexp.MustCompile(`^[a-h][1-8]$`)
)

// CoupBienForme vérifie la notation UCI (« e2e4 », « e7e8q ») AVANT de l'envoyer à Stockfish :
// sinon, un texte arbitraire reçu du réseau serait écrit dans l'entrée de Stockfish.
func CoupBienForme(coup string) bool { return formatCoup.MatchString(coup) }

// CaseBienFormee vérifie une case en notation algébrique (« e2 »).
func CaseBienFormee(c string) bool { return formatCase.MatchString(c) }
