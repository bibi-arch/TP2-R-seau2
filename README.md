# TP2 — Jeu d'échecs en réseau

Énoncé : [`../TP/2.md`](../TP/2.md)

Le projet compte trois morceaux :

- un **serveur Go**, qui parle UDP chiffré avec les clients, offre une API HTTPS pour les comptes
  et fait respecter les règles avec Stockfish. Il roule en plusieurs pods sur Kubernetes;
- un **client Go**, qui sert de pont : il parle au serveur d'un côté, et à l'interface de l'autre
  par une WebSocket locale;
- une **interface Avalonia**, volontairement mince : elle affiche ce que le client lui envoie et
  ne connaît aucune règle du jeu.

## Organisation du code

```
TP2/
├── go.mod                  un seul module Go pour le serveur, le client et le générateur de charge
├── Dockerfile              image du serveur (deux étapes, avec Stockfish)
├── cmd/
│   ├── serveur/            démarrage du serveur; config.go lit les variables d'environnement
│   ├── client/             démarrage du client Go (reçoit le chemin de sa configuration)
│   └── charge/             générateur de charge pour le HPA
├── internal/
│   ├── protocole/          ce que le client et le serveur partagent : constantes, TLV, chiffrement, poignée de main
│   ├── jeu/                pilote Stockfish, lecture des FEN, fins de partie, matériel insuffisant
│   ├── stockage/           MariaDB : comptes, parties, joueurs connectés, jetons révoqués
│   ├── jeton/              création et validation des JWT (utilisé par l'API et par l'UDP)
│   ├── api/                routes HTTP, middleware JWT, limitation des essais, sondes
│   ├── serveur/            partie UDP du serveur : sessions, numéros de séquence, parties, relais
│   └── client/             client Go : configuration, API, session UDP, WebSocket, traduction JSON
├── interface/Echecs.Interface/   interface Avalonia (C#, .NET 10)
├── k8s/                    manifestes, numérotés dans l'ordre où on les applique
├── scripts/                clés, base et serveur de développement, Secrets, prérequis du cluster
├── docs/captures/          captures d'écran de ce README
└── config/                 configurations des clients (créées par scripts/config-client.sh)
```

## Avant de commencer

Il faut Go 1.27, Docker Desktop avec Kubernetes (type Kubeadm), kubectl, OpenSSL et .NET 10. Pour
faire tourner le serveur hors du cluster, il faut aussi Stockfish (`winget install Stockfish.Stockfish`
sous Windows).

Les scripts sont écrits en bash. Sous Windows, il faut les lancer dans **Git Bash**. Dans
PowerShell, `bash` lance celui de WSL, qui n'a ni `go` ni `kubectl`, et la syntaxe
`VARIABLE=1 commande` n'y existe pas. Si on tient à PowerShell, l'équivalent est :

```powershell
$env:FORCER = "1"; & "C:\Program Files\Git\bin\bash.exe" scripts/config-client.sh a 9101 443
```

Une seule fois, on génère les clés, le certificat et les secrets. Tout va dans `cles/`, que git ignore :

```bash
bash scripts/generer-cles.sh
```

## Lancer en développement (hors du cluster)

Chaque commande longue va dans son propre terminal :

```bash
bash scripts/bd-dev.sh                       # MariaDB dans Docker, sur 127.0.0.1:3306
bash scripts/serveur-dev.sh                  # API HTTPS sur 8443, UDP sur 8081, relais sur 9000
bash scripts/config-client.sh a 9101         # configuration du joueur A
bash scripts/config-client.sh b 9102         # configuration du joueur B
go run ./cmd/client config/client-a.json     # client Go de A
go run ./cmd/client config/client-b.json     # client Go de B
dotnet run --project interface/Echecs.Interface -- config/client-a.json
dotnet run --project interface/Echecs.Interface -- config/client-b.json
```

L'interface trouve dans la configuration du client Go le port de la WebSocket et le fichier du
jeton local : on lui donne donc le même fichier qu'au client.

### Tests

```bash
go test ./...
```

Les tests qui utilisent Stockfish sont sautés s'il n'est pas dans le `PATH` (on peut aussi donner
son chemin dans la variable `STOCKFISH`). Le test de la base a besoin d'un vrai MariaDB :

```bash
STOCKAGE_DSN="echecs:$(cat cles/BD_MOT_DE_PASSE)@tcp(127.0.0.1:3306)/echecs?parseTime=true&clientFoundRows=true" go test ./internal/stockage/
```

## Lancer dans le cluster

Il faut d'abord arrêter le serveur de développement, puisque le LoadBalancer prend le port 8081.

```bash
bash scripts/prerequis-k8s.sh                # une seule fois : Envoy Gateway v1.10.0 et metrics-server
docker build -t echecs-serveur:1.0.0 .       # Docker Desktop partage ses images avec le cluster
bash scripts/secrets-k8s.sh                  # namespace echecs et Secrets
kubectl apply -f k8s/
kubectl get pods,svc,gateway,hpa -n echecs
```

Les clients passent alors par la Gateway (HTTPS 443) et par le LoadBalancer UDP (8081). On
recrée leurs configurations avec le port 443 :

```bash
FORCER=1 bash scripts/config-client.sh a 9101 443
FORCER=1 bash scripts/config-client.sh b 9102 443
```

Pour tout enlever : `kubectl delete namespace echecs`. Attention, le volume de la base part avec
le namespace : les comptes et les parties sont perdus, et il faut se réinscrire après un nouveau
déploiement.

## Jouer une partie

1. Dans chaque interface, taper un mot de passe (10 caractères ou plus), puis cliquer sur
   **Inscription**. Le serveur génère le nom d'utilisateur, et le client l'enregistre dans sa
   configuration : il ne reste qu'à retenir le mot de passe.
2. Cliquer sur **Connexion**. La pastille en haut à droite passe à « serveur connecté ».
3. Pour jouer contre Stockfish : choisir un niveau, puis **Contre Stockfish**.
4. Pour jouer à deux : dans l'interface de A, **Rafraîchir** la liste des joueurs, choisir B, puis
   **Inviter**. B voit l'invitation et clique sur **Accepter**.
5. Pour jouer un coup : cliquer sur une de ses pièces. Les cases où elle peut aller s'allument (les
   coups viennent du serveur). Un second clic sur une de ces cases joue le coup.

Le journal, à droite, affiche la réponse à chaque demande, avec le code d'erreur s'il y a un refus.

### Captures d'écran

Une partie entre deux joueurs, dans le cluster. Chez les blancs, le cavalier f3 est choisi : les
points montrent les cases où il peut aller, et l'anneau montre la prise en e5. Le dernier coup des
noirs (de f8 à c5) est surligné.

![Partie en cours, vue des blancs](docs/captures/partie-blancs.png)

La même partie chez les noirs : l'échiquier est retourné.

![Partie en cours, vue des noirs](docs/captures/partie-noirs.png)

L'invitation, telle que le joueur invité la reçoit, avant de l'accepter ou de la refuser.

![Invitation reçue](docs/captures/invitation.png)

## Création des Secrets

Aucun secret n'est écrit dans un manifeste ni dans l'image : tout vient de `cles/`.
`scripts/secrets-k8s.sh` lance ces commandes :

```bash
kubectl create secret generic serveur-secrets -n echecs \
  --from-file=JWT_SECRET=cles/JWT_SECRET \
  --from-file=JWT_REFRESH_SECRET=cles/JWT_REFRESH_SECRET \
  --from-file=RELAIS_SECRET=cles/RELAIS_SECRET \
  --from-file=BD_MOT_DE_PASSE=cles/BD_MOT_DE_PASSE \
  --from-file=CLE_PRIVEE=cles/serveur.key
kubectl create secret generic mariadb-secret -n echecs \
  --from-file=BD_MOT_DE_PASSE=cles/BD_MOT_DE_PASSE \
  --from-file=BD_ROOT_MOT_DE_PASSE=cles/BD_ROOT_MOT_DE_PASSE
kubectl create secret tls gateway-tls -n echecs --cert=cles/gateway.crt --key=cles/gateway.key
```

Dans le script, chaque commande se termine par `--dry-run=client -o yaml | kubectl apply -f -`,
pour qu'on puisse le relancer sans erreur.

Les secrets JWT et celui du relais font 32 octets aléatoires, écrits en hexadécimal. Le serveur
refuse de démarrer si l'un d'eux manque ou est trop court. La clé privée ECDSA est la même dans
tous les pods. Sa clé publique (`cles/serveur.pub`) est copiée dans la configuration de chaque
client, avec le certificat de la Gateway (`cles/gateway.crt`, auto-signé, avec `IP:127.0.0.1`
dans le SAN).

## Coups possibles

UCI n'a pas de commande standard pour lister les coups légaux. J'utilise donc `go perft 1`, une
commande propre à Stockfish : après `position fen <FEN>`, elle affiche une ligne `<coup>: 1` par
coup légal, puis `Nodes searched: <n>`. Le serveur garde les lignes qui correspondent à
`^[a-h][1-8][a-h][1-8][qrbn]?: \d+$`. Pour l'action 1, il ne garde ensuite que les coups qui
partent de la case demandée (`CoupsPossibles` dans `internal/jeu/stockfish.go`).

Pour jouer un coup, le serveur vérifie d'abord son format avec une expression régulière : un texte
quelconque reçu du réseau n'est jamais écrit dans l'entrée de Stockfish. Le coup doit ensuite faire
partie des coups légaux. Il est joué avec `position fen <FEN> moves <coup>`, suivi de `d`, qui
donne la nouvelle FEN (`Fen: ...`) et les pièces qui font échec (`Checkers: ...`, vide s'il n'y a
pas d'échec).

Un seul processus Stockfish sert toutes les parties d'un pod. Un mutex fait en sorte qu'une seule
commande à la fois attende sa réponse. Une goroutine lit la sortie de Stockfish ligne par ligne et
la met dans un channel : on peut ainsi attendre une réponse avec un délai maximal, et sauter les
lignes qui ne nous intéressent pas (`info string ...`, lignes vides).

## Détection des fins de partie

Stockfish n'annonce pas la fin d'une partie. Après chaque coup, le serveur demande les coups
légaux de la nouvelle position, puis la fonction `jeu.EtatApres` décide de l'état, dans cet ordre :

1. **mat** : aucun coup légal (`Nodes searched: 0`) et `Checkers:` n'est pas vide;
2. **pat** : aucun coup légal, sans échec;
3. **nulle des 50 coups** : le 5ᵉ champ de la FEN (les demi-coups) atteint 100;
4. **nulle par répétition** : la position paraît pour la 3ᵉ fois. On compare les 4 premiers champs
   de la FEN (pièces, trait, roques, prise en passant), et l'historique est gardé en base avec la
   partie;
5. **nulle par matériel insuffisant** : le serveur la calcule lui-même à partir des pièces de la
   FEN (`internal/jeu/materiel.go`). En plus des rois, il ne reste rien, ou un seul fou, ou un seul
   cavalier, ou un fou de chaque côté sur des cases de même couleur. Une case est foncée quand
   colonne + rangée est paire. Les tests reprennent chaque ligne du tableau de l'énoncé, plus
   plusieurs cas où la partie continue;
6. sinon, **échec** si le roi au trait est attaqué, ou **en cours**.

`EtatApres` ne fait aucun appel à Stockfish : elle reçoit ce qu'il a répondu, ce qui permet de la
tester seule. Comme le permet l'énoncé, le serveur applique lui-même la nulle des 50 coups et la
nulle par répétition, sans attendre qu'un joueur la réclame.

## Taille de l'image

`docker image ls echecs-serveur:1.0.0` donne **273 Mo sur disque, soit 97,9 Mo compressés** (ce
qu'on télécharge).

| Couche | Taille |
| --- | --- |
| `debian:trixie-slim` | environ 185 Mo |
| Stockfish 17.1 (paquet Debian, réseau de neurones inclus dans le binaire) | 79 Mo |
| binaire du serveur (Go statique, compilé avec `-s -w`) | 8,4 Mo |

J'aurais préféré Alpine, comme au cours, mais Alpine n'offre Stockfish que dans son dépôt
« testing », et Stockfish a besoin de la glibc. J'ai donc pris Debian slim. L'étape de compilation
(`golang:1.27-alpine`) ne reste pas dans l'image finale. Le conteneur tourne avec l'utilisateur
10001 (pas root), un système de fichiers en lecture seule et aucune capacité Linux. L'image ne
contient aucun secret.

## Justification du HPA

`k8s/6-hpa.yaml` : **minimum 2 pods, maximum 6, cible de 60 % du CPU demandé (250m)**.

- **Minimum de 2** : c'est demandé par l'énoncé. Ça permet aussi de perdre un pod sans couper le
  service, et le relais entre pods sert vraiment.
- **Cible de 60 %** : presque toute la charge vient de Stockfish, qui prend un cœur complet
  (1000m, la limite) quand il réfléchit, soit 400 % de la demande. À 60 %, le HPA ajoute des pods
  dès que ceux en place passent une bonne partie de leur temps à jouer, et il reste de la marge
  pour les pointes.
- **Maximum de 6** : le cluster tourne sur un portable (16 threads), et chaque pod ouvre au plus
  10 connexions vers MariaDB (`SetMaxOpenConns(10)`). Avec plus de 6 pods, c'est la base qui
  deviendrait le goulot d'étranglement.

Pour le voir en action :

```bash
go run ./cmd/charge -config config/client-a.json -sessions 12 -duree 150s
kubectl get hpa serveur -n echecs -w
```

Pendant mon essai, l'utilisation a monté jusqu'à 400 % et le HPA a ajouté des pods (2, puis 4,
puis 6). Une fois la charge arrêtée, il est revenu à 2 pods après la fenêtre de stabilisation
(5 minutes par défaut). Chaque session du générateur refait une poignée de main toutes les
30 secondes avec un nouveau socket UDP : c'est ce qui permet aux nouveaux pods de recevoir une
part de la charge.

## Test de la NetworkPolicy

`k8s/7-networkpolicy.yaml` ne laisse que les pods `app: serveur` joindre MariaDB (TCP 3306) et le
port 9000 du relais. Le jeu (UDP 8081) et l'API (TCP 8080) doivent rester ouverts : dès qu'une
policy s'applique aux pods du serveur, tout ce qu'elle ne permet pas est bloqué, y compris la
Gateway et les sondes de Kubernetes.

Le test :

```bash
# Un pod sans l'étiquette app=serveur : la connexion devrait être refusée
kubectl run test-np -n echecs --rm -i --image=busybox:1.37 --restart=Never --command -- \
  sh -c 'nc -zv -w 3 mariadb-0.mariadb 3306 && echo ACCEPTEE || echo REFUSEE'

# Un pod avec l'étiquette : la connexion doit être acceptée
# (pendant le test, ce pod devient aussi une cible des Services du serveur)
kubectl run test-np2 -n echecs --rm -i --image=busybox:1.37 --restart=Never --labels=app=serveur --command -- \
  sh -c 'nc -zv -w 3 mariadb-0.mariadb 3306 && echo ACCEPTEE || echo REFUSEE'
```

**Résultat sur Docker Desktop (type Kubeadm) : les deux connexions sont acceptées.** L'API de
Kubernetes accepte la policy, mais le réseau du cluster ne l'applique pas, comme on l'avait vu
au cours 17. Le manifeste reste correct : sur un cluster dont le plugin réseau applique les
policies (Calico, Cilium), le premier test serait refusé.

## Choix de conception

- **Une session à la fois** : chaque session du serveur a son mutex, gardé pendant tout le
  traitement d'une requête. Si le client renvoie sa requête pendant ce temps, le renvoi attend,
  puis trouve la réponse prête. Il la reçoit sous un nouveau numéro et avec un nouveau nonce,
  sans que la requête soit traitée deux fois. Si le traitement échoue, le numéro n'est pas retenu,
  et un renvoi sera traité normalement. Un HelloRequest renvoyé reçoit le même HelloResponse.
- **Tous les événements passent par le relais**, même quand le destinataire est sur le même pod.
  Comme ça, un traitement ne prend jamais le verrou d'une autre session, et deux joueurs qui
  agissent en même temps ne peuvent pas se bloquer mutuellement. Un message de relais est
  `HMAC-SHA256 (32 octets) || JSON`, avec un horodatage : après 10 secondes, il est rejeté. Le
  relais sert aussi à fermer l'ancienne session d'un joueur qui se reconnecte sur un autre pod.
- **Plusieurs pods sur la même partie** : toutes les modifications d'une partie sont des mises à
  jour conditionnelles. Un coup n'est enregistré que si le nombre de demi-coups n'a pas changé
  depuis la lecture, et seul le pod dont la requête a modifié la ligne envoie l'événement (partie
  expirée, invitation expirée). Les délais sont calculés par la base (`NOW() + INTERVAL`), ce qui
  donne la même horloge à tous les pods.
- **Reprendre une partie en ligne** : la partie suspendue redevient une invitation. Si elle est
  refusée ou expire, la partie redevient suspendue au lieu d'être perdue, et chacun garde sa
  couleur.
- **Limitation de /login** : par nom (délai croissant à partir de 3 échecs) et par adresse (à
  partir de 10, puisque plusieurs joueurs peuvent partager une adresse). Les échecs sont oubliés
  après 15 minutes. `/joueurs` accepte 30 appels par minute, par jeton et par adresse. Ces
  compteurs sont gardés en mémoire dans chaque pod : avec N pods, on obtient jusqu'à N fois plus
  d'essais. C'est une limite que j'ai acceptée. La révocation des jetons, elle, est en base, parce
  qu'elle doit être vue par tous les pods. Pour un nom inconnu, le serveur compare quand même le
  mot de passe avec un hachage bcrypt factice : la réponse prend le même temps, et on ne peut pas
  deviner quels noms existent.
- **Adresse du client derrière la Gateway** : dans le cluster, `CONFIANCE_XFF=true`, et l'adresse
  du client est la dernière entrée de `X-Forwarded-For`, celle qu'Envoy ajoute. Hors du cluster,
  cet en-tête est ignoré, puisque n'importe qui pourrait l'écrire.
- **Traduction vers l'interface** : l'événement 2 (invitation refusée ou expirée) devient
  `{"type":"resultat","demande":"inviter","succes":false,"code":4}`, et l'événement 5 (nulle
  refusée) devient `{"type":"resultat","demande":"nulle","succes":false,"code":4}`. En solitaire,
  l'ActionResponse ne donne que la position après la réponse de Stockfish : les deux messages
  `coup` (« moi » puis « stockfish ») portent donc cette même position.
- **Resynchronisation** : si le Pong annonce plus de demi-coups que le client n'en connaît (un
  datagramme de relais s'est perdu), ou une partie que le client ne connaît pas (après une
  reconnexion), le client demande l'état de la partie (action 7) et met l'interface à jour.
- **L'interface** : tout est construit en C# dans `MainWindow.axaml.cs`, et les couleurs sont dans
  `Palette.cs`. Les styles des boutons sont dans `App.axaml`. Elle n'a aucune règle du jeu : elle
  lit la FEN pour placer les pièces, et demande au client les cases où une pièce peut aller.
