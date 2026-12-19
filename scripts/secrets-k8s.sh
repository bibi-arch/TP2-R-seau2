#!/usr/bin/env bash
# secrets-k8s.sh — Création des Secrets du cluster.
#
# @author Bibiane Gagné-Caron
# @date   2026-12-18
# @cours  420-M54, TP2
#
# Les Secrets sont créés (ou mis à jour) à partir de cles/ (scripts/generer-cles.sh).
# Aucun secret n'est écrit dans un manifeste commité : ils n'existent que dans cles/ (ignoré par
# git) et dans le cluster. « --dry-run=client -o yaml | kubectl apply » rend la commande
# relançable sans erreur.
set -euo pipefail
cd "$(dirname "$0")/.."

kubectl apply -f k8s/0-namespace.yaml

# Le serveur : clés JWT, clé du relais, mot de passe de la base, clé privée ECDSA (la même pour tous les pods).
kubectl create secret generic serveur-secrets -n echecs \
  --from-file=JWT_SECRET=cles/JWT_SECRET \
  --from-file=JWT_REFRESH_SECRET=cles/JWT_REFRESH_SECRET \
  --from-file=RELAIS_SECRET=cles/RELAIS_SECRET \
  --from-file=BD_MOT_DE_PASSE=cles/BD_MOT_DE_PASSE \
  --from-file=CLE_PRIVEE=cles/serveur.key \
  --dry-run=client -o yaml | kubectl apply -f -

# MariaDB : mot de passe de l'utilisateur echecs et de root.
kubectl create secret generic mariadb-secret -n echecs \
  --from-file=BD_MOT_DE_PASSE=cles/BD_MOT_DE_PASSE \
  --from-file=BD_ROOT_MOT_DE_PASSE=cles/BD_ROOT_MOT_DE_PASSE \
  --dry-run=client -o yaml | kubectl apply -f -

# La Gateway : Secret de type tls (certificat auto-signé avec 127.0.0.1 dans son SAN).
kubectl create secret tls gateway-tls -n echecs \
  --cert=cles/gateway.crt --key=cles/gateway.key \
  --dry-run=client -o yaml | kubectl apply -f -
