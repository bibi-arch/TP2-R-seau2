// tlv.go — Format des messages : en-tête, champs TLV et hachage.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package protocole

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
)

// Format d'un datagramme (un seul message par datagramme) :
//
//	[type : 1 octet][longueur : 2 octets][contenu][hachage : 32 octets]
//
// La longueur (gros-boutiste) ne compte que le contenu. Le contenu est une suite de
// champs TLV [étiquette : 1 octet][longueur : 2 octets][valeur], dans n'importe quel ordre.

const (
	// TailleMax est la taille maximale d'un message, hachage compris.
	TailleMax = 1400
	// tailleEnTete : le type (1 octet) et la longueur du contenu (2 octets).
	tailleEnTete = 3
	// tailleHachage : SHA-256 (en clair) ou HMAC-SHA256 (chiffré), 32 octets dans les deux cas.
	tailleHachage = sha256.Size
)

// Decoder vérifie et décode un datagramme reçu. Toute erreur veut dire « rejeter en silence » :
// l'appelant journalise la raison et ne répond rien.
//
// attendu est le sens que le récepteur accepte (le serveur : ClientVersServeur; le client :
// ServeurVersClient). cles sont les clés de la session; nil avant la poignée de main, et seuls
// les messages en clair peuvent alors être lus.
//
// La vérification du numéro de séquence (plus grand que le dernier reçu) appartient à la
// session, qui connaît le dernier numéro : Decoder vérifie seulement qu'il est présent.
func Decoder(d []byte, attendu Sens, cles *Cles) (Message, error) {
	// 1. La taille, avant de lire quoi que ce soit.
	if len(d) > TailleMax {
		return Message{}, fmt.Errorf("message de %d octets : plus de %d", len(d), TailleMax)
	}
	if len(d) < tailleEnTete+tailleHachage {
		return Message{}, errors.New("message trop court")
	}
	typ := d[0]
	longueur := int(binary.BigEndian.Uint16(d[1:3]))
	if tailleEnTete+longueur+tailleHachage != len(d) {
		return Message{}, errors.New("la longueur ne correspond pas à la taille du datagramme")
	}

	// 2. Le type : connu, et dans le bon sens (sinon un attaquant pourrait renvoyer au client
	// un message que le client a lui-même chiffré : le HMAC serait valide).
	sens, connu := sensDesTypes[typ]
	if !connu {
		return Message{}, fmt.Errorf("type %d inconnu", typ)
	}
	if sens != attendu {
		return Message{}, fmt.Errorf("type %d reçu dans le mauvais sens", typ)
	}

	// 3. Le hachage, puis le contenu en clair.
	avantHachage := d[:tailleEnTete+longueur] // type, longueur et contenu
	hachage := d[tailleEnTete+longueur:]
	var clair []byte
	if EnClair(typ) {
		attenduHachage := sha256.Sum256(avantHachage)
		if !bytes.Equal(attenduHachage[:], hachage) {
			return Message{}, errors.New("hachage SHA-256 invalide")
		}
		clair = d[tailleEnTete : tailleEnTete+longueur]
	} else {
		if cles == nil {
			return Message{}, errors.New("message chiffré reçu sans clés de session")
		}
		var err error
		clair, err = cles.ouvrir(avantHachage, hachage) // HMAC d'abord, puis AES-GCM
		if err != nil {
			return Message{}, err
		}
	}

	// 4. Les champs TLV, puis les champs obligatoires.
	champs, err := DecoderChamps(clair)
	if err != nil {
		return Message{}, err
	}
	m := Message{Type: typ, Champs: champs}
	for _, etiquette := range champsObligatoires[typ] {
		if !m.A(etiquette) {
			return Message{}, fmt.Errorf("type %d : champ obligatoire %d absent", typ, etiquette)
		}
	}
	if !EnClair(typ) {
		if _, err := m.Int(ChampNumeroSequence); err != nil {
			return Message{}, fmt.Errorf("numéro de séquence : %w", err)
		}
	}
	return m, nil
}

// Champ est un champ TLV à encoder : son étiquette et sa valeur.
type Champ struct {
	Etiquette byte
	Valeur    []byte
}

// EncoderChamps met les champs bout à bout : [étiquette][longueur sur 2 octets][valeur].
// L'ordre de la liste est conservé : les mêmes champs donnent toujours les mêmes octets.
func EncoderChamps(champs []Champ) []byte {
	var b []byte
	for _, c := range champs {
		b = append(b, c.Etiquette)
		b = binary.BigEndian.AppendUint16(b, uint16(len(c.Valeur)))
		b = append(b, c.Valeur...)
	}
	return b
}

// DecoderChamps lit une suite de champs TLV et les range par étiquette.
// Une étiquette répétée donne plusieurs valeurs. Un champ tronqué est une erreur.
// Une étiquette inconnue est gardée dans la map, mais personne ne la lira : elle est ignorée.
func DecoderChamps(contenu []byte) (map[byte][][]byte, error) {
	champs := make(map[byte][][]byte)
	i := 0 // début du champ courant
	for i < len(contenu) {
		// On vérifie que les 3 octets de l'en-tête sont là avant de les lire.
		if i+3 > len(contenu) {
			return nil, errors.New("en-tête de champ tronqué")
		}
		etiquette := contenu[i]
		longueur := int(binary.BigEndian.Uint16(contenu[i+1 : i+3]))

		debut := i + 3
		fin := debut + longueur
		if fin > len(contenu) {
			return nil, errors.New("valeur de champ tronquée")
		}
		champs[etiquette] = append(champs[etiquette], contenu[debut:fin])
		i = fin
	}
	return champs, nil
}

// EncoderClair construit un message en clair (HelloRequest, HelloResponse) :
// [type][longueur du contenu][contenu][SHA-256 de tout ce qui précède].
func EncoderClair(typ byte, champs []Champ) ([]byte, error) {
	contenu := EncoderChamps(champs)

	message := []byte{typ}
	message = binary.BigEndian.AppendUint16(message, uint16(len(contenu)))
	message = append(message, contenu...)

	hachage := sha256.Sum256(message)
	message = append(message, hachage[:]...)

	if len(message) > TailleMax {
		return nil, errors.New("message trop long")
	}
	return message, nil
}
