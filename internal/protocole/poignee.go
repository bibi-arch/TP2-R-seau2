// poignee.go — Poignée de main : X25519 et signature ECDSA.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package protocole

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"errors"
)

// Poignée de main (énoncé : « Poignée de main ») :
//
//  1. HelloRequest : clé publique X25519 éphémère du client.
//  2. HelloResponse : code, clé publique X25519 éphémère du serveur, et signature ECDSA P-256
//     faite avec la clé privée PERMANENTE du serveur, sur
//     SHA-256( clé publique du client (32 octets) || clé publique du serveur (32 octets) ).
//  3. Le client vérifie la signature avec la clé publique de sa configuration.
//  4. Chacun calcule le secret partagé X25519, puis en dérive les clés « enc » et « mac ».

// NouvelleCleEphemere génère une paire X25519 pour une seule session.
// Les 32 octets de la clé publique s'obtiennent avec PublicKey().Bytes().
func NouvelleCleEphemere() (*ecdh.PrivateKey, error) {
	return ecdh.X25519().GenerateKey(rand.Reader)
}

// Empreinte calcule ce que le serveur signe : SHA-256(clé du client || clé du serveur).
func Empreinte(cleClient, cleServeur []byte) [32]byte {
	h := sha256.New()
	h.Write(cleClient)
	h.Write(cleServeur)
	var e [32]byte
	copy(e[:], h.Sum(nil))
	return e
}

// Signer signe l'empreinte avec la clé privée permanente du serveur (ECDSA, encodage ASN.1).
func Signer(clePrivee *ecdsa.PrivateKey, cleClient, cleServeur []byte) ([]byte, error) {
	empreinte := Empreinte(cleClient, cleServeur)
	return ecdsa.SignASN1(rand.Reader, clePrivee, empreinte[:])
}

// VerifierSignature vérifie, côté client, que la poignée de main vient bien du vrai serveur.
func VerifierSignature(clePublique *ecdsa.PublicKey, cleClient, cleServeur, signature []byte) bool {
	empreinte := Empreinte(cleClient, cleServeur)
	return ecdsa.VerifyASN1(clePublique, empreinte[:], signature)
}

// ClesDeSession calcule le secret partagé X25519 avec la clé publique reçue de l'autre côté,
// puis en dérive les clés de la session.
func ClesDeSession(clePrivee *ecdh.PrivateKey, clePubliqueRecue []byte) (*Cles, error) {
	publique, err := ecdh.X25519().NewPublicKey(clePubliqueRecue) // refuse une taille ≠ 32
	if err != nil {
		return nil, err
	}
	secret, err := clePrivee.ECDH(publique)
	if err != nil {
		return nil, err
	}
	return DeriverCles(secret)
}

// LireClePriveePEM lit la clé privée ECDSA du serveur (PEM « PRIVATE KEY », PKCS #8).
func LireClePriveePEM(donnees []byte) (*ecdsa.PrivateKey, error) {
	bloc, _ := pem.Decode(donnees)
	if bloc == nil {
		return nil, errors.New("clé privée : aucun bloc PEM")
	}
	cle, err := x509.ParsePKCS8PrivateKey(bloc.Bytes)
	if err != nil {
		return nil, err
	}
	ecdsaCle, ok := cle.(*ecdsa.PrivateKey)
	if !ok {
		return nil, errors.New("clé privée : pas une clé ECDSA")
	}
	return ecdsaCle, nil
}

// LireClePubliquePEM lit la clé publique ECDSA du serveur (PEM « PUBLIC KEY », PKIX).
func LireClePubliquePEM(donnees []byte) (*ecdsa.PublicKey, error) {
	bloc, _ := pem.Decode(donnees)
	if bloc == nil {
		return nil, errors.New("clé publique : aucun bloc PEM")
	}
	cle, err := x509.ParsePKIXPublicKey(bloc.Bytes)
	if err != nil {
		return nil, err
	}
	ecdsaCle, ok := cle.(*ecdsa.PublicKey)
	if !ok {
		return nil, errors.New("clé publique : pas une clé ECDSA")
	}
	return ecdsaCle, nil
}
