// websocket.go — WebSocket locale entre le client Go et l'interface.
//
// @author Bibiane Gagné-Caron
// @date   2026-12-18
// @cours  420-M54, TP2

package client

import (
	"crypto/subtle"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// WebSocket locale (cours 21) : ws://127.0.0.1:<port>/ws, sans chiffrement, puisque rien ne
// quitte le poste. Elle est protégée par :
//   - l'écoute sur 127.0.0.1 seulement (jamais :<port> ni 0.0.0.0) : injoignable du réseau;
//   - le jeton local, que seul l'utilisateur peut lire (fichier 0o600);
//   - CheckOrigin, contre une page web qui essaierait de s'y connecter.

const (
	attentePong   = 60 * time.Second // sans pong pendant ce temps, l'interface est considérée partie
	periodePingWS = 30 * time.Second
	delaiJeton    = 5 * time.Second
)

// ServeurWS est la WebSocket locale. Une seule interface y est active à la fois.
type ServeurWS struct {
	pont     *Pont
	jeton    string
	origines []string
	upgrader websocket.Upgrader

	mu       sync.Mutex
	actuelle *connexionUI
}

// connexionUI est une interface connectée. Une seule goroutine écrit sur la connexion
// (ecrire), alimentée par le channel sortie.
type connexionUI struct {
	conn   *websocket.Conn
	sortie chan []byte
	fin    chan struct{}
	uneFin sync.Once
}

// NouveauServeurWS prépare la WebSocket locale.
func NouveauServeurWS(pont *Pont, jeton string, origines []string) *ServeurWS {
	w := &ServeurWS{pont: pont, jeton: jeton, origines: origines}
	w.upgrader = websocket.Upgrader{
		// Jamais « return true » sans condition : un client natif (Avalonia) n'envoie pas
		// d'en-tête Origin, et le jeton local le protège. Si un en-tête Origin est présent
		// (un navigateur), il doit faire partie des origines autorisées.
		CheckOrigin: func(r *http.Request) bool {
			origine := r.Header.Get("Origin")
			return origine == "" || slices.Contains(w.origines, origine)
		},
	}
	return w
}

// Ecouter ouvre http://127.0.0.1:<port>/ws.
func (w *ServeurWS) Ecouter(port int) (*http.Server, error) {
	mux := http.NewServeMux()
	mux.HandleFunc("/ws", w.gerer)
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	ecoute, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}
	go func() { _ = srv.Serve(ecoute) }()
	return srv, nil
}

// Envoyer met un message dans la file de l'interface active. Sans interface, ou si elle ne
// suit pas, le message est perdu : la partie, elle, continue sur le serveur.
func (w *ServeurWS) Envoyer(v any) {
	donnees, err := json.Marshal(v)
	if err != nil {
		return
	}
	w.mu.Lock()
	c := w.actuelle
	w.mu.Unlock()
	if c == nil {
		return
	}
	select {
	case c.sortie <- donnees:
	case <-c.fin:
	default:
		log.Printf("interface trop lente : message perdu")
	}
}

// gerer accepte une interface : vérification du jeton local, remplacement de l'interface
// précédente, puis lecture des demandes jusqu'à la déconnexion.
func (w *ServeurWS) gerer(rw http.ResponseWriter, r *http.Request) {
	conn, err := w.upgrader.Upgrade(rw, r, nil) // CheckOrigin refusé : réponse 403
	if err != nil {
		return
	}
	conn.SetReadLimit(64 * 1024)

	// Le premier message doit être le jeton local, comparé en temps constant.
	_ = conn.SetReadDeadline(time.Now().Add(delaiJeton))
	_, brut, err := conn.ReadMessage()
	var premier Demande
	if err != nil || json.Unmarshal(brut, &premier) != nil || premier.Type != "jeton" ||
		subtle.ConstantTimeCompare([]byte(premier.Valeur), []byte(w.jeton)) != 1 {
		_ = conn.WriteControl(websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "jeton invalide"), // code 1008
			time.Now().Add(time.Second))
		conn.Close()
		return
	}

	c := &connexionUI{conn: conn, sortie: make(chan []byte, 64), fin: make(chan struct{})}
	w.mu.Lock()
	ancienne := w.actuelle
	w.actuelle = c
	w.mu.Unlock()
	if ancienne != nil {
		ancienne.fermer() // une nouvelle interface remplace l'ancienne
	}
	go c.ecrire()
	w.Envoyer(msgServeur{Type: "serveur", Connecte: w.pont.ConnecteAuServeur()})

	// Délai de lecture renouvelé à chaque pong : une interface disparue est détectée.
	_ = conn.SetReadDeadline(time.Now().Add(attentePong))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(attentePong))
	})
	for {
		_, brut, err := conn.ReadMessage()
		if err != nil {
			break
		}
		var d Demande
		if err := json.Unmarshal(brut, &d); err != nil || d.Type == "" {
			w.Envoyer(msgResultat{Type: "resultat", Demande: "", Succes: false, Code: CodeDonneeInvalide, Message: "JSON invalide"})
			continue
		}
		w.pont.Soumettre(d)
	}

	// L'interface est partie : on libère ses ressources. La session avec le serveur et la
	// partie en cours, elles, continuent (elles appartiennent au Pont).
	w.mu.Lock()
	if w.actuelle == c {
		w.actuelle = nil
	}
	w.mu.Unlock()
	c.fermer()
}

// ecrire est la seule goroutine qui écrit sur la connexion (messages et pings).
func (c *connexionUI) ecrire() {
	ping := time.NewTicker(periodePingWS)
	defer ping.Stop()
	for {
		select {
		case donnees := <-c.sortie:
			_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := c.conn.WriteMessage(websocket.TextMessage, donnees); err != nil {
				c.fermer()
				return
			}
		case <-ping.C:
			if err := c.conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)); err != nil {
				c.fermer()
				return
			}
		case <-c.fin:
			return
		}
	}
}

// fermer ferme la connexion une seule fois, même si plusieurs goroutines l'appellent.
func (c *connexionUI) fermer() {
	c.uneFin.Do(func() {
		close(c.fin)
		c.conn.Close()
	})
}
