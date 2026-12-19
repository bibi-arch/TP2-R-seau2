// config.go — Configuration du serveur, lue dans les variables d'environnement.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package main

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// config est la configuration du serveur, lue dans les variables d'environnement : ConfigMap et Secrets dans
// le cluster (cours 13), scripts/serveur-dev.sh en développement.
type config struct {
	Hote            string
	PortUDP         int
	PortRelais      int
	PortAPI         int
	APITLS          bool
	APICertificat   string
	APICle          string
	DureePartie     time.Duration
	DureeInvitation time.Duration
	DureeSession    time.Duration
	Origines        []string
	ConfianceXFF    bool

	BDHote        string
	BDPort        int
	BDNom         string
	BDUtilisateur string
	BDMotDePasse  string

	JWTSecret        []byte
	JWTRefreshSecret []byte
	RelaisSecret     []byte
	ClePrivee        []byte // PEM

	Stockfish         string
	StockfishMovetime time.Duration
	RelaisDNS         string
}

// lireConfig lit chaque variable, avec sa valeur par défaut, et réunit toutes les erreurs :
// le serveur refuse de démarrer s'il en manque une, mais il les signale toutes d'un coup.
func lireConfig() (config, error) {
	var c config
	var erreurs []error
	texte := func(nom, defaut string) string {
		if v, ok := os.LookupEnv(nom); ok {
			return v
		}
		return defaut
	}
	entier := func(nom string, defaut int) int {
		v, err := strconv.Atoi(texte(nom, strconv.Itoa(defaut)))
		if err != nil {
			erreurs = append(erreurs, fmt.Errorf("%s : nombre attendu", nom))
		}
		return v
	}
	duree := func(nom string, defaut time.Duration) time.Duration {
		v, err := time.ParseDuration(texte(nom, defaut.String()))
		if err != nil || v <= 0 {
			erreurs = append(erreurs, fmt.Errorf("%s : durée attendue (par exemple 30s, 2m)", nom))
		}
		return v
	}
	booleen := func(nom string) bool { return texte(nom, "false") == "true" }
	secret := func(nom string) string {
		v := os.Getenv(nom)
		if v == "" {
			erreurs = append(erreurs, fmt.Errorf("%s est absent", nom))
		}
		return v
	}

	c.Hote = texte("HOTE", "")
	c.PortUDP = entier("PORT_UDP", 8081)
	c.PortRelais = entier("PORT_RELAIS", 9000)
	c.PortAPI = entier("PORT_API", 8080)
	c.APITLS = booleen("API_TLS")
	c.APICertificat = texte("API_CERTIFICAT", "")
	c.APICle = texte("API_CLE", "")
	c.DureePartie = duree("DUREE_PARTIE", 10*time.Minute)
	c.DureeInvitation = duree("DUREE_INVITATION", 2*time.Minute)
	c.DureeSession = duree("DUREE_SESSION", 30*time.Second)
	for _, o := range strings.Split(texte("ORIGINES", ""), ",") {
		if o = strings.TrimSpace(o); o != "" {
			c.Origines = append(c.Origines, o)
		}
	}
	c.ConfianceXFF = booleen("CONFIANCE_XFF")

	c.BDHote = texte("BD_HOTE", "127.0.0.1")
	c.BDPort = entier("BD_PORT", 3306)
	c.BDNom = texte("BD_NOM", "echecs")
	c.BDUtilisateur = texte("BD_UTILISATEUR", "echecs")
	c.BDMotDePasse = secret("BD_MOT_DE_PASSE")

	c.JWTSecret = []byte(secret("JWT_SECRET"))
	c.JWTRefreshSecret = []byte(secret("JWT_REFRESH_SECRET"))
	c.RelaisSecret = []byte(secret("RELAIS_SECRET"))
	c.ClePrivee = []byte(secret("CLE_PRIVEE"))

	c.Stockfish = texte("STOCKFISH", "stockfish")
	c.StockfishMovetime = time.Duration(entier("STOCKFISH_MOVETIME_MS", 500)) * time.Millisecond
	c.RelaisDNS = texte("RELAIS_DNS", "serveur-interne")

	// Le serveur refuse de démarrer si une clé JWT est absente ou trop courte.
	if len(c.JWTSecret) > 0 && len(c.JWTSecret) < 32 {
		erreurs = append(erreurs, errors.New("JWT_SECRET doit faire au moins 32 octets"))
	}
	if len(c.JWTRefreshSecret) > 0 && len(c.JWTRefreshSecret) < 32 {
		erreurs = append(erreurs, errors.New("JWT_REFRESH_SECRET doit faire au moins 32 octets"))
	}
	if len(c.RelaisSecret) > 0 && len(c.RelaisSecret) < 32 {
		erreurs = append(erreurs, errors.New("RELAIS_SECRET doit faire au moins 32 octets"))
	}
	if c.APITLS && (c.APICertificat == "" || c.APICle == "") {
		erreurs = append(erreurs, errors.New("API_TLS=true exige API_CERTIFICAT et API_CLE"))
	}
	return c, errors.Join(erreurs...)
}
