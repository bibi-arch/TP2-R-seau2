// relais.go — Relais des événements entre les pods.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package serveur

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log"
	"net"
	"time"

	"echecs/internal/protocole"
)

// Relais entre pods (énoncé : « Plusieurs pods »). Chaque pod ne connaît que les sessions qu'il
// détient : pour livrer un événement à un joueur, on l'envoie à TOUS les pods (Service headless
// serveur-interne, port UDP 9000), et seul celui qui détient la session du joueur le livre.
//
// Format (libre, puisqu'il ne circule qu'entre nos pods) : HMAC-SHA256 (32 octets) || JSON.
// La clé du HMAC vient du Secret RELAIS_SECRET; l'horodatage empêche de rejouer un vieux message.

const (
	genreEvenement = "evenement" // livrer un Evenement au joueur
	genreFermer    = "fermer"    // le joueur s'est reconnecté ailleurs : fermer son ancienne session
	ageMaxRelais   = 10 * time.Second
)

// messageRelais est ce qu'un pod envoie aux autres.
type messageRelais struct {
	Genre      string            `json:"genre"`
	Joueur     string            `json:"joueur"`           // UUID du destinataire
	Champs     []protocole.Champ `json:"champs,omitempty"` // champs de l'Evenement, sans le numéro de séquence
	Garder     string            `json:"garder,omitempty"` // « fermer » : la session à conserver
	Horodatage int64             `json:"ts"`               // UnixMilli
}

// hmacRelais calcule le HMAC-SHA256 du corps avec le secret partagé des pods.
func hmacRelais(secret, corps []byte) []byte {
	h := hmac.New(sha256.New, secret)
	h.Write(corps)
	return h.Sum(nil)
}

// signerRelais encode le message : HMAC || JSON.
func signerRelais(secret []byte, m messageRelais) ([]byte, error) {
	corps, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	return append(hmacRelais(secret, corps), corps...), nil
}

// verifierRelais rejette un message dont le HMAC est invalide, ou qui a plus de 10 secondes.
func verifierRelais(secret, d []byte, maintenant time.Time) (messageRelais, error) {
	var m messageRelais
	if len(d) < sha256.Size {
		return m, errors.New("relais : message trop court")
	}
	recu, corps := d[:sha256.Size], d[sha256.Size:]
	if !hmac.Equal(hmacRelais(secret, corps), recu) { // temps constant
		return m, errors.New("relais : HMAC invalide")
	}
	if err := json.Unmarshal(corps, &m); err != nil {
		return m, errors.New("relais : JSON invalide")
	}
	age := maintenant.Sub(time.UnixMilli(m.Horodatage))
	if age > ageMaxRelais || age < -ageMaxRelais {
		return m, errors.New("relais : message périmé (plus de 10 secondes)")
	}
	return m, nil
}

// relayer envoie le message à chaque pod. net.LookupIP sur le Service headless donne
// l'adresse de CHAQUE pod (la nôtre en fait partie : on se livre aussi par le réseau).
// Un datagramme peut se perdre : le Pong et l'action 7 permettent au client de se resynchroniser.
func (s *Serveur) relayer(m messageRelais) {
	m.Horodatage = time.Now().UnixMilli()
	d, err := signerRelais(s.cfg.SecretRelais, m)
	if err != nil {
		log.Printf("relais : %v", err)
		return
	}
	adresses, err := net.LookupIP(s.cfg.RelaisDNS)
	if err != nil {
		log.Printf("relais : résolution de %s : %v", s.cfg.RelaisDNS, err)
		return
	}
	for _, ip := range adresses {
		if v4 := ip.To4(); v4 != nil { // IPv4 seulement : « localhost » donne aussi ::1
			if _, err := s.connRelais.WriteToUDP(d, &net.UDPAddr{IP: v4, Port: s.cfg.PortRelais}); err != nil {
				log.Printf("relais vers %v : %v", v4, err)
			}
		}
	}
}

// boucleRelais reçoit les messages des autres pods (et les nôtres).
func (s *Serveur) boucleRelais() {
	tampon := make([]byte, 65535)
	for {
		n, adresse, err := s.connRelais.ReadFromUDP(tampon)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		m, err := verifierRelais(s.cfg.SecretRelais, tampon[:n], time.Now())
		if err != nil {
			s.rejet(adresse, err.Error())
			continue
		}
		s.appliquerRelais(m)
	}
}

// appliquerRelais applique un message reçu. Seul le pod qui détient la session du joueur agit;
// les autres l'ignorent.
func (s *Serveur) appliquerRelais(m messageRelais) {
	joueur, err := protocole.ParseUUID(m.Joueur)
	if err != nil {
		return
	}
	s.mu.RLock()
	sess := s.parJoueur[joueur]
	s.mu.RUnlock()
	if sess == nil {
		return // pas une session de ce pod
	}
	switch m.Genre {
	case genreFermer:
		if sess.id.String() != m.Garder {
			s.mu.Lock()
			s.retirerLocalement(sess)
			s.mu.Unlock()
			log.Printf("ancienne session %s fermée : le joueur s'est reconnecté ailleurs", sess.id)
		}
	case genreEvenement:
		sess.mu.Lock()
		if !sess.fermee.Load() && sess.identifie {
			s.envoyer(sess, protocole.Evenement, m.Champs) // chiffré avec les clés de CE joueur
		}
		sess.mu.Unlock()
	}
}
