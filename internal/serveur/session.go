// session.go — Session d'un client sur le serveur.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package serveur

import (
	"net"
	"sync"
	"sync/atomic"
	"time"

	"echecs/internal/protocole"
)

// Session représente une poignée de main réussie avec un client (une adresse IP et un port).
//
// Elle est accédée par plusieurs goroutines : celle qui traite chaque datagramme, celle du
// relais (qui livre les événements) et celle des vérifications périodiques. Le mutex est tenu
// pendant TOUT le traitement d'une requête : un renvoi qui arrive pendant le traitement attend,
// puis trouve la réponse déjà prête (cours 6 : mutex).
type Session struct {
	mu sync.Mutex

	id      protocole.UUID // identifie la session (ligne « connectes », relais « fermer »)
	adresse *net.UDPAddr   // le serveur répond toujours à l'adresse et au port d'origine
	cles    *protocole.Cles

	// Fixés à la création, jamais modifiés ensuite : lisibles sans verrou.
	helloClient  []byte // clé X25519 du client, pour reconnaître un HelloRequest renvoyé
	reponseHello []byte // le HelloResponse déjà envoyé, renvoyé tel quel dans ce cas

	seqRecu   uint32   // dernier numéro de séquence reçu (et traité)
	seqEnvoye uint32   // dernier numéro envoyé (réponses ET événements : le même compteur)
	memo      *reponse // dernière réponse envoyée, pour un renvoi

	identifie bool // LoginRequest accepté
	joueur    protocole.UUID
	nom       string
	statut    byte

	dernier atomic.Int64 // dernier message reçu (UnixNano) : lu par les vérifications sans le mutex
	fermee  atomic.Bool

	inscritSous protocole.UUID // clé dans Serveur.parJoueur; protégé par Serveur.mu, pas par mu
}

// reponse est la dernière réponse, gardée sans son numéro de séquence ni son chiffrement,
// puisqu'un renvoi porte un nouveau numéro et un nouveau nonce.
type reponse struct {
	seqRequete uint32
	typ        byte
	champs     []protocole.Champ
}

// nouvelleSession crée la session qui suit un HelloRequest accepté.
func nouvelleSession(adresse *net.UDPAddr, cles *protocole.Cles, helloClient, reponseHello []byte) *Session {
	s := &Session{
		id:           protocole.NouvelUUID(),
		adresse:      adresse,
		cles:         cles,
		helloClient:  helloClient,
		reponseHello: reponseHello,
	}
	s.toucher()
	return s
}

// toucher note qu'un message valide vient d'arriver.
func (s *Session) toucher() { s.dernier.Store(time.Now().UnixNano()) }

// dernierMessage donne l'heure du dernier message valide.
func (s *Session) dernierMessage() time.Time { return time.Unix(0, s.dernier.Load()) }

// decisionSequence dit quoi faire d'un numéro de séquence reçu.
type decisionSequence int

const (
	sequenceNouvelle decisionSequence = iota // plus grand que le dernier : nouvelle requête
	sequenceRenvoi                           // le dernier numéro, de nouveau : renvoyer la même réponse
	sequenceRejetee                          // plus petit, ou sans réponse gardée : rejet silencieux
)

// classer applique les règles de l'énoncé (« Numéros de séquence et renvois ») :
// on rejette un numéro qui n'est pas plus grand que le dernier reçu, sauf le dernier numéro
// lui-même, quand le client renvoie sa requête. Le mutex doit être tenu.
func (s *Session) classer(seq uint32) decisionSequence {
	switch {
	case seq > s.seqRecu:
		return sequenceNouvelle
	case seq == s.seqRecu && s.memo != nil && s.memo.seqRequete == seq:
		return sequenceRenvoi
	default:
		return sequenceRejetee
	}
}
