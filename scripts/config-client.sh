#!/usr/bin/env bash
# config-client.sh — Création du fichier de configuration d'un client.
#
# @author Bibiane Gagné-Caron
# @date   2026-12-18
# @cours  420-M54, TP2
#
# Le fichier créé est config/client-<nom>.json.
#
# Usage : scripts/config-client.sh <nom> <port_ws> [port_https]
#   port_https : 8443 en développement (serveur-dev.sh, par défaut), 443 dans le cluster (Gateway).
# Exemple, deux joueurs sur le même poste :
#   bash scripts/config-client.sh a 9101
#   bash scripts/config-client.sh b 9102
set -euo pipefail
cd "$(dirname "$0")/.."

nom=${1:?usage : config-client.sh <nom> <port_ws> [port_https]}
port_ws=${2:?usage : config-client.sh <nom> <port_ws> [port_https]}
port_https=${3:-8443}
fichier="config/client-$nom.json"

if [ -e "$fichier" ] && [ "${FORCER:-}" != "1" ]; then
  echo "$fichier existe déjà (il contient peut-être un nom d'utilisateur) : FORCER=1 pour le remplacer." >&2
  exit 1
fi

# Un fichier PEM sur une seule ligne JSON (les sauts de ligne deviennent \n).
pem() { awk '{printf "%s\\n", $0}' "$1"; }

mkdir -p config
cat > "$fichier" <<EOF
{
  "serveur": "127.0.0.1",
  "port_udp": 8081,
  "port_https": $port_https,
  "cle_publique_serveur": "$(pem cles/serveur.pub)",
  "certificat_gateway": "$(pem cles/gateway.crt)",
  "port_ws": $port_ws,
  "fichier_jeton": "config/client-$nom.jeton",
  "origines": ["http://127.0.0.1:$port_ws", "http://localhost:$port_ws"],
  "utilisateur": ""
}
EOF
echo "$fichier créé"
