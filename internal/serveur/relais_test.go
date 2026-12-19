// relais_test.go — Test du relais entre deux serveurs.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package serveur

import (
	"testing"
	"time"

	"echecs/internal/protocole"
)

// TestRelais signe un message de relais, le relit, puis vérifie les cas de rejet :
// message modifié, autre clé, message trop vieux, message tronqué.
func TestRelais(t *testing.T) {
	secret := []byte("secret du relais, au moins 32 octets!")
	m := messageRelais{
		Genre:      genreEvenement,
		Joueur:     protocole.NouvelUUID().String(),
		Champs:     evenement(protocole.EvenementCoupAdversaire, protocole.NouvelUUID(), champ(protocole.ChampCoup, protocole.Texte("e2e4"))),
		Horodatage: time.Now().UnixMilli(),
	}
	d, err := signerRelais(secret, m)
	if err != nil {
		t.Fatal(err)
	}

	lu, err := verifierRelais(secret, d, time.Now())
	if err != nil {
		t.Fatalf("un message valide doit être accepté : %v", err)
	}
	if lu.Joueur != m.Joueur || len(lu.Champs) != 3 || string(lu.Champs[2].Valeur) != "e2e4" {
		t.Errorf("message relu : %+v", lu)
	}

	modifie := append([]byte(nil), d...)
	modifie[len(modifie)-3] ^= 1 // dans le JSON
	if _, err := verifierRelais(secret, modifie, time.Now()); err == nil {
		t.Error("un message modifié doit être rejeté")
	}
	if _, err := verifierRelais([]byte("une autre clé, tout aussi longue!!!!"), d, time.Now()); err == nil {
		t.Error("un message signé avec une autre clé doit être rejeté")
	}
	if _, err := verifierRelais(secret, d, time.Now().Add(11*time.Second)); err == nil {
		t.Error("un message de plus de 10 secondes doit être rejeté")
	}
	if _, err := verifierRelais(secret, d[:10], time.Now()); err == nil {
		t.Error("un message tronqué doit être rejeté")
	}
}
