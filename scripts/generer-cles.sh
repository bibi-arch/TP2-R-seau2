#!/usr/bin/env bash
# generer-cles.sh — Génération des clés, du certificat et des secrets.
#
# @author Bibiane Gagné-Caron
# @date   2026-12-18
# @cours  420-M54, TP2
#
# Tout est écrit dans cles/, un dossier ignoré par git. Ce qui existe déjà n'est jamais régénéré : la clé publique du serveur et le certificat
# sont copiés dans la configuration de chaque client, et les secrets dans le cluster.
# Pour repartir à neuf, supprimer le fichier visé puis relancer le script.
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p cles

# Paire de clés ECDSA P-256 permanente du serveur (commandes de l'énoncé).
if [ ! -e cles/serveur.key ]; then
  openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:P-256 -out cles/serveur.key
  openssl pkey -in cles/serveur.key -pubout -out cles/serveur.pub
fi

# Certificat auto-signé de la Gateway, qui sert aussi au HTTPS direct en développement.
# 127.0.0.1 est dans le SAN, puisque le client se connecte par cette adresse.
# MSYS_NO_PATHCONV : sous Git Bash, empêche "/CN=..." d'être converti en chemin Windows.
if [ ! -e cles/gateway.key ]; then
  MSYS_NO_PATHCONV=1 openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes \
    -days 365 -subj "/CN=127.0.0.1" -addext "subjectAltName=IP:127.0.0.1" \
    -keyout cles/gateway.key -out cles/gateway.crt
fi

# Secrets aléatoires : 32 octets écrits en hexadécimal (64 caractères), sans saut de ligne.
# Chaque fichier porte le nom de sa variable : kubectl create secret ... --from-file=cles/JWT_SECRET
# donne directement la clé JWT_SECRET.
for nom in JWT_SECRET JWT_REFRESH_SECRET RELAIS_SECRET BD_MOT_DE_PASSE BD_ROOT_MOT_DE_PASSE; do
  [ -e "cles/$nom" ] || printf '%s' "$(openssl rand -hex 32)" > "cles/$nom"
done
