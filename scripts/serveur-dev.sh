#!/usr/bin/env bash
# serveur-dev.sh — Lancement du serveur en développement.
#
# @author Bibiane Gagné-Caron
# @date   2026-12-18
# @cours  420-M54, TP2
#
# Hors du cluster : API en HTTPS directe (TLS 1.3) sur 8443,
# UDP sur 8081, relais sur 9000, le tout sur 127.0.0.1 seulement.
# Prérequis : scripts/generer-cles.sh, scripts/bd-dev.sh, et Stockfish installé.
set -euo pipefail
cd "$(dirname "$0")/.."

export HOTE=127.0.0.1
export PORT_UDP=8081 PORT_RELAIS=9000 PORT_API=8443
export API_TLS=true API_CERTIFICAT=cles/gateway.crt API_CLE=cles/gateway.key
export BD_HOTE=127.0.0.1 BD_NOM=echecs BD_UTILISATEUR=echecs
export BD_MOT_DE_PASSE="$(cat cles/BD_MOT_DE_PASSE)"
export JWT_SECRET="$(cat cles/JWT_SECRET)"
export JWT_REFRESH_SECRET="$(cat cles/JWT_REFRESH_SECRET)"
export RELAIS_SECRET="$(cat cles/RELAIS_SECRET)"
export CLE_PRIVEE="$(cat cles/serveur.key)"
export RELAIS_DNS=localhost
export STOCKFISH="${STOCKFISH:-stockfish}"
# Durées raccourcies possibles pour tester les expirations, par exemple :
#   DUREE_INVITATION=20s DUREE_PARTIE=1m bash scripts/serveur-dev.sh

# SERVEUR : chemin d'un binaire déjà compilé (go build ./cmd/serveur); sinon, go run.
if [ -n "${SERVEUR:-}" ]; then
  exec "$SERVEUR"
fi
exec go run ./cmd/serveur
