// Palette.cs — Couleurs et effets de l'interface.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

using Avalonia;
using Avalonia.Media;

namespace Echecs.Interface;

/// <summary>
/// Toutes les couleurs de l'interface au même endroit : un fond bleu nuit, des accents cyan
/// (les blancs, les actions) et magenta (les noirs). Les styles des boutons et des listes sont
/// dans App.axaml.
/// </summary>
public static class Palette
{
    public static readonly Color Cyan = Color.Parse("#00E5FF");
    public static readonly Color Magenta = Color.Parse("#FF3FD8");
    public static readonly Color Vert = Color.Parse("#3DFFA2");
    public static readonly Color Rouge = Color.Parse("#FF4D6D");

    public static readonly IBrush Texte = Pinceau("#D6E4FF");
    public static readonly IBrush TexteDiscret = Pinceau("#7489AD");
    public static readonly IBrush Panneau = Pinceau("#0E1628");
    public static readonly IBrush BordPanneau = Pinceau("#1C2C4A");

    public static readonly IBrush CaseClaire = Pinceau("#1F3A5C");
    public static readonly IBrush CaseFoncee = Pinceau("#0D1A30");
    public static readonly IBrush CaseChoisie = Pinceau("#11697A");
    public static readonly IBrush CaseDernierCoup = Pinceau("#3B2A63");
    public static readonly IBrush PieceBlanche = Pinceau("#EAF7FF");
    public static readonly IBrush PieceNoire = Pinceau("#FF5FDC");

    /// <summary>Un pinceau d'une seule couleur, à partir de sa valeur hexadécimale.</summary>
    public static IBrush Pinceau(string hex) => new SolidColorBrush(Color.Parse(hex));

    /// <summary>Un dégradé horizontal entre deux couleurs.</summary>
    public static IBrush Degrade(string debut, string fin) => new LinearGradientBrush
    {
        StartPoint = new RelativePoint(0, 0, RelativeUnit.Relative),
        EndPoint = new RelativePoint(1, 0, RelativeUnit.Relative),
        GradientStops =
        {
            new GradientStop(Color.Parse(debut), 0),
            new GradientStop(Color.Parse(fin), 1),
        },
    };

    /// <summary>Le fond de la fenêtre : un dégradé vertical, du noir bleuté au bleu nuit.</summary>
    public static IBrush Fond() => new LinearGradientBrush
    {
        StartPoint = new RelativePoint(0, 0, RelativeUnit.Relative),
        EndPoint = new RelativePoint(0, 1, RelativeUnit.Relative),
        GradientStops =
        {
            new GradientStop(Color.Parse("#060A14"), 0),
            new GradientStop(Color.Parse("#0C1730"), 1),
        },
    };

    /// <summary>Un halo lumineux autour d'un élément (pièces, titre, marqueurs).</summary>
    public static DropShadowEffect Halo(Color couleur, double flou) => new()
    {
        Color = couleur,
        BlurRadius = flou,
        OffsetX = 0,
        OffsetY = 0,
        Opacity = 0.9,
    };

    /// <summary>Une lueur autour d'un cadre, de la couleur donnée à demi transparente.</summary>
    public static BoxShadows Lueur(Color couleur, double flou) =>
        new(new BoxShadow { Blur = flou, Color = Color.FromArgb(0x66, couleur.R, couleur.G, couleur.B) });
}
