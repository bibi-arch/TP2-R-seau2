// chiffrement.go — Chiffrement des messages : AES-256-GCM et HMAC-SHA256.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package protocole

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
)

// Canal chiffré (tous les messages sauf HelloRequest et HelloResponse) :
//
//	contenu = nonce (12 octets) || AES-256-GCM(suite de TLV), sans données additionnelles (nil)
//	hachage = HMAC-SHA256(type || longueur || contenu chiffré), avec la clé « mac »
//
// Clés dérivées du secret partagé X25519 (32 octets), les mêmes dans les deux sens :
//
//	clé « enc » = SHA-256(secret || "enc")   pour AES-256-GCM
//	clé « mac » = SHA-256(secret || "mac")   pour le HMAC

const tailleNonce = 12

// Cles sont les clés d'une session : AES-256-GCM prêt à l'emploi, et la clé du HMAC.
type Cles struct {
	aead cipher.AEAD
	mac  []byte
}

// deriver calcule SHA-256(secret || etiquette).
func deriver(secret []byte, etiquette string) []byte {
	h := sha256.New()
	h.Write(secret)
	h.Write([]byte(etiquette))
	return h.Sum(nil)
}

// DeriverCles dérive les clés « enc » et « mac » du secret partagé, avec la formule imposée.
func DeriverCles(secret []byte) (*Cles, error) {
	bloc, err := aes.NewCipher(deriver(secret, "enc")) // 32 octets : AES-256
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(bloc)
	if err != nil {
		return nil, err
	}
	return &Cles{aead: aead, mac: deriver(secret, "mac")}, nil
}

// calculerHMAC calcule le HMAC-SHA256 des données avec la clé « mac ».
func (c *Cles) calculerHMAC(donnees []byte) []byte {
	h := hmac.New(sha256.New, c.mac)
	h.Write(donnees)
	return h.Sum(nil)
}

// EncoderChiffre construit un message chiffré. Les champs doivent déjà contenir le numéro
// de séquence (étiquette 9). Un nouveau nonce est tiré à chaque appel, renvoi compris.
func EncoderChiffre(typ byte, champs []Champ, cles *Cles) ([]byte, error) {
	clair := EncoderChamps(champs)

	nonce := make([]byte, tailleNonce)
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	// Seal ajoute le texte chiffré (et l'étiquette GCM de 16 octets) à la suite du nonce :
	// contenu = nonce || chiffré. Pas de données additionnelles : nil.
	contenu := cles.aead.Seal(nonce, nonce, clair, nil)

	if tailleEnTete+len(contenu)+tailleHachage > TailleMax {
		return nil, errors.New("message trop long")
	}
	message := []byte{typ}
	message = binary.BigEndian.AppendUint16(message, uint16(len(contenu)))
	message = append(message, contenu...)
	message = append(message, cles.calculerHMAC(message)...) // HMAC de tout ce qui précède
	return message, nil
}

// ouvrir vérifie le HMAC, puis déchiffre. avantHachage = type || longueur || contenu chiffré.
func (c *Cles) ouvrir(avantHachage, hachage []byte) ([]byte, error) {
	// Le HMAC AVANT de déchiffrer, en temps constant : un message falsifié est rejeté
	// sans même être déchiffré, et le temps de comparaison ne révèle rien.
	if !hmac.Equal(c.calculerHMAC(avantHachage), hachage) {
		return nil, errors.New("HMAC invalide")
	}
	contenu := avantHachage[tailleEnTete:]
	if len(contenu) < tailleNonce+c.aead.Overhead() {
		return nil, errors.New("contenu chiffré trop court")
	}
	clair, err := c.aead.Open(nil, contenu[:tailleNonce], contenu[tailleNonce:], nil)
	if err != nil {
		return nil, errors.New("déchiffrement AES-GCM refusé")
	}
	return clair, nil
}
