// ClientGo.cs — Connexion WebSocket au client Go.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

using System;
using System.IO;
using System.Net.WebSockets;
using System.Text.Json;
using System.Threading;
using System.Threading.Tasks;

namespace Echecs.Interface;

/// <summary>
/// La WebSocket locale vers le client Go (ws://127.0.0.1:port/ws). L'interface ne parle qu'à
/// elle : jamais au serveur. Les pings du client Go reçoivent automatiquement leur pong
/// (ClientWebSocket s'en charge).
/// </summary>
public sealed class ClientGo
{
    private ClientWebSocket _ws = new();
    private readonly SemaphoreSlim _envoi = new(1, 1); // un seul envoi à la fois

    /// <summary>Un message JSON reçu du client Go (sur un fil d'arrière-plan).</summary>
    public event Action<JsonElement>? MessageRecu;

    /// <summary>La connexion est fermée (raison).</summary>
    public event Action<string>? Ferme;

    /// <summary>Indique si la WebSocket est ouverte.</summary>
    public bool Ouvert => _ws.State == WebSocketState.Open;

    /// <summary>Se connecte, puis envoie le jeton local en premier message.</summary>
    public async Task ConnecterAsync(int port, string jeton)
    {
        _ws.Dispose();
        _ws = new ClientWebSocket();
        await _ws.ConnectAsync(new Uri($"ws://127.0.0.1:{port}/ws"), CancellationToken.None);
        await EnvoyerAsync(new { type = "jeton", valeur = jeton });
        _ = Task.Run(BoucleReceptionAsync);
    }

    /// <summary>Envoie un objet en JSON (par exemple new { type = "joueurs" }).</summary>
    public async Task EnvoyerAsync(object message)
    {
        if (_ws.State != WebSocketState.Open) return;
        var octets = JsonSerializer.SerializeToUtf8Bytes(message);
        await _envoi.WaitAsync();
        try
        {
            await _ws.SendAsync(octets, WebSocketMessageType.Text, true, CancellationToken.None);
        }
        finally
        {
            _envoi.Release();
        }
    }

    /// <summary>
    /// Lit les messages tant que la WebSocket est ouverte. Un message peut arriver en plusieurs
    /// morceaux : on les accumule jusqu'au dernier avant de le décoder.
    /// </summary>
    private async Task BoucleReceptionAsync()
    {
        var tampon = new byte[64 * 1024];
        using var message = new MemoryStream();
        try
        {
            while (_ws.State == WebSocketState.Open)
            {
                var r = await _ws.ReceiveAsync(tampon, CancellationToken.None);
                if (r.MessageType == WebSocketMessageType.Close)
                {
                    Ferme?.Invoke($"fermée par le client Go ({_ws.CloseStatus} {_ws.CloseStatusDescription})");
                    return;
                }
                message.Write(tampon, 0, r.Count);
                if (!r.EndOfMessage) continue;
                using var doc = JsonDocument.Parse(message.ToArray());
                message.SetLength(0);
                MessageRecu?.Invoke(doc.RootElement.Clone());
            }
        }
        catch (Exception e)
        {
            Ferme?.Invoke(e.Message);
        }
    }
}
