// middleware_test.go — Tests du middleware JWT, des mots de passe, des noms et des limiteurs.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"echecs/internal/jeton"
	"echecs/internal/protocole"
)

var (
	cleAccess  = []byte("cle-access-de-test-de-32-octets!!")
	cleRefresh = []byte("cle-refresh-de-test-de-32-octets!")
)

// apiDeTest crée une API sans base de données; la révocation est simulée par une map.
func apiDeTest(t *testing.T, revoques map[string]bool) *API {
	t.Helper()
	g, err := jeton.Nouveau(cleAccess, cleRefresh, func(_ context.Context, jti string) (bool, error) {
		return revoques[jti], nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return &API{jetons: g}
}

// appeler passe une requête à travers le middleware. Le gestionnaire protégé note les claims
// qu'il trouve dans le contexte.
func appeler(a *API, autorisation string) (int, *jwt.RegisteredClaims) {
	var vues *jwt.RegisteredClaims
	protege := a.exigerJeton(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		vues = ClaimsDe(r.Context())
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodGet, "/joueurs", nil)
	if autorisation != "" {
		req.Header.Set("Authorization", autorisation)
	}
	rec := httptest.NewRecorder()
	protege.ServeHTTP(rec, req)
	return rec.Code, vues
}

// signer fabrique un jeton à la main, pour les cas que le serveur ne produit jamais.
func signer(t *testing.T, methode jwt.SigningMethod, claims jwt.RegisteredClaims, cle any) string {
	t.Helper()
	s, err := jwt.NewWithClaims(methode, claims).SignedString(cle)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// claimsValides donne des claims complets qui expirent dans duree (négative : déjà expirés).
func claimsValides(duree time.Duration) jwt.RegisteredClaims {
	maintenant := time.Now()
	return jwt.RegisteredClaims{
		Subject:   protocole.NouvelUUID().String(),
		ID:        protocole.NouvelUUID().String(),
		IssuedAt:  jwt.NewNumericDate(maintenant.Add(-time.Minute)),
		ExpiresAt: jwt.NewNumericDate(maintenant.Add(duree)),
	}
}

// TestMiddlewareJetonValide vérifie qu'un bon jeton passe et que ses claims arrivent dans le contexte.
func TestMiddlewareJetonValide(t *testing.T) {
	a := apiDeTest(t, nil)
	sujet := protocole.NouvelUUID().String()
	access, _ := a.jetons.CreerAccess(sujet)
	code, claims := appeler(a, "Bearer "+access)
	if code != http.StatusOK {
		t.Fatalf("jeton valide : code %d", code)
	}
	if claims == nil || claims.Subject != sujet {
		t.Errorf("les claims doivent être dans le contexte : %+v", claims)
	}
}

// TestMiddlewareRefus passe en revue les jetons que le middleware doit refuser avec un 401.
func TestMiddlewareRefus(t *testing.T) {
	revoque := claimsValides(time.Hour)
	a := apiDeTest(t, map[string]bool{revoque.ID: true})
	refresh, _ := a.jetons.CreerRefresh(protocole.NouvelUUID().String())
	sansExp := claimsValides(time.Hour)
	sansExp.ExpiresAt = nil
	sansSub := claimsValides(time.Hour)
	sansSub.Subject = ""

	cas := map[string]string{
		"sans en-tête":                   "",
		"pas Bearer":                     "Basic dXNlcjpwYXNz",
		"Bearer vide":                    "Bearer ",
		"jeton illisible":                "Bearer pas.un.jeton",
		"expiré":                         "Bearer " + signer(t, jwt.SigningMethodHS256, claimsValides(-time.Minute), cleAccess),
		"signé avec une autre clé":       "Bearer " + signer(t, jwt.SigningMethodHS256, claimsValides(time.Hour), []byte("une-autre-cle-secrete-de-32-octets")),
		"refresh à la place de l'access": "Bearer " + refresh,
		"algorithme none":                "Bearer " + signer(t, jwt.SigningMethodNone, claimsValides(time.Hour), jwt.UnsafeAllowNoneSignatureType),
		"algorithme HS512":               "Bearer " + signer(t, jwt.SigningMethodHS512, claimsValides(time.Hour), cleAccess),
		"sans expiration":                "Bearer " + signer(t, jwt.SigningMethodHS256, sansExp, cleAccess),
		"sans sub":                       "Bearer " + signer(t, jwt.SigningMethodHS256, sansSub, cleAccess),
		"révoqué (logout)":               "Bearer " + signer(t, jwt.SigningMethodHS256, revoque, cleAccess),
	}
	for nom, autorisation := range cas {
		code, claims := appeler(a, autorisation)
		if code != http.StatusUnauthorized {
			t.Errorf("%s : code %d, attendu 401", nom, code)
		}
		if claims != nil {
			t.Errorf("%s : le gestionnaire protégé n'aurait pas dû être appelé", nom)
		}
	}
}

// TestClesTropCourtes vérifie qu'une clé JWT trop courte empêche le démarrage.
func TestClesTropCourtes(t *testing.T) {
	if _, err := jeton.Nouveau([]byte("courte"), cleRefresh, nil); err == nil {
		t.Error("une clé de moins de 32 octets doit empêcher le démarrage")
	}
}

// TestMotDePasseValide vérifie les bornes du mot de passe : 10 caractères, 72 octets.
func TestMotDePasseValide(t *testing.T) {
	cas := map[string]bool{
		"court":                  false,
		"dix-carac":              false, // 9 caractères
		"dixcaract!":             true,
		"éééééééééé":             true, // 10 caractères, 20 octets
		string(make([]byte, 73)): false,
		"ééééééééééééééééééééééééééééééééééééé": false, // 37 caractères, 74 octets
	}
	for mdp, attendu := range cas {
		if motDePasseValide(mdp) != attendu {
			t.Errorf("motDePasseValide(%q) = %v, attendu %v", mdp, !attendu, attendu)
		}
	}
}

// TestGenererNom vérifie le format des noms générés (mot-mot-1234).
func TestGenererNom(t *testing.T) {
	format := regexp.MustCompile(`^[a-z]+-[a-z]+-[1-9][0-9]{3}$`)
	for i := 0; i < 50; i++ {
		nom, err := GenererNom()
		if err != nil || !format.MatchString(nom) {
			t.Fatalf("nom généré %q (%v)", nom, err)
		}
	}
}

// TestLimitationEssais vérifie le blocage après 3 échecs et la limite d'appels de /joueurs.
func TestLimitationEssais(t *testing.T) {
	l := nouveauLimiteurEssais(seuilEchecsNom)
	for i := 0; i < seuilEchecsNom-1; i++ {
		l.echec("nom:x")
	}
	if l.bloque("nom:x") {
		t.Error("deux échecs ne doivent pas encore bloquer")
	}
	l.echec("nom:x")
	if !l.bloque("nom:x") {
		t.Error("le 3ᵉ échec doit bloquer")
	}
	l.reussite("nom:x")
	if l.bloque("nom:x") {
		t.Error("une réussite efface les échecs")
	}

	appels := nouveauLimiteurAppels(3, time.Minute)
	for i := 0; i < 3; i++ {
		if !appels.autoriser("ip:a") {
			t.Fatal("les 3 premiers appels sont permis")
		}
	}
	if appels.autoriser("ip:a") {
		t.Error("le 4ᵉ appel dans la minute doit être refusé")
	}
	if !appels.autoriser("ip:b") {
		t.Error("une autre adresse a son propre compteur")
	}
}
