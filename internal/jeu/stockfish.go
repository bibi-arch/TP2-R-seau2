// stockfish.go — Pilote de Stockfish (protocole UCI).
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

// Package jeu applique les règles des échecs avec Stockfish et détecte les fins de partie.
// Ni le client ni l'interface ne connaissent les règles.
//
// Énoncé : « Règles du jeu avec Stockfish ».
package jeu

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Stockfish est un processus enfant, un seul par pod, piloté avec le protocole UCI :
// on écrit une commande par ligne sur son entrée standard, et on lit ses réponses ligne
// par ligne sur sa sortie standard.
//
//	uci                                  → ses options, puis uciok (une fois, au démarrage)
//	isready                              → readyok
//	position fen <FEN> moves <coup>      → aucune réponse
//	go perft 1                           → « e2e4: 1 » par coup légal, puis « Nodes searched: N »
//	go movetime 500                      → bestmove <coup> [ponder <coup>]
//	d                                    → échiquier, « Fen: ... », « Key: ... », « Checkers: ... »
//	setoption name Skill Level value N
//
// Un seul processus sert toutes les parties du pod : le mutex garantit qu'une seule suite
// commande-réponse se déroule à la fois (cours 6 : mutex).
type Stockfish struct {
	mu       sync.Mutex
	cmd      *exec.Cmd
	entree   io.WriteCloser
	lignes   chan string // alimenté par une goroutine qui lit la sortie standard
	arrete   atomic.Bool
	movetime time.Duration
	delai    time.Duration // attente maximale d'une réponse
}

// ErrCoupInvalide : le coup ne fait pas partie des coups légaux de la position.
var ErrCoupInvalide = errors.New("coup invalide")

// niveauSkill : niveau du protocole (champ 7) → option Skill Level de Stockfish,
// les mêmes valeurs sur tous les serveurs.
var niveauSkill = map[byte]int{0: 0, 1: 5, 2: 10, 3: 20}

var lignePerft = regexp.MustCompile(`^([a-h][1-8][a-h][1-8][qrbn]?): \d+$`)

// Demarrer lance Stockfish et attend « uciok ».
func Demarrer(chemin string, movetime time.Duration) (*Stockfish, error) {
	cmd := exec.Command(chemin)
	entree, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	sortie, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("lancement de Stockfish (%s) : %w", chemin, err)
	}
	s := &Stockfish{
		cmd:      cmd,
		entree:   entree,
		lignes:   make(chan string, 512),
		movetime: movetime,
		delai:    10 * time.Second,
	}

	// Une goroutine lit la sortie ligne par ligne (bufio.Scanner) et la pousse dans un channel :
	// la lecture peut ainsi se faire avec un délai maximal (select), ce qu'un Scanner seul ne permet pas.
	go func() {
		sc := bufio.NewScanner(sortie)
		for sc.Scan() {
			s.lignes <- sc.Text()
		}
		s.arrete.Store(true)
		close(s.lignes)
		_ = cmd.Wait()
	}()

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.envoyer("uci"); err != nil {
		return nil, err
	}
	if _, err := s.lireJusqua("uciok"); err != nil {
		_ = cmd.Process.Kill()
		return nil, err
	}
	return s, nil
}

// Vivant indique si le processus tourne encore (utilisé par /healthz).
func (s *Stockfish) Vivant() bool { return !s.arrete.Load() }

// Fermer arrête Stockfish proprement, ou de force après 2 secondes.
func (s *Stockfish) Fermer() {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.envoyer("quit")
	attente := time.NewTimer(2 * time.Second)
	defer attente.Stop()
	for {
		select {
		case _, ok := <-s.lignes:
			if !ok {
				return
			}
		case <-attente.C:
			_ = s.cmd.Process.Kill()
			return
		}
	}
}

// envoyer écrit des commandes, une par ligne. Le mutex doit être tenu.
func (s *Stockfish) envoyer(commandes ...string) error {
	for _, c := range commandes {
		if _, err := io.WriteString(s.entree, c+"\n"); err != nil {
			return fmt.Errorf("écriture vers Stockfish : %w", err)
		}
	}
	return nil
}

// vider jette les lignes restées d'une commande précédente (par exemple après un délai dépassé).
func (s *Stockfish) vider() {
	for {
		select {
		case _, ok := <-s.lignes:
			if !ok {
				return
			}
		default:
			return
		}
	}
}

// lireJusqua lit les lignes jusqu'à celle qui commence par prefixe, et les retourne toutes.
// Les lignes inattendues (info string ..., lignes vides) sont simplement gardées : chaque
// appelant ne regarde que celles qui l'intéressent.
func (s *Stockfish) lireJusqua(prefixe string) ([]string, error) {
	delai := time.NewTimer(s.delai)
	defer delai.Stop()
	var lues []string
	for {
		select {
		case l, ok := <-s.lignes:
			if !ok {
				return lues, errors.New("Stockfish s'est arrêté")
			}
			lues = append(lues, l)
			if strings.HasPrefix(l, prefixe) {
				return lues, nil
			}
		case <-delai.C:
			return lues, errors.New("Stockfish ne répond pas")
		}
	}
}

// CoupsLegaux donne tous les coups légaux de la position (commande non standard go perft 1).
func (s *Stockfish) CoupsLegaux(fen string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.vider()
	if err := s.envoyer("position fen "+fen, "go perft 1"); err != nil {
		return nil, err
	}
	lignes, err := s.lireJusqua("Nodes searched:")
	if err != nil {
		return nil, err
	}
	coups := []string{}
	for _, l := range lignes {
		if m := lignePerft.FindStringSubmatch(l); m != nil {
			coups = append(coups, m[1])
		}
	}
	return coups, nil
}

// CoupsPossibles donne les coups légaux de la pièce sur la case (action 1) : ceux dont
// les deux premiers caractères sont la case de départ.
func (s *Stockfish) CoupsPossibles(fen, depart string) ([]string, error) {
	tous, err := s.CoupsLegaux(fen)
	if err != nil {
		return nil, err
	}
	coups := []string{}
	for _, c := range tous {
		if strings.HasPrefix(c, depart) {
			coups = append(coups, c)
		}
	}
	return coups, nil
}

// Jouer applique un coup (supposé légal) : la nouvelle FEN, et si le roi au trait est en échec.
func (s *Stockfish) Jouer(fen, coup string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.vider()
	if err := s.envoyer("position fen "+fen+" moves "+coup, "d"); err != nil {
		return "", false, err
	}
	lignes, err := s.lireJusqua("Checkers:") // la dernière ligne de la sortie de d
	if err != nil {
		return "", false, err
	}
	nouvelle := ""
	for _, l := range lignes {
		if strings.HasPrefix(l, "Fen: ") {
			nouvelle = strings.TrimSpace(strings.TrimPrefix(l, "Fen: "))
		}
	}
	if nouvelle == "" {
		return "", false, errors.New("Stockfish n'a pas donné de FEN")
	}
	// « Checkers: » est suivi des cases des pièces qui donnent échec (vide sans échec,
	// mais avec une espace finale : d'où TrimSpace).
	pieces := strings.TrimSpace(strings.TrimPrefix(lignes[len(lignes)-1], "Checkers:"))
	return nouvelle, pieces != "", nil
}

// MeilleurCoup donne le coup de Stockfish (partie en solitaire). Le niveau est réglé avant
// chaque go, puisque deux parties en solitaire n'ont pas forcément le même niveau.
func (s *Stockfish) MeilleurCoup(fen string, niveau byte) (string, error) {
	skill, ok := niveauSkill[niveau]
	if !ok {
		skill = niveauSkill[2] // moyen
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.vider()
	if err := s.envoyer(fmt.Sprintf("setoption name Skill Level value %d", skill), "isready"); err != nil {
		return "", err
	}
	if _, err := s.lireJusqua("readyok"); err != nil {
		return "", err
	}
	if err := s.envoyer("position fen "+fen, fmt.Sprintf("go movetime %d", s.movetime.Milliseconds())); err != nil {
		return "", err
	}
	lignes, err := s.lireJusqua("bestmove")
	if err != nil {
		return "", err
	}
	// « bestmove e2e4 ponder e7e5 » : le coup attendu de l'adversaire (ponder) est ignoré.
	champs := strings.Fields(lignes[len(lignes)-1])
	if len(champs) < 2 || champs[1] == "(none)" {
		return "", errors.New("Stockfish n'a aucun coup à jouer")
	}
	return champs[1], nil
}

// Resultat est la position après un coup, et l'état de la partie qui en découle.
type Resultat struct {
	FEN  string
	Etat byte   // champ 19
	Cle  string // clé de répétition de la nouvelle position, à ajouter à l'historique
}

// JouerCoup valide le coup (il doit faire partie des coups légaux), le joue, puis calcule
// l'état de la partie. historique : les clés des positions déjà vues dans la partie.
func (s *Stockfish) JouerCoup(fen, coup string, historique []string) (Resultat, error) {
	if !CoupBienForme(coup) {
		return Resultat{}, ErrCoupInvalide
	}
	legaux, err := s.CoupsLegaux(fen)
	if err != nil {
		return Resultat{}, err
	}
	trouve := false
	for _, c := range legaux {
		if c == coup {
			trouve = true
			break
		}
	}
	if !trouve {
		return Resultat{}, ErrCoupInvalide
	}
	nouvelle, enEchec, err := s.Jouer(fen, coup)
	if err != nil {
		return Resultat{}, err
	}
	suivants, err := s.CoupsLegaux(nouvelle)
	if err != nil {
		return Resultat{}, err
	}
	cle := CleRepetition(nouvelle)
	tout := append(append([]string{}, historique...), cle) // copie : ne pas modifier l'historique reçu
	etat, err := EtatApres(nouvelle, enEchec, len(suivants), tout)
	if err != nil {
		return Resultat{}, err
	}
	return Resultat{FEN: nouvelle, Etat: etat, Cle: cle}, nil
}
