// FenetrePromotion.cs — Fenêtre de choix de la pièce de promotion.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

using Avalonia;
using Avalonia.Controls;
using Avalonia.Layout;
using Avalonia.Media;

namespace Echecs.Interface;

/// <summary>
/// La fenêtre de promotion : le joueur choisit la pièce (dame, tour, fou ou cavalier), dont la
/// lettre est ajoutée à la fin du coup (e7e8q). L'interface ne sait pas si le coup est légal :
/// c'est le serveur qui le dira.
/// </summary>
public class FenetrePromotion : Window
{
    /// <summary>Construit les quatre boutons, aux couleurs du joueur qui fait la promotion.</summary>
    public FenetrePromotion(bool blancs)
    {
        Title = "Promotion";
        Width = 360;
        Height = 170;
        CanResize = false;
        WindowStartupLocation = WindowStartupLocation.CenterOwner;
        Background = Palette.Fond();

        var choix = new StackPanel
        {
            Orientation = Orientation.Horizontal,
            HorizontalAlignment = HorizontalAlignment.Center,
            Spacing = 12,
        };
        var couleur = blancs ? Palette.Cyan : Palette.Magenta;
        var pieces = new[] { ("q", "♛", "Dame"), ("r", "♜", "Tour"), ("b", "♝", "Fou"), ("n", "♞", "Cavalier") };
        foreach (var (lettre, glyphe, nom) in pieces)
        {
            var bouton = new Button
            {
                Content = new TextBlock
                {
                    Text = glyphe,
                    FontSize = 34,
                    FontFamily = MainWindow.PoliceEchecs,
                    Foreground = blancs ? Palette.PieceBlanche : Palette.PieceNoire,
                    Effect = Palette.Halo(couleur, 12),
                },
                Width = 66,
                Height = 66,
                Padding = new Thickness(0),
            };
            ToolTip.SetTip(bouton, nom);
            bouton.Click += (_, _) => Close(lettre);
            choix.Children.Add(bouton);
        }

        Content = new StackPanel
        {
            Spacing = 16,
            VerticalAlignment = VerticalAlignment.Center,
            Children =
            {
                new TextBlock
                {
                    Text = "CHOISISSEZ LA PIÈCE",
                    FontFamily = MainWindow.PoliceMono,
                    FontSize = 12,
                    FontWeight = FontWeight.Bold,
                    LetterSpacing = 2,
                    HorizontalAlignment = HorizontalAlignment.Center,
                    Foreground = new SolidColorBrush(Palette.Cyan),
                },
                choix,
            },
        };
    }
}
