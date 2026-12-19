// Program.cs — Point d'entrée de l'interface.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

using Avalonia;
using System;

namespace Echecs.Interface;

class Program
{
    /// <summary>
    /// Démarre l'application. Rien d'Avalonia ne doit être utilisé avant cet appel : le cadriciel
    /// n'est pas encore initialisé.
    /// </summary>
    [STAThread]
    public static void Main(string[] args) => BuildAvaloniaApp()
        .StartWithClassicDesktopLifetime(args);

    /// <summary>Configuration d'Avalonia (aussi utilisée par le concepteur visuel).</summary>
    public static AppBuilder BuildAvaloniaApp()
        => AppBuilder.Configure<App>()
            .UsePlatformDetect()
#if DEBUG
            .WithDeveloperTools()
#endif
            .WithInterFont()
            .LogToTrace();
}
