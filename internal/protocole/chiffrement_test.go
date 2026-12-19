// chiffrement_test.go — Tests du chiffrement.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package protocole

import (
	"bytes"
	"testing"
)

// clesEssai dérive des clés de session à partir d'un secret de test.
func clesEssai(t *testing.T, secret string) *Cles {
	t.Helper()
	cles, err := DeriverCles([]byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	return cles
}

// requeteEssai donne les champs d'un ActionRequest : séquence 1, une partie, l'action 0 et le coup e2e4.
func requeteEssai() []Champ {
	partie := NouvelUUID()
	return []Champ{
		{ChampNumeroSequence, Int(1)},
		{ChampUUIDPartie, partie.Octets()},
		{ChampAction, Octet(ActionJouerCoup)},
		{ChampCoup, Texte("e2e4")},
	}
}

// TestChiffrementAllerRetour chiffre un message puis le relit avec les mêmes clés.
func TestChiffrementAllerRetour(t *testing.T) {
	cles := clesEssai(t, "secret partagé")
	d, err := EncoderChiffre(ActionRequest, requeteEssai(), cles)
	if err != nil {
		t.Fatal(err)
	}
	m, err := Decoder(d, ClientVersServeur, cles)
	if err != nil {
		t.Fatal(err)
	}
	coup, _ := m.Texte(ChampCoup)
	seq, _ := m.Int(ChampNumeroSequence)
	if m.Type != ActionRequest || coup != "e2e4" || seq != 1 {
		t.Errorf("message mal relu : type %d, coup %q, séquence %d", m.Type, coup, seq)
	}
}

// TestChiffrementNonceDifferent vérifie qu'un nouveau nonce est tiré à chaque envoi.
func TestChiffrementNonceDifferent(t *testing.T) {
	cles := clesEssai(t, "secret partagé")
	champs := requeteEssai()
	d1, _ := EncoderChiffre(ActionRequest, champs, cles)
	d2, _ := EncoderChiffre(ActionRequest, champs, cles)
	if bytes.Equal(d1, d2) {
		t.Error("deux chiffrements du même message doivent différer (nouveau nonce à chaque envoi)")
	}
	if bytes.Equal(d1[3:15], d2[3:15]) {
		t.Error("le nonce doit changer à chaque envoi")
	}
}

// TestChiffrementFalsification modifie un octet à divers endroits : le message doit toujours être rejeté.
func TestChiffrementFalsification(t *testing.T) {
	cles := clesEssai(t, "secret partagé")
	original, _ := EncoderChiffre(ActionRequest, requeteEssai(), cles)
	n := len(original)
	positions := map[string]int{
		"type":          0,
		"longueur":      2,
		"nonce":         5,
		"contenu":       20,
		"étiquette GCM": n - 33,
		"HMAC":          n - 1,
	}
	for nom, i := range positions {
		d := append([]byte(nil), original...)
		d[i] ^= 0x01
		if _, err := Decoder(d, ClientVersServeur, cles); err == nil {
			t.Errorf("octet modifié dans %s : accepté, devait être rejeté", nom)
		}
	}
}

// TestChiffrementMauvaiseCle vérifie qu'on ne peut pas lire un message sans les bonnes clés.
func TestChiffrementMauvaiseCle(t *testing.T) {
	d, _ := EncoderChiffre(ActionRequest, requeteEssai(), clesEssai(t, "secret partagé"))
	if _, err := Decoder(d, ClientVersServeur, clesEssai(t, "autre secret")); err == nil {
		t.Error("un message chiffré avec d'autres clés doit être rejeté")
	}
	if _, err := Decoder(d, ClientVersServeur, nil); err == nil {
		t.Error("un message chiffré reçu sans clés doit être rejeté")
	}
}

// TestChiffrementReflexionRejetee renvoie au client un message qu'il a lui-même chiffré.
// Le HMAC est valide (mêmes clés dans les deux sens) : seul le contrôle du sens le rejette.
func TestChiffrementReflexionRejetee(t *testing.T) {
	cles := clesEssai(t, "secret partagé")
	login, _ := EncoderChiffre(LoginRequest, []Champ{
		{ChampNumeroSequence, Int(1)}, {ChampJeton, Texte("jeton")}, {ChampStatut, Octet(StatutActif)},
	}, cles)
	if _, err := Decoder(login, ServeurVersClient, cles); err == nil {
		t.Error("un LoginRequest renvoyé au client doit être rejeté")
	}
}

// TestChiffrementSequenceObligatoire vérifie qu'un message chiffré sans numéro de séquence est rejeté.
func TestChiffrementSequenceObligatoire(t *testing.T) {
	cles := clesEssai(t, "secret partagé")
	d, _ := EncoderChiffre(Ping, nil, cles) // aucun champ 9
	if _, err := Decoder(d, ClientVersServeur, cles); err == nil {
		t.Error("un message chiffré sans numéro de séquence doit être rejeté")
	}
}
