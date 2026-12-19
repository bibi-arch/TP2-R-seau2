// tlv_test.go — Tests du format des messages, dont le jeu d'essai de l'énoncé.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package protocole

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"testing"
)

// Jeu d'essai de l'énoncé : un HelloRequest dont la clé publique vaut 00 01 02 ... 1f.
//
//	00 00 23                       HelloRequest, longueur du contenu = 35
//	0e 00 20 00 01 02 03 ... 1f    clé publique X25519 éphémère (32 octets)
//	e0 73 f8 73 80 05 5d 36 41 36 ea 4d 09 91 d1 84
//	90 13 03 b2 bc 0e 81 92 56 73 45 51 26 90 14 dc    SHA-256 de tous les octets précédents
//
// Le message complet fait 70 octets.

// cleEssai est la clé publique de l'énoncé : 00 01 02 ... 1f.
func cleEssai() []byte {
	cle := make([]byte, 32)
	for i := range cle {
		cle[i] = byte(i)
	}
	return cle
}

// jeuEssai donne les 70 octets attendus, recopiés de l'énoncé.
func jeuEssai() []byte {
	d, _ := hex.DecodeString("000023" +
		"0e0020" + "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f" +
		"e073f87380055d364136ea4d0991d184901303b2bc0e819256734551269014dc")
	return d
}

// TestJeuEssaiHelloRequest vérifie que l'encodeur produit exactement les 70 octets de l'énoncé.
func TestJeuEssaiHelloRequest(t *testing.T) {
	cle := cleEssai()
	attendu := jeuEssai()

	obtenu, err := EncoderClair(HelloRequest, []Champ{{ChampClePublique, cle}})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(obtenu, attendu) {
		t.Errorf("\nobtenu  %x\nattendu %x", obtenu, attendu)
	}
}

// TestDecoderChamps décode une suite de champs, dont un répété, puis des champs tronqués.
func TestDecoderChamps(t *testing.T) {
	cle := cleEssai()
	// Le champ 17 est répété, comme dans la réponse aux coups possibles.
	contenu := EncoderChamps([]Champ{
		{ChampClePublique, cle},
		{ChampCoup, []byte("e2e4")},
		{ChampCoup, []byte("e2e3")},
	})

	champs, err := DecoderChamps(contenu)
	if err != nil {
		t.Fatal(err)
	}
	if len(champs[ChampClePublique]) != 1 || !bytes.Equal(champs[ChampClePublique][0], cle) {
		t.Errorf("clé publique mal décodée : %x", champs[ChampClePublique])
	}
	if len(champs[ChampCoup]) != 2 || string(champs[ChampCoup][0]) != "e2e4" || string(champs[ChampCoup][1]) != "e2e3" {
		t.Errorf("champ répété mal décodé : %q", champs[ChampCoup])
	}

	// Un champ tronqué doit être rejeté sans faire planter le programme.
	if _, err := DecoderChamps(contenu[:len(contenu)-1]); err == nil {
		t.Error("une valeur tronquée doit être rejetée")
	}
	if _, err := DecoderChamps([]byte{ChampClePublique, 0x00}); err == nil {
		t.Error("un en-tête de champ tronqué doit être rejeté")
	}
}

// TestDecoderJeuEssai vérifie que le décodeur retrouve la clé publique dans les 70 octets de l'énoncé.
func TestDecoderJeuEssai(t *testing.T) {
	m, err := Decoder(jeuEssai(), ClientVersServeur, nil)
	if err != nil {
		t.Fatal(err)
	}
	if m.Type != HelloRequest {
		t.Errorf("type %d au lieu de HelloRequest", m.Type)
	}
	cle, err := m.Octets(ChampClePublique, 32)
	if err != nil || !bytes.Equal(cle, cleEssai()) {
		t.Errorf("clé publique non retrouvée : %x (%v)", cle, err)
	}
}

// TestDecoderRejets passe en revue les datagrammes que le décodeur doit refuser.
func TestDecoderRejets(t *testing.T) {
	modifie := func(f func(d []byte) []byte) []byte { return f(jeuEssai()) }

	// Un message bien formé, mais qui dépasse 1400 octets au total.
	long := []byte{HelloRequest}
	long = binary.BigEndian.AppendUint16(long, 1400)
	long = append(long, make([]byte, 1400)...)
	h := sha256.Sum256(long)
	long = append(long, h[:]...)

	// Un HelloRequest valide mais sans sa clé publique (champ obligatoire).
	sansCle, _ := EncoderClair(HelloRequest, []Champ{{ChampCoup, []byte("e2e4")}})

	cas := map[string][]byte{
		"vide":                     {},
		"tronqué":                  jeuEssai()[:69],
		"un octet de trop":         append(jeuEssai(), 0),
		"longueur incohérente":     modifie(func(d []byte) []byte { d[2] = 0x22; return d }),
		"hachage modifié":          modifie(func(d []byte) []byte { d[69] ^= 1; return d }),
		"contenu modifié":          modifie(func(d []byte) []byte { d[10] ^= 1; return d }),
		"type inconnu":             modifie(func(d []byte) []byte { d[0] = 99; return d }),
		"plus de 1400 octets":      long,
		"champ obligatoire absent": sansCle,
	}
	for nom, d := range cas {
		if _, err := Decoder(d, ClientVersServeur, nil); err == nil {
			t.Errorf("%s : accepté, devait être rejeté", nom)
		}
	}

	// Le bon message, mais reçu par le client : un type client → serveur est rejeté.
	if _, err := Decoder(jeuEssai(), ServeurVersClient, nil); err == nil {
		t.Error("un HelloRequest reçu par le client doit être rejeté (mauvais sens)")
	}
}

// TestDecoderChampInconnuIgnore vérifie qu'un champ inconnu est ignoré et que le message reste valide.
func TestDecoderChampInconnuIgnore(t *testing.T) {
	d, err := EncoderClair(HelloRequest, []Champ{{ChampClePublique, cleEssai()}, {200, []byte("inconnu")}})
	if err != nil {
		t.Fatal(err)
	}
	m, err := Decoder(d, ClientVersServeur, nil)
	if err != nil {
		t.Fatalf("un champ inconnu doit être ignoré : %v", err)
	}
	if !m.A(ChampClePublique) {
		t.Error("la clé publique doit rester lisible")
	}
}
