// main.go — Point d'entrée du client Go.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

// Commande client : le pont entre l'interface Avalonia et le serveur.
//
// Usage : client <chemin du fichier de configuration>
//
// Énoncé : « Client Go », « Configuration du client ».
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"echecs/internal/client"
)

// main lit la configuration, écrit le jeton local, puis ouvre la WebSocket pour l'interface.
// Le jeton local est effacé à l'arrêt.
func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage : client <fichier de configuration>")
		os.Exit(2)
	}
	cfg, err := client.Charger(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}

	// Jeton local : 32 octets aléatoires (crypto/rand), en hexadécimal, dans un fichier lisible
	// par l'utilisateur seulement. L'interface le lit et l'envoie en premier message.
	brut := make([]byte, 32)
	if _, err := rand.Read(brut); err != nil {
		log.Fatal(err)
	}
	jeton := hex.EncodeToString(brut)
	if err := os.WriteFile(cfg.FichierJeton, []byte(jeton), 0o600); err != nil {
		log.Fatalf("écriture du jeton local : %v", err)
	}
	defer os.Remove(cfg.FichierJeton)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()

	pont := client.NouveauPont(cfg, client.NouveauClientAPI(cfg))
	ws := client.NouveauServeurWS(pont, jeton, cfg.Origines)
	pont.BrancherUI(ws.Envoyer)
	pont.Demarrer(ctx)

	srv, err := ws.Ecouter(cfg.PortWS)
	if err != nil {
		log.Fatalf("WebSocket locale : %v", err)
	}
	log.Printf("client prêt : ws://127.0.0.1:%d/ws (jeton dans %s), serveur %s", cfg.PortWS, cfg.FichierJeton, cfg.AdresseUDP())

	<-ctx.Done()
	pont.Arreter()
	arret, annuler := context.WithTimeout(context.Background(), 2*time.Second)
	defer annuler()
	_ = srv.Shutdown(arret)
}
