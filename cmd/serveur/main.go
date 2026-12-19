// main.go — Point d'entrée du serveur : API, UDP, relais et arrêt propre.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

// Commande serveur : le serveur du jeu d'échecs, déployé en plusieurs pods.
//
// Un même processus sert :
//   - l'UDP du jeu, port 8081 (internal/serveur);
//   - le relais entre pods, port UDP 9000 (internal/serveur);
//   - l'API, en HTTP 8080 dans le cluster ou en HTTPS en développement (internal/api).
//
// Énoncé : « Serveur », « API HTTP du serveur », « Plusieurs pods ».
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"echecs/internal/api"
	"echecs/internal/jeton"
	"echecs/internal/jeu"
	"echecs/internal/protocole"
	"echecs/internal/serveur"
	"echecs/internal/stockage"
)

// main ouvre la base, démarre Stockfish, lance l'UDP, le relais et l'API, puis attend le
// signal d'arrêt pour s'arrêter proprement.
func main() {
	cfg, err := lireConfig()
	if err != nil {
		log.Fatalf("configuration invalide, le serveur refuse de démarrer :\n%v", err)
	}
	pod, _ := os.Hostname()

	// Arrêt propre sur SIGTERM (Kubernetes) ou Ctrl+C (cours 16).
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()

	cle, err := protocole.LireClePriveePEM(cfg.ClePrivee)
	if err != nil {
		log.Fatalf("CLE_PRIVEE : %v", err)
	}

	bd, err := stockage.Ouvrir(ctx, stockage.DSN(cfg.BDUtilisateur, cfg.BDMotDePasse, cfg.BDHote, cfg.BDPort, cfg.BDNom))
	if err != nil {
		log.Fatal(err)
	}
	defer bd.Fermer()

	sf, err := jeu.Demarrer(cfg.Stockfish, cfg.StockfishMovetime)
	if err != nil {
		log.Fatal(err)
	}
	defer sf.Fermer()

	jetons, err := jeton.Nouveau(cfg.JWTSecret, cfg.JWTRefreshSecret, bd.EstRevoque)
	if err != nil {
		log.Fatal(err)
	}

	udp := serveur.Nouveau(serveur.Config{
		Hote:            cfg.Hote,
		PortUDP:         cfg.PortUDP,
		PortRelais:      cfg.PortRelais,
		DureeSession:    cfg.DureeSession,
		DureePartie:     cfg.DureePartie,
		DureeInvitation: cfg.DureeInvitation,
		RelaisDNS:       cfg.RelaisDNS,
		SecretRelais:    cfg.RelaisSecret,
		Pod:             pod,
	}, bd, sf, jetons, cle)
	if err := udp.Ecouter(); err != nil {
		log.Fatalf("écoute UDP : %v", err)
	}
	go udp.Servir(ctx)

	a, err := api.Nouvelle(api.Config{
		Hote:           cfg.Hote,
		Port:           cfg.PortAPI,
		TLS:            cfg.APITLS,
		Certificat:     cfg.APICertificat,
		Cle:            cfg.APICle,
		ConfianceXFF:   cfg.ConfianceXFF,
		Origines:       cfg.Origines,
		FenetreSession: cfg.DureeSession,
	}, bd, jetons, udp.Pret, sf.Vivant)
	if err != nil {
		log.Fatal(err)
	}
	go a.LancerMenage(ctx)
	srv := a.Serveur()
	go func() {
		if err := a.Ecouter(srv); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("API : %v", err)
		}
	}()

	mode := "HTTP"
	if cfg.APITLS {
		mode = "HTTPS"
	}
	log.Printf("pod %s prêt : UDP %d, relais %d, API %s %d", pod, cfg.PortUDP, cfg.PortRelais, mode, cfg.PortAPI)

	<-ctx.Done()
	log.Printf("arrêt demandé : fin des requêtes en cours")
	udp.Arreter() // /readyz répond 503 : le pod sort des Services
	arret, annuler := context.WithTimeout(context.Background(), 10*time.Second)
	defer annuler()
	_ = srv.Shutdown(arret) // attend les requêtes HTTP en cours (10 s au maximum)
}
