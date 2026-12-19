// materiel.go — Matériel insuffisant pour mater.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package jeu

// Nulle par matériel insuffisant : Stockfish ne fournit rien, le serveur la code lui-même
// en lisant les pièces dans la FEN. La partie est nulle quand il ne reste, en plus des
// deux rois, que l'une de ces combinaisons :
//   - aucune pièce;
//   - un seul fou;
//   - un seul cavalier;
//   - un fou de chaque côté, sur des cases de même couleur.
//
// Dans tout autre cas (un pion, une tour, une dame, deux pièces mineures du même côté...),
// la partie continue.

// caseFoncee : en numérotant les colonnes a à h de 1 à 8, une case est foncée quand la somme
// de sa colonne et de sa rangée est paire (a1 = 1 + 1 = 2 : foncée).
func caseFoncee(p Piece) bool { return (p.Colonne+p.Rangee)%2 == 0 }

// MaterielInsuffisant indique si aucun des deux joueurs ne peut plus faire mat.
func MaterielInsuffisant(pos Position) bool {
	var fous []Piece
	mineures := 0 // fous et cavaliers
	for _, p := range pos.Pieces {
		switch p.Lettre {
		case 'K', 'k':
			// les deux rois sont toujours là
		case 'B', 'b':
			fous = append(fous, p)
			mineures++
		case 'N', 'n':
			mineures++
		default:
			return false // un pion, une tour ou une dame : le mat reste possible
		}
	}
	switch {
	case mineures == 0: // rois seuls
		return true
	case mineures == 1: // un seul fou, ou un seul cavalier
		return true
	case mineures == 2 && len(fous) == 2:
		unDeChaqueCote := fous[0].Blanche() != fous[1].Blanche()
		memeCouleur := caseFoncee(fous[0]) == caseFoncee(fous[1])
		return unDeChaqueCote && memeCouleur
	}
	return false
}
