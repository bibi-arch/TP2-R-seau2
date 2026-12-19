# Dockerfile — Image du serveur.
#
# @author Bibiane Gagné-Caron
# @date   2026-12-18
# @cours  420-M54, TP2
#
# Construction en deux étapes (cours 11) :
#   docker build -t echecs-serveur:1.0.0 .

# 1. Compilation : l'image Go complète ne sert qu'à compiler, elle n'est pas gardée.
FROM golang:1.27-alpine AS compilation
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
# Binaire statique (CGO_ENABLED=0), sans informations de débogage (-s -w).
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /serveur ./cmd/serveur

# 2. Exécution : Debian minimale, avec Stockfish. Alpine stable ne fournit pas Stockfish
# (seulement son dépôt « testing »), et Stockfish a besoin de la glibc : d'où Debian slim.
FROM debian:trixie-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends stockfish \
 && rm -rf /var/lib/apt/lists/* \
 && useradd --uid 10001 --no-create-home --shell /usr/sbin/nologin echecs
COPY --from=compilation /serveur /usr/local/bin/serveur
# Le chemin de Stockfish est dans la configuration (ici une valeur par défaut, la ConfigMap la donne aussi).
ENV STOCKFISH=/usr/games/stockfish
# Le conteneur ne s'exécute pas en root. Aucun secret dans l'image : tout vient des Secrets.
USER 10001
EXPOSE 8080 8081/udp 9000/udp
ENTRYPOINT ["/usr/local/bin/serveur"]
