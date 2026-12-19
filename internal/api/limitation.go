// limitation.go — Limitation des essais de connexion et des appels à /joueurs.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package api

import (
	"sync"
	"time"
)

// Les compteurs sont gardés en mémoire, dans chaque pod (protégés par un mutex : plusieurs
// requêtes arrivent en même temps). Limite connue, documentée dans le README : avec N pods
// derrière la Gateway, un attaquant obtient jusqu'à N fois plus d'essais.

// limiteurEssais protège /login avec un délai croissant après des échecs. À partir du seuil, la clé
// est bloquée 1 s, puis 2 s, 4 s, 8 s... jusqu'à 15 minutes. Deux limiteurs sont utilisés :
// par nom (seuil 3 : protège un compte) et par adresse (seuil 10 : plusieurs joueurs peuvent
// partager une adresse, derrière un même routeur, ou 127.0.0.1 en développement).
// Les échecs plus vieux que la fenêtre (15 minutes) sont oubliés.
type limiteurEssais struct {
	mu      sync.Mutex
	seuil   int
	fenetre time.Duration
	etats   map[string]*etatEssais
}

// etatEssais est ce qu'on retient pour une clé : le nombre d'échecs récents et le blocage en cours.
type etatEssais struct {
	echecs       int
	bloqueJusqua time.Time
	vu           time.Time
}

const (
	seuilEchecsNom     = 3
	seuilEchecsAdresse = 10
	fenetreEchecs      = 15 * time.Minute
	blocageMax         = 15 * time.Minute
)

// nouveauLimiteurEssais crée un limiteur qui bloque une clé à partir de seuil échecs.
func nouveauLimiteurEssais(seuil int) *limiteurEssais {
	return &limiteurEssais{seuil: seuil, fenetre: fenetreEchecs, etats: map[string]*etatEssais{}}
}

// bloque indique si la clé doit encore attendre.
func (l *limiteurEssais) bloque(cle string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.etats[cle]
	return e != nil && time.Now().Before(e.bloqueJusqua)
}

// echec compte un échec et allonge le délai.
func (l *limiteurEssais) echec(cle string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	maintenant := time.Now()
	e := l.etats[cle]
	if e == nil || maintenant.Sub(e.vu) > l.fenetre {
		e = &etatEssais{} // aucun échec récent : on repart de zéro
		l.etats[cle] = e
	}
	e.echecs++
	e.vu = maintenant
	if e.echecs >= l.seuil {
		delai := blocageMax
		if puissance := e.echecs - l.seuil; puissance < 20 {
			delai = min(time.Second<<puissance, blocageMax)
		}
		e.bloqueJusqua = e.vu.Add(delai)
	}
}

// reussite efface les échecs de la clé.
func (l *limiteurEssais) reussite(cle string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.etats, cle)
}

// menage oublie les clés sans échec récent et qui ne sont plus bloquées.
func (l *limiteurEssais) menage() {
	l.mu.Lock()
	defer l.mu.Unlock()
	maintenant := time.Now()
	for cle, e := range l.etats {
		if maintenant.Sub(e.vu) > l.fenetre && maintenant.After(e.bloqueJusqua) {
			delete(l.etats, cle)
		}
	}
}

// limiteurAppels limite /joueurs à « limite » appels par fenêtre de « duree », pour chaque clé.
type limiteurAppels struct {
	mu       sync.Mutex
	limite   int
	duree    time.Duration
	fenetres map[string]*fenetre
}

// fenetre compte les appels d'une clé depuis le début de sa fenêtre.
type fenetre struct {
	debut time.Time
	n     int
}

// nouveauLimiteurAppels crée un limiteur de « limite » appels par « duree ».
func nouveauLimiteurAppels(limite int, duree time.Duration) *limiteurAppels {
	return &limiteurAppels{limite: limite, duree: duree, fenetres: map[string]*fenetre{}}
}

// autoriser compte un appel et dit s'il reste sous la limite.
func (l *limiteurAppels) autoriser(cle string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	maintenant := time.Now()
	f := l.fenetres[cle]
	if f == nil || maintenant.Sub(f.debut) >= l.duree {
		f = &fenetre{debut: maintenant}
		l.fenetres[cle] = f
	}
	f.n++
	return f.n <= l.limite
}

// menage oublie les fenêtres terminées.
func (l *limiteurAppels) menage() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for cle, f := range l.fenetres {
		if time.Since(f.debut) >= l.duree {
			delete(l.fenetres, cle)
		}
	}
}
