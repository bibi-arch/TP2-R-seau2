// poignee_test.go — Tests de la poignée de main et des UUID.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package protocole

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"testing"
)

// cleServeurEssai génère une clé ECDSA P-256 qui joue le rôle de la clé permanente du serveur.
func cleServeurEssai(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	cle, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return cle
}

// TestSignatureValide vérifie qu'une signature du serveur se vérifie avec sa clé publique.
func TestSignatureValide(t *testing.T) {
	cleServeur := cleServeurEssai(t)
	client, _ := NouvelleCleEphemere()
	serveur, _ := NouvelleCleEphemere()
	pc, ps := client.PublicKey().Bytes(), serveur.PublicKey().Bytes()

	sig, err := Signer(cleServeur, pc, ps)
	if err != nil {
		t.Fatal(err)
	}
	if !VerifierSignature(&cleServeur.PublicKey, pc, ps, sig) {
		t.Error("la signature du serveur doit se vérifier avec sa clé publique")
	}
}

// TestSignatureRefusee couvre les cas où la signature doit échouer : autre clé, clé X25519
// remplacée (homme du milieu), signature d'un imposteur.
func TestSignatureRefusee(t *testing.T) {
	cleServeur := cleServeurEssai(t)
	imposteur := cleServeurEssai(t)
	client, _ := NouvelleCleEphemere()
	serveur, _ := NouvelleCleEphemere()
	autre, _ := NouvelleCleEphemere()
	pc, ps := client.PublicKey().Bytes(), serveur.PublicKey().Bytes()
	sig, _ := Signer(cleServeur, pc, ps)

	if VerifierSignature(&imposteur.PublicKey, pc, ps, sig) {
		t.Error("une autre clé publique ne doit pas valider la signature")
	}
	if VerifierSignature(&cleServeur.PublicKey, pc, autre.PublicKey().Bytes(), sig) {
		t.Error("une clé X25519 du serveur remplacée (homme du milieu) doit faire échouer la signature")
	}
	if VerifierSignature(&cleServeur.PublicKey, autre.PublicKey().Bytes(), ps, sig) {
		t.Error("une clé X25519 du client remplacée doit faire échouer la signature")
	}
	sigImposteur, _ := Signer(imposteur, pc, ps)
	if VerifierSignature(&cleServeur.PublicKey, pc, ps, sigImposteur) {
		t.Error("une signature faite par un imposteur doit être refusée")
	}
}

// TestPoigneeMemesCles fait une poignée de main complète en mémoire : les deux côtés obtiennent
// les mêmes clés, et ce que l'un chiffre, l'autre le déchiffre.
func TestPoigneeMemesCles(t *testing.T) {
	client, _ := NouvelleCleEphemere()
	serveur, _ := NouvelleCleEphemere()

	clesClient, err := ClesDeSession(client, serveur.PublicKey().Bytes())
	if err != nil {
		t.Fatal(err)
	}
	clesServeur, err := ClesDeSession(serveur, client.PublicKey().Bytes())
	if err != nil {
		t.Fatal(err)
	}

	d, _ := EncoderChiffre(Ping, []Champ{{ChampNumeroSequence, Int(1)}}, clesClient)
	if _, err := Decoder(d, ClientVersServeur, clesServeur); err != nil {
		t.Errorf("le serveur doit lire ce que le client chiffre : %v", err)
	}
	d, _ = EncoderChiffre(Pong, []Champ{{ChampNumeroSequence, Int(1)}}, clesServeur)
	if _, err := Decoder(d, ServeurVersClient, clesClient); err != nil {
		t.Errorf("le client doit lire ce que le serveur chiffre : %v", err)
	}
}

// TestCleX25519MauvaiseTaille vérifie qu'une clé publique X25519 de la mauvaise taille est refusée.
func TestCleX25519MauvaiseTaille(t *testing.T) {
	client, _ := NouvelleCleEphemere()
	if _, err := ClesDeSession(client, make([]byte, 31)); err == nil {
		t.Error("une clé publique X25519 de 31 octets doit être refusée")
	}
}

// TestLirePEM relit des clés au format de scripts/generer-cles.sh (PKCS #8 et PKIX) et vérifie
// que la paire concorde.
func TestLirePEM(t *testing.T) {
	cle := cleServeurEssai(t)
	prive, _ := x509.MarshalPKCS8PrivateKey(cle)
	public, _ := x509.MarshalPKIXPublicKey(&cle.PublicKey)

	privee, err := LireClePriveePEM(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: prive}))
	if err != nil {
		t.Fatal(err)
	}
	publique, err := LireClePubliquePEM(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: public}))
	if err != nil {
		t.Fatal(err)
	}
	sig, _ := Signer(privee, []byte("a"), []byte("b"))
	if !VerifierSignature(publique, []byte("a"), []byte("b"), sig) {
		t.Error("la paire relue doit signer et vérifier")
	}
	if _, err := LireClePubliquePEM([]byte("pas du PEM")); err == nil {
		t.Error("un texte qui n'est pas du PEM doit être refusé")
	}
}

// TestUUIDTexte fait l'aller-retour entre un UUID et sa forme texte.
func TestUUIDTexte(t *testing.T) {
	u := NouvelUUID()
	relu, err := ParseUUID(u.String())
	if err != nil || relu != u {
		t.Errorf("aller-retour texte de l'UUID : %v, %v", relu, err)
	}
	if _, err := ParseUUID("pas-un-uuid"); err == nil {
		t.Error("un UUID mal formé doit être refusé")
	}
}
