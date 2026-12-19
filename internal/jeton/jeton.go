// jeton.go — Création et validation des JWT.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

// Package jeton crée et valide les JWT (cours 21). Il sert à l'API (middleware) et au
// serveur UDP (LoginRequest), qui valident un jeton exactement de la même façon.
//
// Énoncé : « Protocole : API HTTPS » (Jetons), « API HTTP du serveur ».
package jeton

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"echecs/internal/protocole"
)

const (
	// DureeAccess : durée de vie de l'access token (expire_dans = 900 secondes).
	DureeAccess = 15 * time.Minute
	// DureeRefresh : durée de vie du refresh token.
	DureeRefresh = 7 * 24 * time.Hour
	// TailleMinCle : les clés doivent faire au moins 32 octets.
	TailleMinCle = 32
)

// ErrJetonInvalide : jeton mal formé, mal signé, expiré ou révoqué.
var ErrJetonInvalide = errors.New("jeton invalide")

// Revocation dit si un jti a été révoqué (en base : la révocation doit être vue par tous les pods).
type Revocation func(ctx context.Context, jti string) (bool, error)

// Gestionnaire signe et valide les jetons. L'access token et le refresh token sont signés avec
// deux clés différentes : un refresh token ne peut donc jamais servir d'access token.
type Gestionnaire struct {
	cleAccess  []byte
	cleRefresh []byte
	estRevoque Revocation
}

// Nouveau refuse des clés absentes ou trop courtes : le serveur ne doit pas démarrer.
func Nouveau(cleAccess, cleRefresh []byte, estRevoque Revocation) (*Gestionnaire, error) {
	if len(cleAccess) < TailleMinCle || len(cleRefresh) < TailleMinCle {
		return nil, fmt.Errorf("JWT_SECRET et JWT_REFRESH_SECRET doivent faire au moins %d octets", TailleMinCle)
	}
	return &Gestionnaire{cleAccess: cleAccess, cleRefresh: cleRefresh, estRevoque: estRevoque}, nil
}

// creer signe un jeton HS256 avec les claims obligatoires : sub, iat, exp, jti.
func creer(sujet string, duree time.Duration, cle []byte) (string, error) {
	maintenant := time.Now()
	claims := jwt.RegisteredClaims{
		Subject:   sujet,                                     // sub : UUID du joueur
		ID:        protocole.NouvelUUID().String(),           // jti : identifiant unique, pour la révocation
		IssuedAt:  jwt.NewNumericDate(maintenant),            // iat
		ExpiresAt: jwt.NewNumericDate(maintenant.Add(duree)), // exp
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(cle)
}

// CreerAccess crée un access token (15 minutes).
func (g *Gestionnaire) CreerAccess(sujet string) (string, error) {
	return creer(sujet, DureeAccess, g.cleAccess)
}

// CreerRefresh crée un refresh token (7 jours).
func (g *Gestionnaire) CreerRefresh(sujet string) (string, error) {
	return creer(sujet, DureeRefresh, g.cleRefresh)
}

// ValiderAccess valide un access token (middleware de l'API et LoginRequest UDP).
func (g *Gestionnaire) ValiderAccess(ctx context.Context, jeton string) (*jwt.RegisteredClaims, error) {
	return g.valider(ctx, jeton, g.cleAccess)
}

// ValiderRefresh valide un refresh token (POST /refresh).
func (g *Gestionnaire) ValiderRefresh(ctx context.Context, jeton string) (*jwt.RegisteredClaims, error) {
	return g.valider(ctx, jeton, g.cleRefresh)
}

// valider vérifie la signature, l'algorithme, les dates et les claims obligatoires, puis
// demande à la base si le jti a été révoqué.
func (g *Gestionnaire) valider(ctx context.Context, jeton string, cle []byte) (*jwt.RegisteredClaims, error) {
	claims := &jwt.RegisteredClaims{}
	_, err := jwt.ParseWithClaims(jeton, claims,
		func(*jwt.Token) (any, error) { return cle, nil },
		jwt.WithValidMethods([]string{"HS256"}), // algorithme imposé : refuse "none", HS512, RS256...
		jwt.WithExpirationRequired(),            // un jeton sans exp est refusé
		jwt.WithIssuedAt(),                      // un iat dans le futur est refusé
	)
	if err != nil {
		return nil, ErrJetonInvalide
	}
	if claims.Subject == "" || claims.ID == "" || claims.IssuedAt == nil {
		return nil, ErrJetonInvalide // claims obligatoires
	}
	if _, err := protocole.ParseUUID(claims.Subject); err != nil {
		return nil, ErrJetonInvalide
	}
	if g.estRevoque != nil {
		revoque, err := g.estRevoque(ctx, claims.ID)
		if err != nil {
			return nil, fmt.Errorf("vérification de la révocation : %w", err)
		}
		if revoque {
			return nil, ErrJetonInvalide
		}
	}
	return claims, nil
}
