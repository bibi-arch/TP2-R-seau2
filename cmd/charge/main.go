// main.go — Générateur de charge : simule des joueurs pour faire réagir le HPA.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

// Commande charge : génère de la charge sur le serveur pour faire réagir le HPA.
//
// Chaque session virtuelle s'inscrit, se connecte, fait sa poignée de main UDP avec son
// propre socket (le Service la répartit donc entre les pods), puis enchaîne les parties en
// solitaire : chaque coup fait réfléchir Stockfish, ce qui fait monter le CPU des pods.
// Toutes les 30 secondes, une session refait une poignée de main avec un nouveau socket :
// les pods ajoutés par le HPA reçoivent ainsi leur part de la charge.
//
// Usage : charge -config config/client-a.json -sessions 12 -duree 3m
//
// Énoncé : « Manifestes » (HorizontalPodAutoscaler).
package main

import (
	"crypto/rand"
	"encoding/hex"
	"flag"
	"fmt"
	"log"
	"math/big"
	"sync"
	"sync/atomic"
	"time"

	"echecs/internal/client"
	"echecs/internal/jeu"
	"echecs/internal/protocole"
)

// coupsJoues compte les coups joués par toutes les sessions, pour le bilan.
var coupsJoues atomic.Int64

// main lance les sessions virtuelles, une toutes les 200 ms, et attend la fin de la charge.
func main() {
	chemin := flag.String("config", "config/client-a.json", "configuration d'un client (adresse, clé publique, certificat)")
	sessions := flag.Int("sessions", 12, "nombre de sessions simultanées")
	duree := flag.Duration("duree", 3*time.Minute, "durée de la charge")
	flag.Parse()

	cfg, err := client.Charger(*chemin)
	if err != nil {
		log.Fatal(err)
	}
	fin := time.Now().Add(*duree)
	log.Printf("%d sessions pendant %v vers %s et %s", *sessions, *duree, cfg.URLAPI(), cfg.AdresseUDP())

	go func() { // un bilan toutes les 10 secondes
		for range time.Tick(10 * time.Second) {
			log.Printf("%d coups joués", coupsJoues.Load())
		}
	}()

	var attente sync.WaitGroup
	for i := 0; i < *sessions; i++ {
		attente.Add(1)
		go func() {
			defer attente.Done()
			joueur(cfg, fin)
		}()
		time.Sleep(200 * time.Millisecond) // ne pas tout démarrer dans la même seconde
	}
	attente.Wait()
	log.Printf("terminé : %d coups joués", coupsJoues.Load())
}

// hasard donne un entier dans [0, n).
func hasard(n int) int {
	v, _ := rand.Int(rand.Reader, big.NewInt(int64(n)))
	return int(v.Int64())
}

// joueur crée un compte, puis ouvre des sessions successives jusqu'à la fin de la charge.
func joueur(cfg *client.Config, fin time.Time) {
	api := client.NouveauClientAPI(cfg)
	brut := make([]byte, 12)
	_, _ = rand.Read(brut)
	motDePasse := hex.EncodeToString(brut)
	_, nom, err := api.Inscription(motDePasse)
	if err != nil {
		log.Printf("inscription : %v", err)
		return
	}
	if err := api.Login(nom, motDePasse); err != nil {
		log.Printf("login : %v", err)
		return
	}
	for time.Now().Before(fin) {
		jeton, err := api.AccessToken()
		if err != nil {
			log.Printf("%s : jeton : %v", nom, err)
			return
		}
		// Statut inactif : ces joueurs ne paraissent pas dans GET /joueurs, mais peuvent jouer en solitaire.
		s, err := client.Connecter(cfg.AdresseUDP(), cfg.ClePublique(), jeton, protocole.StatutInactif)
		if err != nil {
			log.Printf("%s : connexion : %v", nom, err)
			time.Sleep(time.Second)
			continue
		}
		jouerPendant(s, minTemps(fin, time.Now().Add(30*time.Second)))
		s.Fermer() // nouveau socket au prochain tour : peut-être un autre pod
	}
}

// minTemps donne le plus tôt des deux moments.
func minTemps(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// jouerPendant enchaîne des parties en solitaire jusqu'à la limite. La partie en cours est
// abandonnée à la fin, pour que le compte n'ait plus de partie active à la session suivante.
func jouerPendant(s *client.SessionUDP, limite time.Time) {
	partie, couleur, fen, ok := partieEnCours(s)
	for ok && time.Now().Before(limite) {
		etat, nouvelle, termine, err := jouerUnCoup(s, partie, couleur, fen)
		if err != nil {
			return // session perdue
		}
		fen = nouvelle
		if termine || etat != 0 && etat != protocole.EtatEchec {
			partie, couleur, fen, ok = partieEnCours(s)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if ok {
		_, _ = s.Requete(protocole.ActionRequest, []protocole.Champ{
			{Etiquette: protocole.ChampUUIDPartie, Valeur: partie.Octets()},
			{Etiquette: protocole.ChampAction, Valeur: protocole.Octet(protocole.ActionAbandonner)},
		})
	}
}

// partieEnCours lance une partie en solitaire au niveau débutant.
func partieEnCours(s *client.SessionUDP) (protocole.UUID, byte, string, bool) {
	m, err := s.Requete(protocole.GameRequest, []protocole.Champ{
		{Etiquette: protocole.ChampModePartie, Valeur: protocole.Octet(protocole.ModeSolitaire)},
		{Etiquette: protocole.ChampNiveauStockfish, Valeur: protocole.Octet(protocole.NiveauDebutant)},
	})
	if err != nil {
		return protocole.UUID{}, 0, "", false
	}
	if c, _ := m.Octet(protocole.ChampCodeResultat); c != protocole.CodeSucces {
		return protocole.UUID{}, 0, "", false
	}
	u, _ := m.UUID(protocole.ChampUUIDPartie)
	couleur, _ := m.Octet(protocole.ChampCouleur)
	fen, _ := m.Texte(protocole.ChampPosition)
	return u, couleur, fen, true
}

// jouerUnCoup choisit une de ses pièces au hasard, demande ses coups possibles (action 1),
// puis joue l'un d'eux (action 0).
func jouerUnCoup(s *client.SessionUDP, partie protocole.UUID, couleur byte, fen string) (byte, string, bool, error) {
	pos, err := jeu.LireFEN(fen)
	if err != nil {
		return 0, fen, true, nil
	}
	var miennes []jeu.Piece
	for _, p := range pos.Pieces {
		if p.Blanche() == (couleur == protocole.CouleurBlanc) {
			miennes = append(miennes, p)
		}
	}
	for essais := 0; essais < 16 && len(miennes) > 0; essais++ {
		piece := miennes[hasard(len(miennes))]
		m, err := s.Requete(protocole.ActionRequest, []protocole.Champ{
			{Etiquette: protocole.ChampUUIDPartie, Valeur: partie.Octets()},
			{Etiquette: protocole.ChampAction, Valeur: protocole.Octet(protocole.ActionCoupsPossiblesDeLaPieceSurLaCase26)},
			{Etiquette: protocole.ChampCase, Valeur: protocole.Texte(piece.Case())},
		})
		if err != nil {
			return 0, fen, false, err
		}
		coups := m.Toutes(protocole.ChampCoup)
		if len(coups) == 0 {
			continue
		}
		coup := string(coups[hasard(len(coups))])
		m, err = s.Requete(protocole.ActionRequest, []protocole.Champ{
			{Etiquette: protocole.ChampUUIDPartie, Valeur: partie.Octets()},
			{Etiquette: protocole.ChampAction, Valeur: protocole.Octet(protocole.ActionJouerCoup)},
			{Etiquette: protocole.ChampCoup, Valeur: protocole.Texte(coup)},
		})
		if err != nil {
			return 0, fen, false, err
		}
		if c, _ := m.Octet(protocole.ChampCodeResultat); c != protocole.CodeSucces {
			return 0, fen, true, nil // partie terminée ou suspendue : on en lance une autre
		}
		coupsJoues.Add(1)
		etat, _ := m.Octet(protocole.ChampEtatPartie)
		nouvelle, _ := m.Texte(protocole.ChampPosition)
		return etat, nouvelle, false, nil
	}
	return 0, fen, true, fmt.Errorf("aucun coup trouvé")
}
