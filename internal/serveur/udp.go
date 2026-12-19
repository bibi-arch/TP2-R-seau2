// udp.go — Boucle UDP du serveur et poignée de main.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

// Package serveur est la partie UDP du serveur : sessions chiffrées, parties et relais entre pods.
//
// Énoncé : « Protocole : UDP », « Déroulement d'une partie », « Plusieurs pods ».
package serveur

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"errors"
	"fmt"
	"log"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"echecs/internal/jeton"
	"echecs/internal/jeu"
	"echecs/internal/protocole"
	"echecs/internal/stockage"
)

// Config regroupe ce que la partie UDP lit dans la configuration du serveur.
type Config struct {
	Hote            string        // "" : toutes les interfaces; 127.0.0.1 en développement
	PortUDP         int           // 8081
	PortRelais      int           // 9000
	DureeSession    time.Duration // 30 s sans message : session fermée
	DureePartie     time.Duration // 10 min sans coup : partie suspendue
	DureeInvitation time.Duration // 2 min sans réponse : invitation expirée
	RelaisDNS       string        // serveur-interne (Service headless); localhost en développement
	SecretRelais    []byte        // RELAIS_SECRET
	Pod             string        // nom du pod (os.Hostname), pour le journal et la table connectes
}

// Serveur est la partie UDP d'un pod.
type Serveur struct {
	cfg          Config
	bd           *stockage.BD
	sf           *jeu.Stockfish
	jetons       *jeton.Gestionnaire
	cleSignature *ecdsa.PrivateKey // clé privée PERMANENTE (Secret), la même dans tous les pods

	conn       *net.UDPConn // port 8081 : les clients
	connRelais *net.UDPConn // port 9000 : les autres pods

	mu         sync.RWMutex                // protège les deux tables (jamais tenu en attendant un Session.mu)
	parAdresse map[string]*Session         // « ip:port » → session
	parJoueur  map[protocole.UUID]*Session // joueur identifié → sa session sur CE pod

	pret atomic.Bool // l'UDP écoute (/readyz)

	// traiter traite un message validé; remplaçable dans les tests.
	traiter func(ctx context.Context, s *Session, m protocole.Message) (byte, []protocole.Champ, error)
}

// maxSessions borne le nombre de sessions : au-delà, les nouveaux HelloRequest sont ignorés,
// pour qu'un flot de poignées de main n'épuise pas la mémoire.
const maxSessions = 10000

// Nouveau prépare la partie UDP.
func Nouveau(cfg Config, bd *stockage.BD, sf *jeu.Stockfish, jetons *jeton.Gestionnaire, cle *ecdsa.PrivateKey) *Serveur {
	s := &Serveur{
		cfg:          cfg,
		bd:           bd,
		sf:           sf,
		jetons:       jetons,
		cleSignature: cle,
		parAdresse:   map[string]*Session{},
		parJoueur:    map[protocole.UUID]*Session{},
	}
	s.traiter = s.traiterMessage
	return s
}

// Ecouter ouvre les deux sockets UDP.
func (s *Serveur) Ecouter() error {
	var err error
	if s.conn, err = ecouterUDP(s.cfg.Hote, s.cfg.PortUDP); err != nil {
		return err
	}
	if s.connRelais, err = ecouterUDP(s.cfg.Hote, s.cfg.PortRelais); err != nil {
		s.conn.Close()
		return err
	}
	return nil
}

// ecouterUDP ouvre un socket UDP sur l'hôte et le port donnés.
func ecouterUDP(hote string, port int) (*net.UDPConn, error) {
	adresse, err := net.ResolveUDPAddr("udp", net.JoinHostPort(hote, strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}
	return net.ListenUDP("udp", adresse)
}

// Servir lance le relais et les vérifications périodiques, puis lit les datagrammes des clients
// jusqu'à Arreter.
func (s *Serveur) Servir(ctx context.Context) {
	s.pret.Store(true)
	go s.boucleRelais()
	go s.verifications(ctx)
	s.boucleUDP()
}

// Pret indique si l'UDP écoute (sonde /readyz).
func (s *Serveur) Pret() bool { return s.pret.Load() }

// Arreter ferme les sockets (arrêt propre, cours 16).
func (s *Serveur) Arreter() {
	s.pret.Store(false)
	if s.conn != nil {
		s.conn.Close()
	}
	if s.connRelais != nil {
		s.connRelais.Close()
	}
}

// rejet journalise un message rejeté en silence, avec sa raison. Le client ne reçoit rien.
func (s *Serveur) rejet(adresse *net.UDPAddr, raison string) {
	log.Printf("rejet %v : %s", adresse, raison)
}

// boucleUDP lit les datagrammes et confie chacun à sa propre goroutine.
func (s *Serveur) boucleUDP() {
	tampon := make([]byte, 2048) // plus que 1400 : un message trop long est lu, puis rejeté
	for {
		n, adresse, err := s.conn.ReadFromUDP(tampon)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			continue // par exemple une erreur ICMP rapportée par Windows : on continue
		}
		d := append([]byte(nil), tampon[:n]...) // copie : le tampon sert au datagramme suivant
		go s.traiterDatagramme(d, adresse)
	}
}

// traiterDatagramme traite un datagramme : une poignée de main, ou un message d'une session
// connue (décodage, numéro de séquence, traitement, réponse).
func (s *Serveur) traiterDatagramme(d []byte, adresse *net.UDPAddr) {
	if len(d) > 0 && d[0] == protocole.HelloRequest {
		s.traiterHello(d, adresse)
		return
	}
	s.mu.RLock()
	sess := s.parAdresse[adresse.String()]
	s.mu.RUnlock()
	if sess == nil {
		s.rejet(adresse, "datagramme hors de toute session")
		return
	}

	sess.mu.Lock()
	defer sess.mu.Unlock()
	if sess.fermee.Load() {
		return
	}
	m, err := protocole.Decoder(d, protocole.ClientVersServeur, sess.cles)
	if err != nil {
		s.rejet(adresse, err.Error())
		return
	}
	seq, _ := m.Int(protocole.ChampNumeroSequence) // présence vérifiée par Decoder

	switch sess.classer(seq) {
	case sequenceRejetee:
		s.rejet(adresse, fmt.Sprintf("numéro de séquence %d, dernier reçu %d", seq, sess.seqRecu))
		return
	case sequenceRenvoi:
		// Le client n'a pas reçu notre réponse : on la renvoie SANS retraiter la requête
		// (un coup n'est jamais joué deux fois), sous un nouveau numéro et un nouveau nonce.
		sess.toucher()
		log.Printf("renvoi de la réponse à la requête %d de %v", seq, adresse)
		s.envoyer(sess, sess.memo.typ, sess.memo.champs)
		return
	}

	sess.toucher()
	if !sess.identifie && m.Type != protocole.LoginRequest {
		s.rejet(adresse, "session pas encore identifiée (LoginRequest attendu)")
		return
	}
	ctx, annuler := context.WithTimeout(context.Background(), 10*time.Second)
	defer annuler()
	typ, champs, err := s.traiter(ctx, sess, m)
	if err != nil {
		// Message mal formé ou erreur interne : aucune réponse. Le numéro n'est pas retenu,
		// pour qu'un renvoi du client soit traité de nouveau.
		s.rejet(adresse, err.Error())
		return
	}
	sess.seqRecu = seq
	sess.memo = &reponse{seqRequete: seq, typ: typ, champs: champs}
	s.envoyer(sess, typ, champs)
}

// envoyer chiffre et envoie un message à la session (réponse ou événement). Le mutex de la
// session doit être tenu : le numéro de séquence augmente de 1 à chaque nouveau message.
func (s *Serveur) envoyer(sess *Session, typ byte, champs []protocole.Champ) {
	sess.seqEnvoye++
	tous := make([]protocole.Champ, 0, len(champs)+1)
	tous = append(tous, protocole.Champ{Etiquette: protocole.ChampNumeroSequence, Valeur: protocole.Int(sess.seqEnvoye)})
	tous = append(tous, champs...)
	d, err := protocole.EncoderChiffre(typ, tous, sess.cles)
	if err != nil {
		log.Printf("encodage du message %d : %v", typ, err)
		return
	}
	if _, err := s.conn.WriteToUDP(d, sess.adresse); err != nil {
		log.Printf("envoi à %v : %v", sess.adresse, err)
	}
}

// traiterHello répond à un HelloRequest : nouvelle session et HelloResponse signé (en clair, SHA-256).
func (s *Serveur) traiterHello(d []byte, adresse *net.UDPAddr) {
	m, err := protocole.Decoder(d, protocole.ClientVersServeur, nil)
	if err != nil {
		s.rejet(adresse, err.Error())
		return
	}
	cleClient, err := m.Octets(protocole.ChampClePublique, 32)
	if err != nil {
		s.rejet(adresse, err.Error())
		return
	}

	// Le même HelloRequest renvoyé (notre réponse s'est perdue) : la même réponse, pour que
	// le client et le serveur gardent les mêmes clés.
	s.mu.RLock()
	existante := s.parAdresse[adresse.String()]
	s.mu.RUnlock()
	if existante != nil && bytes.Equal(existante.helloClient, cleClient) {
		_, _ = s.conn.WriteToUDP(existante.reponseHello, adresse)
		return
	}

	// Paire X25519 éphémère du serveur, pour cette session seulement : elle n'est pas gardée
	// (confidentialité persistante : une fois la session finie, ses clés ne peuvent plus être recalculées).
	ephemere, err := protocole.NouvelleCleEphemere()
	if err != nil {
		log.Printf("génération de la clé éphémère : %v", err)
		return
	}
	cleServeur := ephemere.PublicKey().Bytes()
	cles, err := protocole.ClesDeSession(ephemere, cleClient)
	if err != nil {
		s.rejet(adresse, "clé publique du client invalide")
		return
	}
	signature, err := protocole.Signer(s.cleSignature, cleClient, cleServeur)
	if err != nil {
		log.Printf("signature : %v", err)
		return
	}
	reponseHello, err := protocole.EncoderClair(protocole.HelloResponse, []protocole.Champ{
		{Etiquette: protocole.ChampCodeResultat, Valeur: protocole.Octet(protocole.CodeSucces)},
		{Etiquette: protocole.ChampClePublique, Valeur: cleServeur},
		{Etiquette: protocole.ChampSignature, Valeur: signature},
	})
	if err != nil {
		log.Printf("HelloResponse : %v", err)
		return
	}

	sess := nouvelleSession(adresse, cles, cleClient, reponseHello)
	s.mu.Lock()
	if len(s.parAdresse) >= maxSessions && existante == nil {
		s.mu.Unlock()
		s.rejet(adresse, "trop de sessions")
		return
	}
	if existante != nil {
		s.retirerLocalement(existante) // une nouvelle poignée de main remplace l'ancienne session
	}
	s.parAdresse[adresse.String()] = sess
	s.mu.Unlock()

	if _, err := s.conn.WriteToUDP(reponseHello, adresse); err != nil {
		log.Printf("envoi du HelloResponse à %v : %v", adresse, err)
	}
}

// retirerLocalement enlève une session des tables de ce pod et la marque fermée.
// s.mu doit être tenu (en écriture).
func (s *Serveur) retirerLocalement(sess *Session) {
	if s.parAdresse[sess.adresse.String()] == sess {
		delete(s.parAdresse, sess.adresse.String())
	}
	if !sess.inscritSous.EstNul() && s.parJoueur[sess.inscritSous] == sess {
		delete(s.parJoueur, sess.inscritSous)
	}
	sess.fermee.Store(true)
}

// traiterMessage aiguille un message validé vers son traitement. Il retourne la réponse
// (type et champs, sans le numéro de séquence), ou une erreur : rejet silencieux.
func (s *Serveur) traiterMessage(ctx context.Context, sess *Session, m protocole.Message) (byte, []protocole.Champ, error) {
	switch m.Type {
	case protocole.LoginRequest:
		return s.traiterLogin(ctx, sess, m)
	case protocole.Ping:
		return s.traiterPing(ctx, sess)
	case protocole.StatutRequest:
		return s.traiterStatut(ctx, sess, m)
	case protocole.GameRequest:
		return s.traiterGame(ctx, sess, m)
	case protocole.ActionRequest:
		return s.traiterAction(ctx, sess, m)
	}
	return 0, nil, fmt.Errorf("type %d inattendu", m.Type)
}
