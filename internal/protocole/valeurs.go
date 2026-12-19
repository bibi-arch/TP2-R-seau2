// valeurs.go — Valeurs des champs : Byte, Int, String et UUID.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package protocole

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Valeurs des champs (énoncé : « Format d'un message ») :
// UUID = 16 octets bruts; String = UTF-8; Int = 4 octets non signé gros-boutiste; Byte = 1 octet.

// Octet encode une valeur Byte.
func Octet(b byte) []byte { return []byte{b} }

// Int encode une valeur Int (4 octets, gros-boutiste).
func Int(v uint32) []byte { return binary.BigEndian.AppendUint32(nil, v) }

// Texte encode une valeur String (UTF-8 : une chaîne Go l'est déjà).
func Texte(s string) []byte { return []byte(s) }

// UUID est un identifiant de 16 octets : bruts sur le réseau, en texte
// xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx dans l'API, la WebSocket et la base de données.
type UUID [16]byte

// NouvelUUID tire un UUID version 4 (aléatoire) avec crypto/rand.
func NouvelUUID() UUID {
	var u UUID
	if _, err := rand.Read(u[:]); err != nil {
		panic(err) // crypto/rand ne peut pas échouer sur un système sain
	}
	u[6] = (u[6] & 0x0f) | 0x40 // version 4
	u[8] = (u[8] & 0x3f) | 0x80 // variante RFC 4122
	return u
}

// String donne la forme texte de l'UUID.
func (u UUID) String() string {
	return fmt.Sprintf("%x-%x-%x-%x-%x", u[0:4], u[4:6], u[6:8], u[8:10], u[10:16])
}

// Octets donne les 16 octets bruts, pour un champ TLV.
func (u UUID) Octets() []byte { return u[:] }

// EstNul indique si l'UUID n'a jamais été rempli.
func (u UUID) EstNul() bool { return u == UUID{} }

// ParseUUID lit la forme texte d'un UUID.
func ParseUUID(s string) (UUID, error) {
	var u UUID
	if len(s) != 36 || s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
		return u, errors.New("UUID mal formé")
	}
	b, err := hex.DecodeString(strings.ReplaceAll(s, "-", ""))
	if err != nil || len(b) != 16 {
		return u, errors.New("UUID mal formé")
	}
	copy(u[:], b)
	return u, nil
}

// A indique si le message contient le champ.
func (m Message) A(etiquette byte) bool { return len(m.Champs[etiquette]) > 0 }

// Toutes donne toutes les valeurs d'un champ répété (par exemple les coups possibles).
func (m Message) Toutes(etiquette byte) [][]byte { return m.Champs[etiquette] }

// valeur donne la première valeur du champ, et vérifie sa taille quand elle est fixe (taille > 0).
func (m Message) valeur(etiquette byte, taille int) ([]byte, error) {
	v := m.Champs[etiquette]
	if len(v) == 0 {
		return nil, fmt.Errorf("champ %d absent", etiquette)
	}
	if taille > 0 && len(v[0]) != taille {
		return nil, fmt.Errorf("champ %d : %d octets au lieu de %d", etiquette, len(v[0]), taille)
	}
	return v[0], nil
}

// Octet lit un champ Byte (1 octet).
func (m Message) Octet(etiquette byte) (byte, error) {
	v, err := m.valeur(etiquette, 1)
	if err != nil {
		return 0, err
	}
	return v[0], nil
}

// Int lit un champ Int (4 octets, gros-boutiste).
func (m Message) Int(etiquette byte) (uint32, error) {
	v, err := m.valeur(etiquette, 4)
	if err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint32(v), nil
}

// UUID lit un champ UUID (16 octets).
func (m Message) UUID(etiquette byte) (UUID, error) {
	v, err := m.valeur(etiquette, 16)
	if err != nil {
		return UUID{}, err
	}
	return UUID(v), nil
}

// Texte lit un champ String, qui doit être de l'UTF-8 valide.
func (m Message) Texte(etiquette byte) (string, error) {
	v, err := m.valeur(etiquette, 0)
	if err != nil {
		return "", err
	}
	if !utf8.Valid(v) {
		return "", fmt.Errorf("champ %d : UTF-8 invalide", etiquette)
	}
	return string(v), nil
}

// Octets lit un champ de taille fixe sans l'interpréter (par exemple une clé publique de 32 octets).
func (m Message) Octets(etiquette byte, taille int) ([]byte, error) {
	return m.valeur(etiquette, taille)
}
