// session_test.go — Tests des numéros de séquence et des renvois.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package serveur

import (
	"context"
	"net"
	"testing"
	"time"

	"echecs/internal/protocole"
)

// TestClasserSequence vérifie la règle des numéros de séquence : nouveau, renvoi ou rejet.
func TestClasserSequence(t *testing.T) {
	s := &Session{}
	if s.classer(0) != sequenceRejetee {
		t.Error("le numéro 0 n'est jamais valide : le premier message chiffré porte le numéro 1")
	}
	if s.classer(1) != sequenceNouvelle {
		t.Error("1 après rien : nouvelle requête")
	}
	s.seqRecu, s.memo = 5, &reponse{seqRequete: 5}
	cas := map[uint32]decisionSequence{6: sequenceNouvelle, 9: sequenceNouvelle, 5: sequenceRenvoi, 4: sequenceRejetee, 1: sequenceRejetee}
	for seq, attendu := range cas {
		if obtenu := s.classer(seq); obtenu != attendu {
			t.Errorf("séquence %d après 5 : %v, attendu %v", seq, obtenu, attendu)
		}
	}
}

// banc réunit un serveur et un « client » UDP sur 127.0.0.1, une session déjà identifiée, et un
// traitement factice qui compte les appels.
type banc struct {
	s      *Serveur
	client *net.UDPConn
	cles   *protocole.Cles
	appels int
}

// nouveauBanc prépare le banc d'essai, sans base de données ni Stockfish.
func nouveauBanc(t *testing.T) *banc {
	t.Helper()
	b := &banc{}
	var err error
	b.cles, _ = protocole.DeriverCles([]byte("secret de session"))
	b.s = Nouveau(Config{DureeSession: 30 * time.Second}, nil, nil, nil, nil)
	if b.s.conn, err = net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)}); err != nil {
		t.Fatal(err)
	}
	if b.client, err = net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.s.conn.Close(); b.client.Close() })

	adresse := b.client.LocalAddr().(*net.UDPAddr)
	sess := nouvelleSession(adresse, b.cles, nil, nil)
	sess.identifie = true
	b.s.parAdresse[adresse.String()] = sess
	b.s.traiter = func(context.Context, *Session, protocole.Message) (byte, []protocole.Champ, error) {
		b.appels++
		return protocole.ActionResponse, []protocole.Champ{code(protocole.CodeSucces)}, nil
	}
	return b
}

// requete chiffre un ActionRequest avec ce numéro de séquence (un nouveau nonce à chaque appel).
func (b *banc) requete(t *testing.T, seq uint32) []byte {
	t.Helper()
	d, err := protocole.EncoderChiffre(protocole.ActionRequest, []protocole.Champ{
		champ(protocole.ChampNumeroSequence, protocole.Int(seq)),
		champ(protocole.ChampUUIDPartie, protocole.NouvelUUID().Octets()),
		champ(protocole.ChampAction, protocole.Octet(protocole.ActionJouerCoup)),
	}, b.cles)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// recevoir lit la réponse du serveur et retourne son numéro de séquence (0 : rien reçu).
func (b *banc) recevoir(t *testing.T) uint32 {
	t.Helper()
	tampon := make([]byte, 2048)
	_ = b.client.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	n, _, err := b.client.ReadFromUDP(tampon)
	if err != nil {
		return 0
	}
	m, err := protocole.Decoder(tampon[:n], protocole.ServeurVersClient, b.cles)
	if err != nil {
		t.Fatalf("réponse illisible : %v", err)
	}
	seq, _ := m.Int(protocole.ChampNumeroSequence)
	return seq
}

// TestRenvoiSansRetraitement est le test exigé sur les séquences et les renvois : un renvoi n'est
// pas retraité, sa réponse porte un nouveau numéro, et un vieux numéro est rejeté en silence.
func TestRenvoiSansRetraitement(t *testing.T) {
	b := nouveauBanc(t)
	adresse := b.client.LocalAddr().(*net.UDPAddr)

	b.s.traiterDatagramme(b.requete(t, 1), adresse)
	if seq := b.recevoir(t); seq != 1 {
		t.Fatalf("première réponse : séquence %d, attendu 1", seq)
	}

	// Le client n'a pas reçu la réponse : il renvoie la même requête, même numéro, nouveau nonce.
	b.s.traiterDatagramme(b.requete(t, 1), adresse)
	if seq := b.recevoir(t); seq != 2 {
		t.Errorf("réponse au renvoi : séquence %d, attendu 2 (nouveau numéro)", seq)
	}
	if b.appels != 1 {
		t.Errorf("la requête a été traitée %d fois : un renvoi ne doit jamais être retraité", b.appels)
	}

	b.s.traiterDatagramme(b.requete(t, 2), adresse)
	if seq := b.recevoir(t); seq != 3 || b.appels != 2 {
		t.Errorf("requête suivante : séquence %d, %d traitements", seq, b.appels)
	}

	// Un numéro déjà dépassé : rejet silencieux, aucune réponse.
	b.s.traiterDatagramme(b.requete(t, 1), adresse)
	if seq := b.recevoir(t); seq != 0 {
		t.Errorf("un vieux numéro doit être rejeté en silence, réponse reçue (séquence %d)", seq)
	}
}

// TestRejetSilencieux vérifie qu'un datagramme falsifié, ou d'une adresse inconnue, ne reçoit aucune réponse.
func TestRejetSilencieux(t *testing.T) {
	b := nouveauBanc(t)
	adresse := b.client.LocalAddr().(*net.UDPAddr)

	falsifie := b.requete(t, 1)
	falsifie[len(falsifie)-1] ^= 1
	b.s.traiterDatagramme(falsifie, adresse)
	if seq := b.recevoir(t); seq != 0 || b.appels != 0 {
		t.Error("un message au HMAC invalide doit être rejeté en silence")
	}

	inconnue := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1}
	b.s.traiterDatagramme(b.requete(t, 1), inconnue)
	if b.appels != 0 {
		t.Error("un datagramme hors session doit être ignoré")
	}
}
