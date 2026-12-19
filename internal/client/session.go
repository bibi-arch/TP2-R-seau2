// session.go — Session UDP chiffrée avec le serveur.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package client

import (
	"crypto/ecdsa"
	"errors"
	"log"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"echecs/internal/protocole"
)

// Erreurs de la session UDP.
var (
	ErrSessionPerdue  = errors.New("serveur injoignable ou session perdue")
	ErrSignature      = errors.New("signature du serveur invalide : ce n'est pas le vrai serveur")
	ErrIdentification = errors.New("identification refusée")
	ErrPoigneeRefusee = errors.New("poignée de main refusée")
)

const (
	delaiReponse = time.Second     // sans réponse après 1 seconde, on renvoie
	essaisMax    = 3               // après 3 essais sans réponse, la session est perdue
	periodePing  = 5 * time.Second // un Ping toutes les 5 secondes
)

// SessionUDP est la session chiffrée avec le serveur. Un seul socket (net.DialUDP) pendant toute
// la session : c'est ce qui garde le client sur le même pod. Elle sert aussi au générateur de charge.
type SessionUDP struct {
	conn *net.UDPConn
	cles *protocole.Cles
	Nom  string // nom d'utilisateur confirmé par le LoginResponse

	muRequete sync.Mutex // une seule requête en attente à la fois (Ping compris)
	seqEnvoye uint32
	seqRecu   uint32       // touché seulement par la goroutine de lecture
	attendu   atomic.Int32 // type de la réponse attendue (-1 : aucune)

	reponses   chan protocole.Message
	evenements chan protocole.Message

	perdue       chan struct{}
	unePerte     sync.Once
	fermee       chan struct{}
	uneFermeture sync.Once
}

// Connecter fait la poignée de main, puis présente le jeton (LoginRequest).
func Connecter(adresse string, clePublique *ecdsa.PublicKey, jeton string, statut byte) (*SessionUDP, error) {
	serveur, err := net.ResolveUDPAddr("udp", adresse)
	if err != nil {
		return nil, err
	}
	conn, err := net.DialUDP("udp", nil, serveur)
	if err != nil {
		return nil, err
	}
	s := &SessionUDP{
		conn:       conn,
		reponses:   make(chan protocole.Message, 1),
		evenements: make(chan protocole.Message, 64),
		perdue:     make(chan struct{}),
		fermee:     make(chan struct{}),
	}
	s.attendu.Store(-1)
	if err := s.poigneeDeMain(clePublique); err != nil {
		conn.Close()
		return nil, err
	}
	go s.lire()

	m, err := s.Requete(protocole.LoginRequest, []protocole.Champ{
		{Etiquette: protocole.ChampJeton, Valeur: protocole.Texte(jeton)},
		{Etiquette: protocole.ChampStatut, Valeur: protocole.Octet(statut)},
	})
	if err != nil {
		s.Fermer()
		return nil, err
	}
	if c, _ := m.Octet(protocole.ChampCodeResultat); c != protocole.CodeSucces {
		s.Fermer()
		return nil, ErrIdentification
	}
	s.Nom, _ = m.Texte(protocole.ChampNomUtilisateur)
	return s, nil
}

// poigneeDeMain envoie le HelloRequest (clé X25519 éphémère) et attend le HelloResponse, dont on vérifie la
// signature avec la clé publique de la configuration. Une signature invalide met fin à la session.
func (s *SessionUDP) poigneeDeMain(clePublique *ecdsa.PublicKey) error {
	ephemere, err := protocole.NouvelleCleEphemere()
	if err != nil {
		return err
	}
	cleClient := ephemere.PublicKey().Bytes()
	hello, err := protocole.EncoderClair(protocole.HelloRequest, []protocole.Champ{
		{Etiquette: protocole.ChampClePublique, Valeur: cleClient},
	})
	if err != nil {
		return err
	}
	tampon := make([]byte, 2048)
	for essai := 0; essai < essaisMax; essai++ {
		if _, err := s.conn.Write(hello); err != nil {
			return ErrSessionPerdue
		}
		limite := time.Now().Add(delaiReponse)
		for {
			_ = s.conn.SetReadDeadline(limite)
			n, err := s.conn.Read(tampon)
			if err != nil {
				break // délai dépassé (ou serveur absent) : nouvel essai
			}
			m, err := protocole.Decoder(tampon[:n], protocole.ServeurVersClient, nil)
			if err != nil || m.Type != protocole.HelloResponse {
				continue // rejet silencieux
			}
			if c, _ := m.Octet(protocole.ChampCodeResultat); c != protocole.CodeSucces {
				return ErrPoigneeRefusee
			}
			cleServeur, err := m.Octets(protocole.ChampClePublique, 32)
			if err != nil {
				continue
			}
			signature, _ := m.Octets(protocole.ChampSignature, 0)
			if !protocole.VerifierSignature(clePublique, cleClient, cleServeur, signature) {
				return ErrSignature // sans cette vérification : attaque de l'homme du milieu
			}
			if s.cles, err = protocole.ClesDeSession(ephemere, cleServeur); err != nil {
				return err
			}
			_ = s.conn.SetReadDeadline(time.Time{})
			return nil
		}
	}
	return ErrSessionPerdue
}

// lire est la seule goroutine qui lit le socket. Elle sépare les événements des réponses.
func (s *SessionUDP) lire() {
	tampon := make([]byte, 2048)
	for {
		n, err := s.conn.Read(tampon)
		if err != nil {
			select {
			case <-s.fermee:
				return
			default:
			}
			if errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		m, err := protocole.Decoder(tampon[:n], protocole.ServeurVersClient, s.cles)
		if err != nil || protocole.EnClair(m.Type) {
			continue // rejet silencieux (dont un type client → serveur renvoyé par un attaquant)
		}
		seq, _ := m.Int(protocole.ChampNumeroSequence)
		if seq <= s.seqRecu {
			continue // pas plus grand que le dernier reçu : rejet
		}
		s.seqRecu = seq
		if m.Type == protocole.Evenement {
			select {
			case s.evenements <- m:
			default:
				log.Printf("événement perdu : file pleine")
			}
			continue
		}
		if int32(m.Type) == s.attendu.Load() {
			select {
			case s.reponses <- m:
			default:
			}
		}
	}
}

// Requete envoie une requête et attend sa réponse. Sans réponse après 1 seconde, la MÊME
// requête est renvoyée avec le MÊME numéro (chiffrée de nouveau, donc avec un nouveau nonce).
// Après 3 essais sans réponse, la session est perdue.
func (s *SessionUDP) Requete(typ byte, champs []protocole.Champ) (protocole.Message, error) {
	s.muRequete.Lock()
	defer s.muRequete.Unlock()
	select {
	case <-s.perdue:
		return protocole.Message{}, ErrSessionPerdue
	case <-s.fermee:
		return protocole.Message{}, ErrSessionPerdue
	default:
	}

	s.seqEnvoye++
	tous := append([]protocole.Champ{
		{Etiquette: protocole.ChampNumeroSequence, Valeur: protocole.Int(s.seqEnvoye)},
	}, champs...)
	s.attendu.Store(int32(protocole.ReponseA(typ)))
	defer s.attendu.Store(-1)
	select { // une vieille réponse arrivée en retard ne doit pas servir de réponse à celle-ci
	case <-s.reponses:
	default:
	}

	for essai := 1; essai <= essaisMax; essai++ {
		d, err := protocole.EncoderChiffre(typ, tous, s.cles)
		if err != nil {
			return protocole.Message{}, err
		}
		if _, err := s.conn.Write(d); err != nil {
			log.Printf("envoi : %v", err)
		}
		minuterie := time.NewTimer(delaiReponse)
		select {
		case m := <-s.reponses:
			minuterie.Stop()
			return m, nil
		case <-s.fermee:
			minuterie.Stop()
			return protocole.Message{}, ErrSessionPerdue
		case <-minuterie.C:
		}
	}
	s.unePerte.Do(func() { close(s.perdue) })
	return protocole.Message{}, ErrSessionPerdue
}

// LancerPing envoie un Ping toutes les 5 secondes et passe chaque Pong à surPong.
func (s *SessionUDP) LancerPing(surPong func(protocole.Message)) {
	go func() {
		minuterie := time.NewTicker(periodePing)
		defer minuterie.Stop()
		for {
			select {
			case <-s.fermee:
				return
			case <-s.perdue:
				return
			case <-minuterie.C:
				m, err := s.Requete(protocole.Ping, nil)
				if err != nil {
					return
				}
				if surPong != nil {
					surPong(m)
				}
			}
		}
	}()
}

// Evenements donne les Evenement du serveur, qui arrivent sans requête.
func (s *SessionUDP) Evenements() <-chan protocole.Message { return s.evenements }

// Perdue est fermé quand la session est perdue (3 essais sans réponse).
func (s *SessionUDP) Perdue() <-chan struct{} { return s.perdue }

// Fermee est fermé quand la session est fermée par le client.
func (s *SessionUDP) Fermee() <-chan struct{} { return s.fermee }

// Fermer ferme le socket. Les clés éphémères disparaissent avec la session.
func (s *SessionUDP) Fermer() {
	s.uneFermeture.Do(func() {
		close(s.fermee)
		s.conn.Close()
	})
}
