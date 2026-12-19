// MainWindow.axaml.cs — Fenêtre principale : connexion, joueurs, parties et échiquier.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using System.Text.Json;
using System.Threading.Tasks;
using Avalonia;
using Avalonia.Controls;
using Avalonia.Controls.Primitives;
using Avalonia.Layout;
using Avalonia.Media;
using Avalonia.Threading;
using Ellipse = Avalonia.Controls.Shapes.Ellipse;

namespace Echecs.Interface;

/// <summary>
/// La fenêtre principale. L'interface est « mince » : elle affiche ce que le client Go lui envoie
/// et lui transmet les clics du joueur. Elle ne connaît ni les règles (les coups possibles
/// viennent du serveur) ni le serveur (elle ne parle qu'à la WebSocket locale du client Go).
///
/// Lancement, depuis le dossier TP2 :
///   dotnet run --project interface/Echecs.Interface -- config/client-a.json
/// </summary>
public partial class MainWindow : Window
{
    /// <summary>Police qui contient les symboles des pièces (Windows, puis Linux).</summary>
    public static readonly FontFamily PoliceEchecs = new("Segoe UI Symbol, DejaVu Sans, Noto Sans Symbols 2");

    /// <summary>Police à chasse fixe, pour les titres, l'état de la partie et le journal.</summary>
    public static readonly FontFamily PoliceMono = new("Cascadia Mono, Consolas, Courier New");

    private const int TailleCase = 64;

    // Les pièces pleines servent aux deux camps : c'est la couleur qui les distingue.
    // U+FE0E demande la version texte du pion, que Windows afficherait sinon en émoji.
    private static readonly Dictionary<char, string> Glyphes = new()
    {
        ['K'] = "♚", ['Q'] = "♛", ['R'] = "♜", ['B'] = "♝", ['N'] = "♞", ['P'] = "♟︎",
    };

    private readonly ClientGo _client = new();
    private int _portWs;
    private string _cheminJeton = "";

    // Ce que l'interface sait de la partie : seulement ce que le client Go lui a envoyé.
    private string? _partie;
    private string _maCouleur = "blancs";
    private string _fen = "";
    private string _dernierCoup = "";
    private string? _caseChoisie;
    private HashSet<string> _cibles = new();
    private string? _invitation;

    private readonly List<(string Uuid, string Nom)> _joueurs = new();
    private readonly List<JsonElement> _parties = new();
    private readonly Queue<string> _lignesJournal = new();
    private string _derniereEntree = "";

    private readonly TextBlock _etatServeur = new() { FontFamily = PoliceMono, FontSize = 12, FontWeight = FontWeight.Bold };
    private readonly Border _pastilleServeur = new() { CornerRadius = new CornerRadius(14), BorderThickness = new Thickness(1), Padding = new Thickness(14, 5), VerticalAlignment = VerticalAlignment.Center };
    private readonly TextBlock _utilisateur = new() { TextWrapping = TextWrapping.Wrap, Foreground = Palette.TexteDiscret, IsVisible = false };
    private readonly TextBlock _journal = new() { FontFamily = PoliceMono, FontSize = 11, TextWrapping = TextWrapping.Wrap, Foreground = Palette.TexteDiscret };
    private readonly TextBlock _infoPartie = new() { FontFamily = PoliceMono, FontSize = 13, TextWrapping = TextWrapping.Wrap, Foreground = Palette.Texte, LineHeight = 22 };
    private readonly TextBox _motDePasse = new() { PasswordChar = '•', PlaceholderText = "mot de passe (10 caractères ou plus)" };
    private readonly CheckBox _actif = new() { Content = "Actif (accepte les invitations)", IsChecked = true };
    private readonly ListBox _listeJoueurs = new() { Height = 120 };
    private readonly ListBox _listeParties = new() { Height = 120 };
    private readonly ComboBox _niveau = new() { ItemsSource = new[] { "debutant", "faible", "moyen", "expert" }, SelectedIndex = 2, Width = 120 };
    private readonly Button _reprendre = Bouton("Reprendre");
    private readonly Border _panneauInvitation = Alerte();
    private readonly TextBlock _texteInvitation = new() { TextWrapping = TextWrapping.Wrap, Foreground = Palette.Texte };
    private readonly Border _panneauNulle = Alerte();
    private readonly Button[,] _cases = new Button[8, 8];
    private readonly TextBlock[] _etiquettesColonnes = new TextBlock[8];
    private readonly TextBlock[] _etiquettesRangees = new TextBlock[8];

    /// <summary>
    /// Construit la fenêtre, branche les événements du client Go, puis s'y connecte dès que la
    /// fenêtre est ouverte.
    /// </summary>
    public MainWindow()
    {
        InitializeComponent();
        AjusterALEcran();
        Background = Palette.Fond();
        _reprendre.IsEnabled = false;
        Content = ConstruireInterface();
        DessinerPlateau();
        _client.MessageRecu += m => Dispatcher.UIThread.Post(() => Traiter(m));
        _client.Ferme += raison => Dispatcher.UIThread.Post(() =>
        {
            AfficherServeur(false, "client Go injoignable : " + raison);
            _ = ConnecterAuClientAsync();
        });
        Opened += async (_, _) =>
        {
            if (LireConfiguration()) await ConnecterAuClientAsync();
        };
    }

    /// <summary>
    /// Ramène la hauteur de la fenêtre à la zone utile de l'écran (sans la barre des tâches) :
    /// sur un petit écran, la fenêtre dépasserait sinon par le bas.
    /// </summary>
    private void AjusterALEcran()
    {
        if (Screens.Primary is not { } ecran) return;
        var hauteurUtile = ecran.WorkingArea.Height / ecran.Scaling - 40; // 40 : barre de titre et bordures
        Height = Math.Max(MinHeight, Math.Min(Height, hauteurUtile));
    }

    // -------------------------------------------------------------------------------------
    // Démarrage : configuration du client Go et WebSocket locale

    /// <summary>
    /// Lit le port de la WebSocket et le chemin du jeton local dans la configuration du client Go
    /// (le premier argument de la ligne de commande).
    /// </summary>
    private bool LireConfiguration()
    {
        var args = Environment.GetCommandLineArgs();
        if (args.Length < 2)
        {
            Journaliser("Usage : Echecs.Interface <configuration du client Go, par exemple config/client-a.json>", true);
            return false;
        }
        try
        {
            using var doc = JsonDocument.Parse(File.ReadAllText(args[1]));
            _portWs = doc.RootElement.GetProperty("port_ws").GetInt32();
            _cheminJeton = doc.RootElement.GetProperty("fichier_jeton").GetString() ?? "";
            Title = $"Échecs en réseau — {Path.GetFileNameWithoutExtension(args[1])}";
            return true;
        }
        catch (Exception e)
        {
            Journaliser("Configuration illisible : " + e.Message, true);
            return false;
        }
    }

    /// <summary>
    /// Se connecte au client Go, en réessayant toutes les 2 secondes tant qu'il ne répond pas.
    /// Le jeton local est relu à chaque essai, puisque le client Go le change à chaque démarrage.
    /// </summary>
    private async Task ConnecterAuClientAsync()
    {
        while (!_client.Ouvert)
        {
            try
            {
                var jeton = (await File.ReadAllTextAsync(_cheminJeton)).Trim();
                await _client.ConnecterAsync(_portWs, jeton);
                Journaliser("Relié au client Go.");
                return;
            }
            catch (Exception e)
            {
                AfficherServeur(false, $"client Go injoignable ({e.Message}) : nouvel essai dans 2 s");
                await Task.Delay(2000);
            }
        }
    }

    /// <summary>Envoie une demande au client Go, sans attendre la fin de l'envoi.</summary>
    private void Envoyer(object message) => _ = _client.EnvoyerAsync(message);

    // -------------------------------------------------------------------------------------
    // Construction de l'interface

    /// <summary>
    /// Construit toute l'interface : le bandeau en haut, puis trois colonnes (compte et parties,
    /// échiquier, état de la partie et journal).
    /// </summary>
    private Control ConstruireInterface()
    {
        // Colonne de gauche : compte, joueurs, nouvelle partie, parties sauvegardées.
        var inscription = Bouton("Inscription");
        inscription.Click += (_, _) => Envoyer(new { type = "inscription", mot_de_passe = _motDePasse.Text ?? "" });
        var connexion = Bouton("Connexion", "primaire");
        connexion.Click += (_, _) => Envoyer(new { type = "connexion", mot_de_passe = _motDePasse.Text ?? "" });
        _actif.Click += (_, _) => Envoyer(new { type = "statut", actif = _actif.IsChecked == true });

        var rafraichirJoueurs = Bouton("Rafraîchir");
        rafraichirJoueurs.Click += (_, _) => Envoyer(new { type = "joueurs" });
        var inviter = Bouton("Inviter", "primaire");
        inviter.Click += (_, _) =>
        {
            var i = _listeJoueurs.SelectedIndex;
            if (i >= 0 && i < _joueurs.Count) Envoyer(new { type = "inviter", adversaire = _joueurs[i].Uuid });
        };

        var accepter = Bouton("Accepter", "primaire");
        accepter.Click += (_, _) => RepondreInvitation(true);
        var refuser = Bouton("Refuser");
        refuser.Click += (_, _) => RepondreInvitation(false);
        _panneauInvitation.Child = new StackPanel { Spacing = 8, Children = { _texteInvitation, Ligne(accepter, refuser) } };

        var solitaire = Bouton("Contre Stockfish", "primaire");
        solitaire.Click += (_, _) => Envoyer(new { type = "solitaire", niveau = _niveau.SelectedItem as string ?? "moyen" });

        var rafraichirParties = Bouton("Rafraîchir");
        rafraichirParties.Click += (_, _) => Envoyer(new { type = "parties" });
        _listeParties.SelectionChanged += (_, _) => _reprendre.IsEnabled = AdversaireConnecte(_listeParties.SelectedIndex);
        _reprendre.Click += (_, _) =>
        {
            var i = _listeParties.SelectedIndex;
            if (AdversaireConnecte(i)) Envoyer(new { type = "reprendre", partie = _parties[i].GetProperty("uuid").GetString() });
        };

        var gauche = new StackPanel
        {
            Width = 330,
            Spacing = 12,
            // Marges d'au moins 12 : le ScrollViewer coupe ce qui dépasse, dont la lueur des cartes.
            Margin = new Thickness(18, 12, 18, 18),
            Children =
            {
                Carte("Compte", _motDePasse, Ligne(inscription, connexion), _utilisateur, _actif),
                Carte("Joueurs connectés", _listeJoueurs, Ligne(rafraichirJoueurs, inviter), _panneauInvitation),
                Carte("Solitaire", Ligne(_niveau, solitaire)),
                Carte("Parties sauvegardées", _listeParties, Ligne(rafraichirParties, _reprendre)),
            },
        };

        // Colonne du centre : l'échiquier, 8 × 8 boutons construits une seule fois. Leur contenu
        // suit la FEN reçue. Les coordonnées sont à gauche et en dessous.
        var plateau = new UniformGrid { Rows = 8, Columns = 8, Width = 8 * TailleCase, Height = 8 * TailleCase };
        for (var r = 0; r < 8; r++)
        for (var c = 0; c < 8; c++)
        {
            var (ligne, colonne) = (r, c);
            var b = new Button
            {
                Classes = { "case" },
                HorizontalAlignment = HorizontalAlignment.Stretch,
                VerticalAlignment = VerticalAlignment.Stretch,
            };
            b.Click += async (_, _) => await CliquerCase(NomCase(ligne, colonne));
            _cases[r, c] = b;
            plateau.Children.Add(b);
        }
        var cadre = new Border
        {
            Child = plateau,
            BorderThickness = new Thickness(2),
            BorderBrush = Palette.Degrade("#00E5FF", "#FF3FD8"),
            BoxShadow = Palette.Lueur(Palette.Cyan, 30),
        };
        var rangees = new UniformGrid { Rows = 8, Height = 8 * TailleCase, Margin = new Thickness(0, 2, 8, 2) };
        var colonnes = new UniformGrid { Columns = 8, Width = 8 * TailleCase, Margin = new Thickness(2, 6, 2, 0) };
        for (var i = 0; i < 8; i++)
        {
            rangees.Children.Add(_etiquettesRangees[i] = Coordonnee());
            colonnes.Children.Add(_etiquettesColonnes[i] = Coordonnee());
        }
        var echiquier = new Grid
        {
            ColumnDefinitions = new ColumnDefinitions("Auto,Auto"),
            RowDefinitions = new RowDefinitions("Auto,Auto"),
            Margin = new Thickness(6, 12, 6, 18),
            VerticalAlignment = VerticalAlignment.Top,
        };
        Grid.SetColumn(cadre, 1);
        Grid.SetRow(colonnes, 1);
        Grid.SetColumn(colonnes, 1);
        echiquier.Children.Add(rangees);
        echiquier.Children.Add(cadre);
        echiquier.Children.Add(colonnes);

        // Colonne de droite : état de la partie, actions, proposition de nulle, journal.
        var nulle = Bouton("Proposer la nulle");
        nulle.Click += (_, _) => { if (_partie != null) Envoyer(new { type = "nulle", partie = _partie, choix = "proposer" }); };
        var sauvegarder = Bouton("Sauvegarder et quitter");
        sauvegarder.Click += (_, _) => { if (_partie != null) Envoyer(new { type = "sauvegarder", partie = _partie }); };
        var abandonner = Bouton("Abandonner", "danger");
        abandonner.Click += (_, _) => { if (_partie != null) Envoyer(new { type = "abandonner", partie = _partie }); };
        var actions = new StackPanel { Spacing = 8, Children = { nulle, sauvegarder, abandonner } };
        foreach (var b in actions.Children.OfType<Button>()) b.HorizontalAlignment = HorizontalAlignment.Stretch;

        var accepterNulle = Bouton("Accepter la nulle", "primaire");
        accepterNulle.Click += (_, _) => RepondreNulle("accepter");
        var refuserNulle = Bouton("Refuser");
        refuserNulle.Click += (_, _) => RepondreNulle("refuser");
        _panneauNulle.Child = new StackPanel
        {
            Spacing = 8,
            Children =
            {
                new TextBlock { Text = "Votre adversaire propose la nulle.", Foreground = Palette.Texte, TextWrapping = TextWrapping.Wrap },
                Ligne(accepterNulle, refuserNulle),
            },
        };

        var droite = new StackPanel
        {
            Spacing = 12,
            Margin = new Thickness(12, 12, 18, 18),
            Children = { Carte("Partie", _infoPartie), Carte("Actions", actions), _panneauNulle, Carte("Journal", _journal) },
        };

        // Barres de défilement toujours visibles : on voit qu'il reste du contenu plus bas.
        var corps = new Grid { ColumnDefinitions = new ColumnDefinitions("Auto,Auto,*") };
        var defilementGauche = new ScrollViewer { Content = gauche, AllowAutoHide = false };
        var defilementDroite = new ScrollViewer { Content = droite, AllowAutoHide = false };
        Grid.SetColumn(echiquier, 1);
        Grid.SetColumn(defilementDroite, 2);
        corps.Children.Add(defilementGauche);
        corps.Children.Add(echiquier);
        corps.Children.Add(defilementDroite);

        var racine = new DockPanel();
        var bandeau = Bandeau();
        DockPanel.SetDock(bandeau, Dock.Top);
        racine.Children.Add(bandeau);
        racine.Children.Add(corps);

        AfficherServeur(false, "connexion au client Go...");
        _infoPartie.Text = "Aucune partie en cours.";
        return racine;
    }

    /// <summary>Le bandeau du haut : le titre à gauche, l'état du serveur à droite.</summary>
    private Control Bandeau()
    {
        var titre = new TextBlock
        {
            Text = "ÉCHECS EN RÉSEAU",
            FontFamily = PoliceMono,
            FontSize = 22,
            FontWeight = FontWeight.Bold,
            LetterSpacing = 4,
            Foreground = Palette.Degrade("#00E5FF", "#FF3FD8"),
            Effect = Palette.Halo(Palette.Cyan, 16),
        };
        var sousTitre = new TextBlock
        {
            Text = "UDP CHIFFRÉ · STOCKFISH · KUBERNETES",
            FontFamily = PoliceMono,
            FontSize = 11,
            LetterSpacing = 2,
            Foreground = Palette.TexteDiscret,
        };
        _pastilleServeur.Child = _etatServeur;

        var contenu = new DockPanel { Margin = new Thickness(18, 14) };
        DockPanel.SetDock(_pastilleServeur, Dock.Right);
        contenu.Children.Add(_pastilleServeur);
        contenu.Children.Add(new StackPanel { Spacing = 2, Children = { titre, sousTitre } });

        return new Border
        {
            Child = contenu,
            Margin = new Thickness(0, 0, 0, 4),
            BorderThickness = new Thickness(0, 0, 0, 1),
            BorderBrush = Palette.Degrade("#00E5FF", "#FF3FD8"),
            Background = Palette.Pinceau("#080E1C"),
        };
    }

    /// <summary>Un panneau à coins arrondis, avec un titre en majuscules au-dessus du contenu.</summary>
    private static Border Carte(string titre, params Control[] contenu)
    {
        var pile = new StackPanel { Spacing = 10 };
        pile.Children.Add(new TextBlock
        {
            Text = titre.ToUpperInvariant(),
            FontFamily = PoliceMono,
            FontSize = 12,
            FontWeight = FontWeight.Bold,
            LetterSpacing = 2,
            Foreground = new SolidColorBrush(Palette.Cyan),
        });
        foreach (var c in contenu) pile.Children.Add(c);
        return new Border
        {
            Child = pile,
            Padding = new Thickness(14),
            CornerRadius = new CornerRadius(10),
            Background = Palette.Panneau,
            BorderBrush = Palette.BordPanneau,
            BorderThickness = new Thickness(1),
            BoxShadow = Palette.Lueur(Palette.Cyan, 12),
        };
    }

    /// <summary>Un encadré magenta pour ce qui demande une réponse (invitation, nulle). Caché au départ.</summary>
    private static Border Alerte() => new()
    {
        IsVisible = false,
        Padding = new Thickness(12),
        CornerRadius = new CornerRadius(8),
        Background = Palette.Pinceau("#1E0F2E"),
        BorderBrush = new SolidColorBrush(Palette.Magenta),
        BorderThickness = new Thickness(1),
        BoxShadow = Palette.Lueur(Palette.Magenta, 16),
    };

    /// <summary>Un bouton, avec une classe de style facultative (« primaire » ou « danger »).</summary>
    private static Button Bouton(string texte, string? classe = null)
    {
        var b = new Button { Content = texte };
        if (classe != null) b.Classes.Add(classe);
        return b;
    }

    /// <summary>Des contrôles placés côte à côte, qui passent à la ligne s'il manque de place.</summary>
    private static WrapPanel Ligne(params Control[] controles)
    {
        var p = new WrapPanel { ItemSpacing = 8, LineSpacing = 8 };
        foreach (var c in controles) p.Children.Add(c);
        return p;
    }

    /// <summary>Une étiquette de coordonnée (a à h, 1 à 8) au bord de l'échiquier.</summary>
    private static TextBlock Coordonnee() => new()
    {
        FontFamily = PoliceMono,
        FontSize = 12,
        Foreground = Palette.TexteDiscret,
        HorizontalAlignment = HorizontalAlignment.Center,
        VerticalAlignment = VerticalAlignment.Center,
    };

    // -------------------------------------------------------------------------------------
    // Plateau : construit à partir de la FEN, sans aucune règle du jeu

    /// <summary>Nom de la case affichée en (ligne, colonne). Le plateau est retourné pour les noirs.</summary>
    private string NomCase(int ligne, int colonne)
    {
        var blancs = _maCouleur != "noirs";
        var fichier = blancs ? colonne : 7 - colonne;
        var rangee = blancs ? 8 - ligne : ligne + 1;
        return $"{(char)('a' + fichier)}{rangee}";
    }

    /// <summary>Les pièces du premier champ de la FEN, rangées par case.</summary>
    private static Dictionary<string, char> PiecesDe(string fen)
    {
        var pieces = new Dictionary<string, char>();
        var placement = fen.Split(' ')[0].Split('/');
        for (var i = 0; i < placement.Length && i < 8; i++)
        {
            var colonne = 0;
            foreach (var ch in placement[i])
            {
                if (char.IsDigit(ch)) { colonne += ch - '0'; continue; }
                pieces[$"{(char)('a' + colonne)}{8 - i}"] = ch;
                colonne++;
            }
        }
        return pieces;
    }

    /// <summary>
    /// Redessine les 64 cases : couleur de fond (case choisie, dernier coup, claire ou foncée),
    /// pièce, et marqueur sur les cases où la pièce choisie peut aller.
    /// </summary>
    private void DessinerPlateau()
    {
        var pieces = _fen == "" ? new Dictionary<string, char>() : PiecesDe(_fen);
        var depart = _dernierCoup.Length >= 4 ? _dernierCoup[..2] : "";
        var arrivee = _dernierCoup.Length >= 4 ? _dernierCoup[2..4] : "";
        for (var r = 0; r < 8; r++)
        for (var c = 0; c < 8; c++)
        {
            var nom = NomCase(r, c);
            var foncee = (nom[0] - 'a' + 1 + (nom[1] - '0')) % 2 == 0;
            var b = _cases[r, c];
            b.Background = nom == _caseChoisie ? Palette.CaseChoisie
                : nom == depart || nom == arrivee ? Palette.CaseDernierCoup
                : foncee ? Palette.CaseFoncee : Palette.CaseClaire;

            var contenu = new Grid();
            var occupee = pieces.TryGetValue(nom, out var piece);
            if (occupee) contenu.Children.Add(Glyphe(piece));
            if (_cibles.Contains(nom)) contenu.Children.Add(Marqueur(occupee));
            b.Content = contenu;
            ToolTip.SetTip(b, nom);
        }
        for (var i = 0; i < 8; i++)
        {
            _etiquettesColonnes[i].Text = NomCase(7, i)[0].ToString();
            _etiquettesRangees[i].Text = NomCase(i, 0)[1].ToString();
        }
    }

    /// <summary>Le symbole d'une pièce : blanc avec un halo cyan, ou magenta pour les noirs.</summary>
    private static TextBlock Glyphe(char piece)
    {
        var blanche = char.IsUpper(piece);
        return new TextBlock
        {
            Text = Glyphes[char.ToUpperInvariant(piece)],
            FontFamily = PoliceEchecs,
            FontSize = 42,
            HorizontalAlignment = HorizontalAlignment.Center,
            VerticalAlignment = VerticalAlignment.Center,
            Foreground = blanche ? Palette.PieceBlanche : Palette.PieceNoire,
            Effect = Palette.Halo(blanche ? Palette.Cyan : Palette.Magenta, 12),
        };
    }

    /// <summary>
    /// Le marqueur d'une case où la pièce choisie peut aller : un point sur une case vide,
    /// un anneau sur une pièce à prendre.
    /// </summary>
    private static Ellipse Marqueur(bool prise)
    {
        var cyan = new SolidColorBrush(Palette.Cyan);
        return prise
            ? new Ellipse { Width = TailleCase - 8, Height = TailleCase - 8, Stroke = cyan, StrokeThickness = 3, Effect = Palette.Halo(Palette.Cyan, 8) }
            : new Ellipse { Width = 16, Height = 16, Fill = cyan, Effect = Palette.Halo(Palette.Cyan, 10) };
    }

    /// <summary>Indique si la pièce appartient au joueur (majuscule : blancs, minuscule : noirs).</summary>
    private bool EstAMoi(char piece) => _maCouleur == "noirs" ? char.IsLower(piece) : char.IsUpper(piece);

    /// <summary>
    /// Clic sur une case. Premier clic sur une de ses pièces : on demande ses coups possibles au
    /// serveur. Deuxième clic sur une case allumée : on joue le coup (avec la pièce choisie, en
    /// cas de promotion). Tout autre clic efface le choix.
    /// </summary>
    private async Task CliquerCase(string nom)
    {
        if (_partie == null || _fen == "") return;
        var pieces = PiecesDe(_fen);

        if (_caseChoisie != null && _cibles.Contains(nom))
        {
            var coup = _caseChoisie + nom;
            // Un pion qui arrive sur la dernière rangée : on demande la pièce de promotion.
            if (pieces.TryGetValue(_caseChoisie, out var piece) && char.ToLower(piece) == 'p' && (nom[1] == '8' || nom[1] == '1'))
            {
                var choix = await new FenetrePromotion(char.IsUpper(piece)).ShowDialog<string?>(this);
                if (choix == null) { EffacerChoix(); return; }
                coup += choix;
            }
            Envoyer(new { type = "jouer", partie = _partie, coup });
            EffacerChoix();
            return;
        }

        if (pieces.TryGetValue(nom, out var p2) && EstAMoi(p2))
        {
            _caseChoisie = nom;
            _cibles.Clear();
            DessinerPlateau();
            Envoyer(new { type = "coups_possibles", partie = _partie, @case = nom });
            return;
        }
        EffacerChoix();
    }

    /// <summary>Oublie la pièce choisie et ses cases cibles, puis redessine le plateau.</summary>
    private void EffacerChoix()
    {
        _caseChoisie = null;
        _cibles.Clear();
        DessinerPlateau();
    }

    /// <summary>Affiche la couleur du joueur, qui a le trait, et le dernier événement s'il y en a un.</summary>
    private void AfficherPartie(string? evenement = null)
    {
        if (_partie == null) return;
        var champs = _fen.Split(' ');
        var trait = champs.Length > 1 && champs[1] == "b" ? "noirs" : "blancs";
        var aMoi = trait == _maCouleur ? "à vous de jouer" : "à l'adversaire";
        _infoPartie.Text = $"Vous : {_maCouleur}\nTrait : {trait} ({aMoi})" + (evenement == null ? "" : "\n" + evenement);
    }

    // -------------------------------------------------------------------------------------
    // Messages du client Go

    /// <summary>Traite un message JSON reçu du client Go, selon son type.</summary>
    private void Traiter(JsonElement m)
    {
        var type = Texte(m, "type");
        switch (type)
        {
            case "serveur":
                AfficherServeur(m.GetProperty("connecte").GetBoolean(), null);
                break;

            case "resultat":
                TraiterResultat(m);
                break;

            case "joueurs":
                _joueurs.Clear();
                foreach (var j in m.GetProperty("joueurs").EnumerateArray())
                    _joueurs.Add((Texte(j, "uuid"), Texte(j, "utilisateur")));
                _listeJoueurs.ItemsSource = _joueurs.Select(j => j.Nom).ToList();
                break;

            case "parties":
                _parties.Clear();
                _parties.AddRange(m.GetProperty("parties").EnumerateArray());
                _listeParties.ItemsSource = _parties.Select(p =>
                    $"{Texte(p, "adversaire")} ({Texte(p, "mode")}, {Texte(p, "couleur")}){(p.GetProperty("adversaire_connecte").GetBoolean() ? "" : " — hors ligne")}").ToList();
                _reprendre.IsEnabled = false;
                break;

            case "invitation":
                _invitation = Texte(m, "partie");
                _texteInvitation.Text = $"Invitation de {Texte(m.GetProperty("adversaire"), "utilisateur")}.";
                _panneauInvitation.IsVisible = true;
                break;

            case "debut":
                _partie = Texte(m, "partie");
                _maCouleur = Texte(m, "couleur");
                _fen = Texte(m, "position");
                _dernierCoup = "";
                _panneauInvitation.IsVisible = false;
                _panneauNulle.IsVisible = false;
                EffacerChoix();
                AfficherPartie("La partie commence.");
                break;

            case "coup":
                _fen = Texte(m, "position");
                _dernierCoup = Texte(m, "coup");
                EffacerChoix();
                var etat = Texte(m, "etat");
                AfficherPartie($"Dernier coup ({Texte(m, "joueur")}) : {_dernierCoup}{(etat == "echec" ? " — échec!" : "")}");
                break;

            case "coups_possibles":
                _cibles = m.GetProperty("coups").EnumerateArray().Select(c => c.GetString()![2..4]).ToHashSet();
                DessinerPlateau();
                break;

            case "nulle_proposee":
                _panneauNulle.IsVisible = true;
                break;

            case "fin":
                _infoPartie.Text = $"Partie terminée : {Texte(m, "etat")}.";
                _partie = null;
                _panneauNulle.IsVisible = false;
                EffacerChoix();
                break;

            case "suspendue":
                _infoPartie.Text = "Partie suspendue : elle paraît dans les parties sauvegardées.";
                _partie = null;
                _panneauNulle.IsVisible = false;
                EffacerChoix();
                Envoyer(new { type = "parties" });
                break;
        }
    }

    /// <summary>
    /// Traite la réponse à une demande : on l'écrit au journal, puis on réagit aux cas
    /// particuliers (coup refusé, inscription, connexion).
    /// </summary>
    private void TraiterResultat(JsonElement m)
    {
        var demande = Texte(m, "demande");
        var succes = m.GetProperty("succes").GetBoolean();
        var code = m.GetProperty("code").GetInt32();
        var texte = Texte(m, "message");
        Journaliser(succes ? $"{demande} : {texte}" : $"{demande} refusé (code {code}) : {texte}", !succes);

        if (!succes && demande == "jouer")
        {
            EffacerChoix(); // la pièce reste à sa case de départ
            return;
        }
        if (succes && demande == "inscription")
        {
            _utilisateur.Text = $"Votre nom d'utilisateur : {texte}. Retenez seulement votre mot de passe.";
            _utilisateur.IsVisible = true;
        }
        if (succes && demande == "connexion")
        {
            _utilisateur.Text = $"Connecté : {texte}";
            _utilisateur.IsVisible = true;
            Envoyer(new { type = "joueurs" });
            Envoyer(new { type = "parties" });
        }
    }

    /// <summary>Met à jour la pastille d'état du serveur, et écrit le détail au journal s'il y en a un.</summary>
    private void AfficherServeur(bool connecte, string? detail)
    {
        var couleur = connecte ? Palette.Vert : Palette.Rouge;
        _etatServeur.Text = connecte ? "● SERVEUR CONNECTÉ" : "○ SERVEUR NON CONNECTÉ";
        _etatServeur.Foreground = new SolidColorBrush(couleur);
        _pastilleServeur.BorderBrush = new SolidColorBrush(couleur);
        _pastilleServeur.BoxShadow = Palette.Lueur(couleur, 14);
        if (detail != null) Journaliser(detail, !connecte);
    }

    /// <summary>
    /// Ajoute une ligne horodatée au journal; seules les 8 dernières restent. Un message identique
    /// au précédent (par exemple les essais de reconnexion) n'est pas répété.
    /// </summary>
    private void Journaliser(string texte, bool erreur = false)
    {
        if (texte == _derniereEntree) return;
        _derniereEntree = texte;
        _lignesJournal.Enqueue($"{DateTime.Now:HH:mm:ss} {(erreur ? "!" : ">")} {texte}");
        while (_lignesJournal.Count > 8) _lignesJournal.Dequeue();
        _journal.Text = string.Join("\n", _lignesJournal);
    }

    /// <summary>Indique si la partie sauvegardée à la position i peut être reprise maintenant.</summary>
    private bool AdversaireConnecte(int i) =>
        i >= 0 && i < _parties.Count && _parties[i].GetProperty("adversaire_connecte").GetBoolean();

    /// <summary>Répond à l'invitation reçue, puis cache l'encadré.</summary>
    private void RepondreInvitation(bool accepte)
    {
        if (_invitation == null) return;
        Envoyer(new { type = "repondre", partie = _invitation, accepte });
        _invitation = null;
        _panneauInvitation.IsVisible = false;
    }

    /// <summary>Accepte ou refuse la nulle proposée par l'adversaire, puis cache l'encadré.</summary>
    private void RepondreNulle(string choix)
    {
        if (_partie != null) Envoyer(new { type = "nulle", partie = _partie, choix });
        _panneauNulle.IsVisible = false;
    }

    /// <summary>Lit une propriété texte d'un message JSON (chaîne vide si elle est absente).</summary>
    private static string Texte(JsonElement e, string nom) =>
        e.TryGetProperty(nom, out var v) && v.ValueKind == JsonValueKind.String ? v.GetString() ?? "" : "";
}
