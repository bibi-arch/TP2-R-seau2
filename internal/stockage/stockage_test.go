// stockage_test.go — Tests sur un vrai MariaDB (avec STOCKAGE_DSN).
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package stockage

import (
	"context"
	"os"
	"testing"
	"time"

	"echecs/internal/protocole"
)

// ouvrirPourTest ouvre la vraie base (scripts/bd-dev.sh) indiquée par STOCKAGE_DSN, par exemple
// echecs:<mot de passe>@tcp(127.0.0.1:3306)/echecs?parseTime=true&clientFoundRows=true.
// Sans cette variable, le test est sauté.
func ouvrirPourTest(t *testing.T) *BD {
	t.Helper()
	dsn := os.Getenv("STOCKAGE_DSN")
	if dsn == "" {
		t.Skip("STOCKAGE_DSN non défini : test d'intégration sauté")
	}
	b, err := Ouvrir(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Fermer() })
	return b
}

// nouveauCompte crée un compte de test avec un nom unique.
func nouveauCompte(t *testing.T, b *BD) Compte {
	t.Helper()
	c := Compte{UUID: protocole.NouvelUUID(), Hachage: "hachage"}
	c.Utilisateur = "test-" + c.UUID.String()[:8]
	if ok, err := b.CreerCompte(context.Background(), c); err != nil || !ok {
		t.Fatalf("création du compte : %v %v", ok, err)
	}
	return c
}

// TestComptesEtConnectes suit un scénario complet : comptes, joueurs connectés, invitation,
// coup, conflit de concurrence, suspension et reprise refusée.
func TestComptesEtConnectes(t *testing.T) {
	b := ouvrirPourTest(t)
	ctx := context.Background()
	a, bb := nouveauCompte(t, b), nouveauCompte(t, b)

	if ok, _ := b.CreerCompte(ctx, Compte{UUID: protocole.NouvelUUID(), Utilisateur: a.Utilisateur, Hachage: "x"}); ok {
		t.Error("un nom d'utilisateur en double doit être refusé")
	}
	if c, err := b.CompteParNom(ctx, a.Utilisateur); err != nil || c.UUID != a.UUID {
		t.Errorf("CompteParNom : %v %v", c, err)
	}

	sa, sb := protocole.NouvelUUID(), protocole.NouvelUUID()
	_ = b.EnregistrerConnecte(ctx, a.UUID, sa, "pod-test", protocole.StatutActif)
	_ = b.EnregistrerConnecte(ctx, bb.UUID, sb, "pod-test", protocole.StatutActif)
	if ok, _ := b.Disponible(ctx, bb.UUID, 30*time.Second); !ok {
		t.Error("B connecté et actif doit être disponible")
	}
	if ok, _ := b.SigneDeVie(ctx, a.UUID, sa); !ok {
		t.Error("le signe de vie de la session courante doit réussir, même deux fois dans la même seconde")
	}
	if ok, _ := b.SigneDeVie(ctx, a.UUID, protocole.NouvelUUID()); ok {
		t.Error("une autre session ne doit pas toucher la ligne")
	}
	joueurs, _ := b.JoueursDisponibles(ctx, a.UUID, 30*time.Second)
	for _, j := range joueurs {
		if j.UUID == a.UUID.String() {
			t.Error("le demandeur ne doit pas paraître dans sa propre liste")
		}
	}

	// Une invitation en attente compte comme une partie : B n'est plus disponible.
	p := Partie{UUID: protocole.NouvelUUID(), Mode: protocole.ModeEnLigne, JoueurA: a.UUID, JoueurB: bb.UUID,
		Invite: bb.UUID, Etat: EtatEnAttente, FEN: "fen", Historique: []string{"cle"}}
	if err := b.CreerPartie(ctx, p, 2*time.Minute); err != nil {
		t.Fatal(err)
	}
	if ok, _ := b.Disponible(ctx, bb.UUID, 30*time.Second); ok {
		t.Error("B a une invitation en attente : il ne doit plus être disponible")
	}

	// Acceptation, coup, conflit de concurrence, suspension (un seul gagnant), reprise.
	if ok, err := b.AccepterInvitation(ctx, p.UUID, protocole.CouleurBlanc, 10*time.Minute); !ok || err != nil {
		t.Fatalf("acceptation : %v %v", ok, err)
	}
	lue, _ := b.ChargerPartie(ctx, p.UUID)
	if lue.Etat != EtatEnCours || !lue.CouleurConnue || lue.CouleurDe(bb.UUID) != protocole.CouleurNoir {
		t.Errorf("partie après acceptation : %+v", lue)
	}
	lue.FEN, lue.DemiCoups, lue.Historique = "fen2", 1, append(lue.Historique, "cle2")
	if ok, _ := b.EnregistrerCoup(ctx, lue, 0, 10*time.Minute); !ok {
		t.Error("le premier coup doit être enregistré")
	}
	if ok, _ := b.EnregistrerCoup(ctx, lue, 0, 10*time.Minute); ok {
		t.Error("un coup basé sur une position périmée doit être refusé")
	}
	if ok, _ := b.Suspendre(ctx, p.UUID); !ok {
		t.Error("la première suspension doit réussir")
	}
	if ok, _ := b.Suspendre(ctx, p.UUID); ok {
		t.Error("la seconde suspension ne doit rien modifier (un seul pod gagne)")
	}
	sauvegardees, _ := b.PartiesSauvegardees(ctx, bb.UUID)
	if len(sauvegardees) == 0 || sauvegardees[0].UUID != p.UUID {
		t.Error("la partie suspendue doit paraître dans les parties sauvegardées des deux joueurs")
	}
	if ok, _ := b.InviterReprise(ctx, p.UUID, a.UUID, 2*time.Minute); !ok {
		t.Error("invitation de reprise")
	}
	reprise, _ := b.ChargerPartie(ctx, p.UUID)
	if ok, _ := b.AnnulerInvitation(ctx, reprise, false); !ok {
		t.Error("annulation de l'invitation de reprise")
	}
	if apres, err := b.ChargerPartie(ctx, p.UUID); err != nil || apres.Etat != EtatSuspendue || apres.DemiCoups != 1 {
		t.Errorf("une reprise refusée doit garder la partie suspendue : %+v %v", apres, err)
	}

	if ok, _ := b.RetirerConnecte(ctx, a.UUID, sa); !ok {
		t.Error("retrait de la session courante")
	}
}

// TestRevocation vérifie la révocation d'un jti et le ménage des jetons expirés.
func TestRevocation(t *testing.T) {
	b := ouvrirPourTest(t)
	ctx := context.Background()
	jti := protocole.NouvelUUID().String()
	if r, _ := b.EstRevoque(ctx, jti); r {
		t.Error("un jti neuf ne doit pas être révoqué")
	}
	_ = b.Revoquer(ctx, jti, time.Now().Add(time.Hour))
	if r, _ := b.EstRevoque(ctx, jti); !r {
		t.Error("le jti doit être révoqué")
	}
	if err := b.NettoyerRevoques(ctx); err != nil {
		t.Error(err)
	}
	if r, _ := b.EstRevoque(ctx, jti); !r {
		t.Error("un jti pas encore expiré doit rester révoqué après le ménage")
	}
}
